package service

import (
	"IMP/app/internal/core/externalid"
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/players"
	"IMP/app/internal/core/teams"
	"IMP/app/internal/core/tournaments"
	"IMP/app/internal/ports"
	"IMP/app/internal/service/providers"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	composite_logger "github.com/Consolushka/golang.composite_logger/pkg"
)

// TournamentProcessorInterface запускает импорт игр за один период.
type TournamentProcessorInterface interface {
	ProcessByPeriod(from, to time.Time) (int, error)
}

// TournamentProcessor обрабатывает один турнир.
type TournamentProcessor struct {
	tournament         tournaments.TournamentModel
	statsProvider      ports.StatsProvider
	persistenceService PersistenceServiceInterface
	playersRepo        ports.PlayersRepo
	teamsRepo          ports.TeamsRepo
	gamesRepo          ports.GamesRepo
	aggregator         ports.Aggregator
	teamIdScope        string
}

// NewTournamentProcessor связывает источник статистики, хранилище и уведомления.
func NewTournamentProcessor(statsProvider ports.StatsProvider, serviceInterface PersistenceServiceInterface, playersRepo ports.PlayersRepo, teamsRepo ports.TeamsRepo, gamesRepo ports.GamesRepo, aggregator ports.Aggregator, tournament tournaments.TournamentModel) *TournamentProcessor {
	// Обычно id команд уникальны в пределах провайдера; провайдер с несколькими базами сообщает свою сам.
	teamIdScope := tournament.Provider.ProviderName
	if scoped, ok := statsProvider.(ports.TeamIdScopeProvider); ok {
		teamIdScope = scoped.TeamIdScope()
	}

	tournament.RegulationDuration = regulationDuration(tournament.Provider.ProviderName, tournament.RegulationDuration)
	return &TournamentProcessor{
		tournament:         tournament,
		statsProvider:      statsProvider,
		persistenceService: serviceInterface,
		playersRepo:        playersRepo,
		teamsRepo:          teamsRepo,
		gamesRepo:          gamesRepo,
		aggregator:         aggregator,
		teamIdScope:        teamIdScope,
	}
}

// ProcessByPeriod возвращает число новых игр, включая записанные до ошибки чтения.
func (t TournamentProcessor) ProcessByPeriod(from, to time.Time) (int, error) {
	gameEntities, err := t.statsProvider.GetGamesStatsByPeriod(from, to)
	if err != nil {
		return 0, fmt.Errorf("read calendar: %w", err)
	}
	savedGames := make([]string, 0, len(gameEntities))
	outOfPeriodReported := false
	for _, gameEntity := range gameEntities {
		gameEntity.GameModel.TournamentId = t.tournament.Id
		warn := func(reason string, known bool) {
			warnSkippedGame(t.tournament, from, to, t.teamIdScope, gameEntity, reason, known, nil)
		}
		if invalid := validateGame(gameEntity, t.teamIdScope); invalid != nil {
			warn(invalid.Error(), false)
			continue
		}
		duration, err := t.tournament.GameDuration(gameEntity.Periods)
		if err != nil {
			warn(err.Error(), false)
			continue
		}
		gameEntity.GameModel.Duration = duration
		ready, lookupErr := t.prepareGame(&gameEntity)
		if errors.Is(lookupErr, errMissingTeamName) {
			warn(lookupErr.Error(), false)
			continue
		}
		if lookupErr != nil {
			return len(savedGames), lookupErr
		}
		if !ready {
			identity, readErr := t.gamesRepo.GetIdentity(gameEntity.GameModel)
			if readErr != nil {
				return len(savedGames), fmt.Errorf("read saved game: %w", readErr)
			}
			if conflict := identity.Check(gameEntity, t.teamIdScope); conflict != nil {
				warn(conflict.Error(), false)
			}
			continue
		}
		enriched, enrichErr := t.statsProvider.EnrichGameStats(gameEntity)
		if enrichErr != nil {
			var detail games.ProtocolError
			if errors.As(enrichErr, &detail) {
				warn("enrich game: "+detail.Error(), false)
			} else {
				warn("failed to enrich game", false)
			}
			continue
		}
		gameEntity = enriched
		if bioErr := t.discoverAndIngestPlayers(&gameEntity); bioErr != nil {
			warn(bioErr.Error(), true)
			continue
		}
		created, saveErr := t.persistenceService.SaveGame(gameEntity, t.teamIdScope)
		if errors.Is(saveErr, errReadSavedGame) {
			return len(savedGames), saveErr
		}
		if saveErr != nil {
			var conflict *AmbiguousPlayerError
			errors.As(saveErr, &conflict)
			warnSkippedGame(t.tournament, from, to, t.teamIdScope, gameEntity, saveErr.Error(), true, conflict)
			continue
		}
		if !created {
			continue
		}

		// Проверяем только что сохранённые игры: опрос каждый раз пересматривает прошлые сутки,
		// и проверка уже известных игр повторяла бы одно и то же предупреждение.
		if !outOfPeriodReported && !t.tournament.IsWithinPeriod(gameEntity.GameModel.ScheduledAt) {
			composite_logger.Warn("Imported game is scheduled outside tournament dates", map[string]interface{}{
				"tournamentId":   t.tournament.Id,
				"tournamentName": t.tournament.Name,
				"startAt":        t.tournament.StartAt,
				"endAt":          t.tournament.EndAt,
				"title":          gameEntity.GameModel.Title,
				"scheduledAt":    gameEntity.GameModel.ScheduledAt,
			})
			outOfPeriodReported = true
		}

		err = t.aggregator.NotifyGameImported(t.tournament.Id)
		if err != nil {
			// We only log here, not failing the whole process
			composite_logger.Error("t.aggregator.NotifyGameImported returned error", map[string]interface{}{
				"error":        err,
				"tournamentId": t.tournament.Id,
			})
		}

		savedGames = append(savedGames, formatSavedGameLog(gameEntity))
	}

	if len(gameEntities) > 0 {
		composite_logger.Info("Finished processing tournament games", map[string]interface{}{
			"tournamentId": t.tournament.Id,
			"savedCount":   len(savedGames),
			"savedGames":   savedGames,
		})
	}

	return len(savedGames), nil
}

