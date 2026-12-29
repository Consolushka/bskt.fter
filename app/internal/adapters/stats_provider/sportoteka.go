package stats_provider

import (
	"IMP/app/internal/core/externalid"
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/players"
	"IMP/app/internal/infra/calendar"
	"IMP/app/internal/infra/sportoteka"
	"IMP/app/internal/ports"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// SportotekaStatsProviderAdapter получает календарь и протоколы соревнования.
type SportotekaStatsProviderAdapter struct {
	tag         string
	year        int
	client      sportoteka.ClientInterface
	transformer sportoteka.EntityTransformer
	options     ports.PollOptions
}

// NewSportotekaStatsProvider связывает клиента с соревнованием и сезоном.
func NewSportotekaStatsProvider(client sportoteka.ClientInterface, tag string, year int, options ports.PollOptions) SportotekaStatsProviderAdapter {
	return SportotekaStatsProviderAdapter{tag: tag, year: year, client: client, transformer: sportoteka.NewEntityTransformer(), options: options}
}

// GetPlayerBio не делает запроса, данные игрока уже есть в протоколе.
func (s SportotekaStatsProviderAdapter) GetPlayerBio(string) (players.PlayerBioEntity, error) {
	return players.PlayerBioEntity{}, nil
}

// GetGamesStatsByPeriod запрашивает по одному протоколу на каждую согласованную завершённую игру.
func (s SportotekaStatsProviderAdapter) GetGamesStatsByPeriod(from, to time.Time) ([]games.GameStatEntity, error) {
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
	entries := make(map[calendar.GameID]sportoteka.CalendarGameEntity)
	var order []calendar.GameID
	conflict := make(map[calendar.GameID]bool)
	for _, entry := range response.Items {
		if !sportFinal(entry.Game.GameStatus) {
			continue
		}
		id := entry.Game.Id
		if id <= 0 {
			skip(s.options, "SPORTOTEKA", sportGame(entry), "invalid game ID")
			continue
		}
		prior, seen := entries[id]
		if !seen {
			order = append(order, id)
			entries[id] = entry
			continue
		}
		if !mergeSport(&prior, entry) {
			conflict[id] = true
		}
		entries[id] = prior
	}
	result := make([]games.GameStatEntity, 0, len(order))
	for _, id := range order {
		entry := entries[id]
		game := sportGame(entry)
		switch {
		case conflict[id]:
			skip(s.options, "SPORTOTEKA", game, "conflicting calendar entries")
		case !entry.Game.ValidTime():
			skip(s.options, "SPORTOTEKA", game, "invalid game time")
		case entry.Team1.TeamId <= 0 || entry.Team2.TeamId <= 0 || entry.Team1.TeamId == entry.Team2.TeamId:
			skip(s.options, "SPORTOTEKA", game, "invalid team IDs")
		default:
			if s.readSportGame(entry, &game) {
				result = append(result, game)
			}
		}
	}
	return result, nil
}

// EnrichGameStats возвращает уже загруженный вместе с календарём протокол.
func (s SportotekaStatsProviderAdapter) EnrichGameStats(game games.GameStatEntity) (games.GameStatEntity, error) {
	if _, err := externalid.Numeric(game.ExternalGameId); err != nil {
		return game, fmt.Errorf("game: %w", err)
	}
	return game, nil
}

var _ ports.StatsProvider = (*SportotekaStatsProviderAdapter)(nil)

func sportFinal(status string) bool { return status == "Result" || status == "ResultConfirmed" }

func sportGame(entry sportoteka.CalendarGameEntity) games.GameStatEntity {
	game := games.GameStatEntity{ExternalGameId: strconv.Itoa(int(entry.Game.Id)), HomeTeamExternalId: entry.Team1.TeamId, AwayTeamExternalId: entry.Team2.TeamId}
	if entry.Game.ValidTime() {
		game.GameModel.ScheduledAt = time.Time(entry.Game.ScheduledTime)
	}
	game.HomeTeamStat.TeamModel.Name = entry.Team1.Name
	game.AwayTeamStat.TeamModel.Name = entry.Team2.Name
	return game
}

func mergeSport(prior *sportoteka.CalendarGameEntity, next sportoteka.CalendarGameEntity) bool {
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

func (s SportotekaStatsProviderAdapter) readSportGame(entry sportoteka.CalendarGameEntity, game *games.GameStatEntity) bool {
	reject := func(reason string) bool { skip(s.options, "SPORTOTEKA", *game, reason); return false }
	box, err := s.client.BoxScore(game.ExternalGameId)
	if err != nil || box.Status != "Ok" {
		return reject("Sportoteka box score request failed")
	}
	result := box.Result
	if !sportFinal(result.Game.GameStatus) {
		status := result.Game.GameStatus
		if status != "Live" && status != "Scheduled" {
			status = "unknown"
		}
		return reject(fmt.Sprintf("status mismatch: calendar %s, protocol %s", entry.Game.GameStatus, status))
	}
	if result.Game.Id != entry.Game.Id || result.Game.Periods == nil || *result.Game.Periods <= 0 || !result.Game.ValidTime() ||
		!mergeSport(&entry, sportoteka.CalendarGameEntity{Game: result.Game, Team1: result.Team1, Team2: result.Team2}) {
		return reject("game ID, teams, time, periods or scores disagree")
	}
	// В заголовке протокола счёт может отсутствовать, тогда проверяем итог по календарю.
	result.Game.Score1, result.Game.Score2 = entry.Game.Score1, entry.Game.Score2
	mapped, err := s.transformer.Transform(result)
	if err != nil {
		game.HomeTeamStat.PlayerStats = mapped.HomeTeamStat.PlayerStats
		game.AwayTeamStat.PlayerStats = mapped.AwayTeamStat.PlayerStats
		return reject(err.Error())
	}
	game.GameModel = mapped.GameModel
	game.HomeTeamStat, game.AwayTeamStat = mapped.HomeTeamStat, mapped.AwayTeamStat
	game.HomeTeamStat.TeamModel.Name, game.AwayTeamStat.TeamModel.Name = entry.Team1.Name, entry.Team2.Name
	return true
}
