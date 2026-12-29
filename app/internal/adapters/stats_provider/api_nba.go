package stats_provider

import (
	"IMP/app/internal/core/externalid"
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/players"
	"IMP/app/internal/infra/api_nba"
	"IMP/app/internal/ports"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// ApiNbaStatsProviderAdapter получает календарь, протоколы и карточки игроков.
type ApiNbaStatsProviderAdapter struct {
	client  api_nba.ClientInterface
	options ports.PollOptions
	now     func() time.Time

	entityTransformer api_nba.EntityTransformer
}

// GetPlayerBio выбирает единственную карточку с запрошенным номером.
func (a ApiNbaStatsProviderAdapter) GetPlayerBio(id string) (players.PlayerBioEntity, error) {
	intId, err := externalid.Numeric(id)
	if err != nil {
		return players.PlayerBioEntity{}, fmt.Errorf("player: %w", err)
	}
	response, err := a.client.PlayerInfo(intId, "", 0, 0, "", "")
	if err != nil {
		return players.PlayerBioEntity{}, fmt.Errorf("playerInfo: %w", err)
	}
	if len(response.Errors) > 0 {
		return players.PlayerBioEntity{}, errors.New("provider rejected biography request")
	}
	var entity players.PlayerBioEntity
	found := false
	for _, row := range response.Response {
		if row.Id != intId {
			continue
		}
		if found {
			return players.PlayerBioEntity{}, errors.New("duplicate player biography")
		}
		found = true
		entity.FullName = strings.TrimSpace(row.Firstname + " " + row.Lastname)
		if row.Birth.Date != "" {
			entity.BirthDate, err = time.Parse(time.DateOnly, row.Birth.Date)
			if err != nil {
				return players.PlayerBioEntity{}, errors.New("invalid birth date")
			}
		}
	}
	if !found {
		return players.PlayerBioEntity{}, errors.New("missing requested player biography")
	}
	return entity, nil
}

// GetGamesStatsByPeriod проверяет календарь каждого дня и собирает завершённые игры без повторов.
func (a ApiNbaStatsProviderAdapter) GetGamesStatsByPeriod(from, to time.Time) ([]games.GameStatEntity, error) {
	var entries []calendarEntry
	now := a.now()
	for day := from.UTC().Truncate(24 * time.Hour); !day.After(to); day = day.AddDate(0, 0, 1) {
		if skipNBADate(day, to, now) {
			if a.options.OnSkippedDate != nil {
				a.options.OnSkippedDate(day)
			}
			continue
		}
		dailyGames, err := a.gamesForDay(day)
		if err != nil {
			return nil, err
		}
		for _, raw := range dailyGames {
			if raw.Status.Short != 3 {
				continue
			}
			game := a.entityTransformer.TransformWithoutPlayers(raw)
			game.ExternalGameId = strconv.Itoa(int(raw.Id))
			game.HomeTeamExternalId = raw.Teams.Home.Id
			game.AwayTeamExternalId = raw.Teams.Visitors.Id
			if game.GameModel.ScheduledAt.IsZero() {
				game.RetryDateUTC = day
			}
			entries = append(entries, calendarEntry{game: game, periods: raw.Periods.Total})
		}
	}
	return uniqueGames(entries, "API_NBA", a.options), nil
}

// EnrichGameStats запрашивает строки игроков и сверяет их с игрой календаря.
func (a ApiNbaStatsProviderAdapter) EnrichGameStats(game games.GameStatEntity) (games.GameStatEntity, error) {
	gameId, err := externalid.Numeric(game.ExternalGameId)
	if err != nil {
		return games.GameStatEntity{}, fmt.Errorf("game: %w", err)
	}
	playerStatsResponse, err := a.client.PlayersStatistics(0, gameId, 0, "")
	if err != nil {
		return games.GameStatEntity{}, fmt.Errorf("PlayersStatistics with %v from %s returned error: %w", gameId, reflect.TypeOf(a.client), err)
	}

	err = a.entityTransformer.MapPlayerStatistics(playerStatsResponse, &game)
	if err != nil {
		return games.GameStatEntity{}, fmt.Errorf("MapPlayerStatistics returned error: %w", err)
	}

	return game, nil
}

// NewApiNbaStatsProviderAdapter создаёт адаптер источника статистики.
func NewApiNbaStatsProviderAdapter(client api_nba.ClientInterface, options ports.PollOptions) ApiNbaStatsProviderAdapter {
	return ApiNbaStatsProviderAdapter{options: options, now: time.Now,
		client:            client,
		entityTransformer: api_nba.NewEntityTransformer(),
	}
}

func (a ApiNbaStatsProviderAdapter) gamesForDay(day time.Time) ([]api_nba.GameEntity, error) {
	date := day.Format(time.DateOnly)
	response, err := a.client.Games(0, date, "", "", "", "")
	if err != nil {
		return nil, fmt.Errorf("games for %s: %w", date, err)
	}
	if len(response.Errors) > 0 || response.Response == nil || response.Results != len(response.Response) {
		return nil, fmt.Errorf("invalid games response for %s", date)
	}
	return response.Response, nil
}

func skipNBADate(day, to, now time.Time) bool {
	return now.Sub(to) < 48*time.Hour && now.Sub(day) > 48*time.Hour
}

var _ ports.StatsProvider = (*ApiNbaStatsProviderAdapter)(nil)