var _ TournamentProcessorInterface = (*TournamentProcessor)(nil)

var errMissingTeamName = errors.New("unknown team without a name")

func (t TournamentProcessor) prepareGame(game *games.GameStatEntity) (bool, error) {
	ids := [2]int{game.HomeTeamExternalId, game.AwayTeamExternalId}
	input := [2]teams.TeamModel{game.HomeTeamStat.TeamModel, game.AwayTeamStat.TeamModel}
	var resolved [2]teams.TeamModel
	// Пока хотя бы одна сторона без названия неизвестна, нельзя создавать и вторую.
	for _, unnamed := range []bool{true, false} {
		for i, candidate := range input {
			if (strings.TrimSpace(candidate.Name) == "") != unnamed {
				continue
			}
			team, err := t.resolveTeam(ids[i], candidate)
			if err != nil {
				if errors.Is(err, errMissingTeamName) {
					return false, errMissingTeamName
				}
				return false, err
			}
			resolved[i] = team
		}
	}
	game.AssignTeams(resolved[0], resolved[1])
	exists, err := t.gamesRepo.Exists(game.GameModel)
	if err != nil {
		return false, fmt.Errorf("check game %s: %w", game.ExternalGameId, err)
	}
	return !exists, nil
}

// resolveTeam находит команду в базе: сначала по id провайдера, затем по имени.
// Найденную по имени команду связывает с id, чтобы следующее переименование у провайдера её не раздвоило.
func (t TournamentProcessor) resolveTeam(externalId int, candidate teams.TeamModel) (teams.TeamModel, error) {
	team, err := t.lookupTeam(externalId, candidate)
	if err != nil {
		// Ошибку пишут в лог оркестратор и планировщик; здесь только добавляем, какую команду искали.
		return teams.TeamModel{}, fmt.Errorf("resolve team %q (scope %s, external id %d) returned error: %w", candidate.Name, t.teamIdScope, externalId, err)
	}
	return team, nil
}

func (t TournamentProcessor) lookupTeam(externalId int, candidate teams.TeamModel) (teams.TeamModel, error) {
	if externalId != 0 {
		team, found, err := t.teamsRepo.FindByExternalId(t.teamIdScope, externalId)
		if err != nil {
			return teams.TeamModel{}, fmt.Errorf("FindByExternalId returned error: %w", err)
		}
		if found {
			return team, nil
		}
	}

	if strings.TrimSpace(candidate.Name) == "" {
		return teams.TeamModel{}, errMissingTeamName
	}
	team, created, err := t.teamsRepo.FirstOrCreate(candidate)
	if err != nil {
		return teams.TeamModel{}, fmt.Errorf("FirstOrCreate returned error: %w", err)
	}
	if created {
		composite_logger.Warn("New team created", map[string]interface{}{
			"teamId":       team.Id,
			"name":         team.Name,
			"homeTown":     team.HomeTown,
			"alias":        team.Alias,
			"scope":        t.teamIdScope,
			"externalId":   externalId,
			"tournamentId": t.tournament.Id,
		})
	}

	// Провайдер не дал id — связывать нечего.
	if externalId == 0 {
		return team, nil
	}

	err = t.teamsRepo.LinkExternalId(t.teamIdScope, externalId, team.Id)
	if err != nil {
		return teams.TeamModel{}, fmt.Errorf("LinkExternalId with team %d returned error: %w", team.Id, err)
	}

	// Перечитываем: связь мог первым записать другой воркер, и источник истины — то, что лежит в базе.
	linked, found, err := t.teamsRepo.FindByExternalId(t.teamIdScope, externalId)
	if err != nil {
		return teams.TeamModel{}, fmt.Errorf("FindByExternalId after link returned error: %w", err)
	}
	if !found {
		return teams.TeamModel{}, fmt.Errorf("team link (scope %s, external id %d) not found after insert", t.teamIdScope, externalId)
	}
	if !created {
		composite_logger.Info("Team linked to provider id", map[string]interface{}{
			"teamId":     linked.Id,
			"scope":      t.teamIdScope,
			"externalId": externalId,
		})
	}

	return linked, nil
}

