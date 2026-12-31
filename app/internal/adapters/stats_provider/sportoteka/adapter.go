package sportoteka

import (
	"IMP/app/internal/adapters/stats_provider/calendar"
	"IMP/app/internal/core/externalid"
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/players"
	"IMP/app/internal/ports"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// Adapter получает календарь и протоколы соревнования.
type Adapter struct {
	tag         string
	year        int
	client      ClientInterface
	source      Endpoints
	transformer EntityTransformer
	options     ports.PollOptions
}

// NewAdapter связывает клиента с соревнованием и сезоном.
func NewAdapter(client ClientInterface, source Endpoints, transformer EntityTransformer, tag string, year int, options ports.PollOptions) Adapter {
	return Adapter{tag: tag, year: year, client: client, source: source, transformer: transformer, options: options}
}

// Source возвращает правила номеров и адреса источника.
func (s Adapter) Source() ports.StatsSource { return s.source }

// RegulationMinutes возвращает длину матча без овертайма, если в турнире она не указана.
func (s Adapter) RegulationMinutes() int { return 40 }

// NeedsBio всегда отвечает «нет»: все данные игрока уже есть в протоколе.
func (s Adapter) NeedsBio(_ players.PlayerModel) bool {
	return false
}

// GetPlayerBio не делает запроса, данные игрока уже есть в протоколе.
func (s Adapter) GetPlayerBio(string) (players.PlayerBioEntity, error) {
	return players.PlayerBioEntity{}, nil
}

// GetGamesStatsByPeriod запрашивает по одному протоколу на каждую согласованную завершённую игру.
func (s Adapter) GetGamesStatsByPeriod(from, to time.Time) ([]games.GameStatEntity, error) {
	entries, err := s.loadCalendar(from, to)
	if err != nil {
		return nil, err
	}
	unique := s.uniqueGames(entries)
	result := make([]games.GameStatEntity, 0, len(unique))
	for _, entry := range unique {
		game := sportGame(entry)
		if s.readSportGame(entry, &game) {
			result = append(result, game)
		}
	}
	return result, nil
}

// EnrichGameStats возвращает уже загруженный вместе с календарём протокол.
func (s Adapter) EnrichGameStats(game games.GameStatEntity) (games.GameStatEntity, error) {
	if _, err := externalid.Numeric(game.ExternalGameId); err != nil {
		return game, fmt.Errorf("game: %w", err)
	}
	return game, nil
}

var _ ports.StatsProvider = (*Adapter)(nil)

func (s Adapter) loadCalendar(from, to time.Time) ([]CalendarGameEntity, error) {
	response, err := s.client.Calendar(s.tag, s.year, from, to)
	if err != nil {
		return nil, fmt.Errorf("sportoteka calendar: %w", err)
	}
	if response.Status != "Ok" {
		return nil, errors.New("sportoteka calendar request rejected")
	}
	if response.Items == nil || response.TotalCount == nil || *response.TotalCount != len(response.Items) {
		total := "missing"
		if response.TotalCount != nil {
			total = strconv.Itoa(*response.TotalCount)
		}
		hint := "split the requested period"
		if from.Format(time.DateOnly) == to.Format(time.DateOnly) {
			hint = "cannot split a single day further"
		}
		return nil, fmt.Errorf("incomplete Sportoteka calendar %s to %s: received %d, totalCount %s, %s", from.Format(time.DateOnly), to.Format(time.DateOnly), len(response.Items), total, hint)
	}
	return response.Items, nil
}

func (s Adapter) uniqueGames(entries []CalendarGameEntity) []CalendarGameEntity {
	positions := make(map[calendar.GameID]int)
	unique := make([]CalendarGameEntity, 0, len(entries))
	conflict := make(map[calendar.GameID]bool)
	for _, entry := range entries {
		if !sportFinal(entry.Game.GameStatus) {
			continue
		}
		id := entry.Game.Id
		if id <= 0 {
			calendar.Skip(s.options, "SPORTOTEKA", sportGame(entry), "invalid game ID")
			continue
		}
		index, seen := positions[id]
		if !seen {
			positions[id] = len(unique)
			unique = append(unique, entry)
			continue
		}
		if !mergeSport(&unique[index], entry) {
			conflict[id] = true
		}
	}
	valid := unique[:0]
	for _, entry := range unique {
		switch {
		case conflict[entry.Game.Id]:
			calendar.Skip(s.options, "SPORTOTEKA", sportGame(entry), "conflicting calendar entries")
		case !entry.Game.ValidTime():
			calendar.Skip(s.options, "SPORTOTEKA", sportGame(entry), "invalid game time")
		case entry.Team1.TeamId <= 0 || entry.Team2.TeamId <= 0 || entry.Team1.TeamId == entry.Team2.TeamId:
			calendar.Skip(s.options, "SPORTOTEKA", sportGame(entry), "invalid team IDs")
		default:
			valid = append(valid, entry)
		}
	}
	return valid
}

func sportFinal(status string) bool { return status == "Result" || status == "ResultConfirmed" }

func sportGame(entry CalendarGameEntity) games.GameStatEntity {
	game := games.GameStatEntity{ExternalGameId: strconv.Itoa(int(entry.Game.Id)), HomeTeamExternalId: entry.Team1.TeamId, AwayTeamExternalId: entry.Team2.TeamId}
	if entry.Game.ValidTime() {
		game.GameModel.ScheduledAt = time.Time(entry.Game.ScheduledTime)
	}
	game.HomeTeamStat.TeamModel.Name = entry.Team1.Name
	game.AwayTeamStat.TeamModel.Name = entry.Team2.Name
	return game
}

func mergeSport(prior *CalendarGameEntity, next CalendarGameEntity) bool {
	a, b := &prior.Game, next.Game
	return prior.Team1.TeamId == next.Team1.TeamId && prior.Team2.TeamId == next.Team2.TeamId &&
		a.ValidTime() == b.ValidTime() && time.Time(a.ScheduledTime).Equal(time.Time(b.ScheduledTime)) &&
		mergeValue(&a.Periods, b.Periods) && mergeValue(&a.Score1, b.Score1) && mergeValue(&a.Score2, b.Score2)
}

func mergeValue(dst **int, value *int) bool {
	if *dst == nil {
		*dst = value
	}
	return value == nil || **dst == *value
}

func (s Adapter) readSportGame(entry CalendarGameEntity, game *games.GameStatEntity) bool {
	reject := func(reason string) bool { calendar.Skip(s.options, "SPORTOTEKA", *game, reason); return false }
	box, err := s.client.BoxScore(game.ExternalGameId)
	if err != nil || box.Status != "Ok" {
		return reject("Sportoteka box score request failed")
	}
	result := box.Result
	if err = reconcileSportGame(entry, &result); err != nil {
		return reject(err.Error())
	}
	mapped, err := s.transformer.Transform(result)
	if err != nil {
		game.HomeTeamStat.PlayerStats = mapped.HomeTeamStat.PlayerStats
		game.AwayTeamStat.PlayerStats = mapped.AwayTeamStat.PlayerStats
		return reject(err.Error())
	}
	mapped.ExternalGameId = game.ExternalGameId
	mapped.HomeTeamExternalId, mapped.AwayTeamExternalId = game.HomeTeamExternalId, game.AwayTeamExternalId
	mapped.HomeTeamStat.TeamModel.Name, mapped.AwayTeamStat.TeamModel.Name = entry.Team1.Name, entry.Team2.Name
	*game = mapped
	return true
}

func reconcileSportGame(entry CalendarGameEntity, result *GameBoxScoreEntity) error {
	if !sportFinal(result.Game.GameStatus) {
		status := result.Game.GameStatus
		if status != "Live" && status != "Scheduled" {
			status = "unknown"
		}
		return fmt.Errorf("status mismatch: calendar %s, protocol %s", entry.Game.GameStatus, status)
	}
	if result.Game.Id != entry.Game.Id || result.Game.Periods == nil || *result.Game.Periods <= 0 || !result.Game.ValidTime() ||
		!mergeSport(&entry, CalendarGameEntity{Game: result.Game, Team1: result.Team1, Team2: result.Team2}) {
		return errors.New("game ID, teams, time, periods or scores disagree")
	}
	// В заголовке протокола счёт может отсутствовать, тогда проверяем итог по календарю.
	result.Game.Score1, result.Game.Score2 = entry.Game.Score1, entry.Game.Score2
	return nil
}