func (t TournamentProcessor) discoverAndIngestPlayers(game *games.GameStatEntity) error {
	ids, err := rosterIDs(*game, t.teamIdScope)
	if err != nil {
		return err
	}
	var links map[string]players.PlayerModel
	if len(ids) > 0 {
		links, err = t.playersRepo.ListByExternalIds(t.teamIdScope, ids)
		if err != nil {
			return errors.New("failed to read player links")
		}
	}
	for _, side := range []teams.TeamStatEntity{game.HomeTeamStat, game.AwayTeamStat} {
		for i := range side.PlayerStats {
			row := &side.PlayerStats[i]
			if _, linked := links[row.PlayerExternalId]; linked {
				continue
			}
			if bioErr := t.ensurePlayerBio(row); bioErr != nil {
				return bioErr
			}
		}
	}
	return nil
}

func (t TournamentProcessor) ensurePlayerBio(row *players.PlayerStatisticEntity) error {
	id := row.PlayerExternalId
	player := &row.PlayerModel
	player.FullName = strings.TrimSpace(player.FullName)
	present, _ := externalid.Validate(t.teamIdScope, id)
	if present && providers.NeedsBio(t.tournament.Provider.ProviderName, *player) {
		bio, err := t.statsProvider.GetPlayerBio(id)
		if err != nil {
			return fmt.Errorf("failed to load biography for player %s", id)
		}
		if name := strings.TrimSpace(bio.FullName); name != "" {
			player.FullName = name
		}
		if players.IsKnownBirthDate(bio.BirthDate) {
			if players.IsKnownBirthDate(player.BirthDate) && !players.CalendarDay(bio.BirthDate).Equal(players.CalendarDay(player.BirthDate)) {
				return fmt.Errorf("conflicting birth dates for player %s", id)
			}
			player.BirthDate = bio.BirthDate
		}
	}
	if player.FullName == "" || !present && !players.IsKnownBirthDate(player.BirthDate) {
		return fmt.Errorf("insufficient data for player %s", id)
	}
	return nil
}

func warnSkippedGame(tournament tournaments.TournamentModel, from, to time.Time, scope string, game games.GameStatEntity, reason string, known bool, conflict *AmbiguousPlayerError) {
	fields := map[string]any{
		"reason": reason, "scope": scope, "tournamentId": tournament.Id, "tournamentName": tournament.Name, "league": tournament.League.Name,
		"externalGameId": game.ExternalGameId, "scheduledAt": game.GameModel.ScheduledAt, "title": game.GameModel.Title, "periods": game.Periods,
		"homeTeam": game.HomeTeamStat.TeamModel.Name, "awayTeam": game.AwayTeamStat.TeamModel.Name,
		"homeTeamId": game.HomeTeamStat.TeamModel.Id, "awayTeamId": game.AwayTeamStat.TeamModel.Id,
		"homeTeamExternalId": game.HomeTeamExternalId, "awayTeamExternalId": game.AwayTeamExternalId,
		"homePlayers": "unknown", "awayPlayers": "unknown",
	}
	for key, value := range fields {
		switch value {
		case "", uint(0), 0, time.Time{}:
			delete(fields, key)
		}
	}
	if tournament.Provider.ExternalId != nil {
		fields["competitionId"] = *tournament.Provider.ExternalId
	}
	if known || game.HomeTeamStat.PlayerStats != nil {
		fields["homePlayers"] = len(game.HomeTeamStat.PlayerStats)
	}
	if known || game.AwayTeamStat.PlayerStats != nil {
		fields["awayPlayers"] = len(game.AwayTeamStat.PlayerStats)
	}
	date := game.RetryDateUTC
	if date.IsZero() {
		date = game.GameModel.ScheduledAt
	}
	if date.IsZero() {
		fields["fromUTC"] = from.UTC()
		fields["toUTC"] = to.UTC()
	} else {
		fields["retryDateUTC"] = date.UTC().Format(time.DateOnly)
	}
	message := "Game skipped"
	if conflict != nil {
		message = "Game deferred: ambiguous player"
		fields["playerIds"] = conflict.PlayerIDs
		fields["externalPlayerIds"] = conflict.ExternalIDs
		fields["reason"] = conflict.Reason
	} else if !known || len(game.HomeTeamStat.PlayerStats) == 0 || len(game.AwayTeamStat.PlayerStats) == 0 {
		message += "\n" + sourceLink(scope, game.ExternalGameId, true)
	}
	composite_logger.Warn(message, fields)
}

func formatSavedGameLog(gameEntity games.GameStatEntity) string {
	return gameEntity.GameModel.Title + " " +
		formatScore(gameEntity.HomeTeamStat.GameTeamStatModel.Score) + ":" +
		formatScore(gameEntity.AwayTeamStat.GameTeamStatModel.Score)
}

func formatScore(score int) string {
	return strconv.Itoa(score)
}
