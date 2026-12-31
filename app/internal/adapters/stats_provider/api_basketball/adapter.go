package api_basketball

import (
	"IMP/app/internal/adapters/stats_provider/calendar"
	"IMP/app/internal/core/externalid"
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/players"
	"IMP/app/internal/ports"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// Adapter получает календарь, протоколы и карточки игроков.
type Adapter struct {
	client   ClientInterface
	source   Endpoints
	options  ports.PollOptions
	leagueId int

	entityTransformer EntityTransformer
}

// GetTournamentPeriod получает плановые даты сезона.
func (a Adapter) GetTournamentPeriod(season string) (time.Time, time.Time, error) {
	resp, err := a.client.Leagues(a.leagueId)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("leagues with %d from %s returned error: %w", a.leagueId, reflect.TypeOf(a.client), err)
	}

	start, end, err := a.entityTransformer.MapLeaguePeriod(resp, season)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("MapLeaguePeriod returned error: %w", err)
	}

	return start, end, nil
}

// GetPlayerBio выбирает единственную карточку с запрошенным номером.
func (a Adapter) GetPlayerBio(id string) (players.PlayerBioEntity, error) {
	intId, err := externalid.Numeric(id)
	if err != nil {
		return players.PlayerBioEntity{}, fmt.Errorf("player: %w", err)
	}
	response, err := a.client.PlayerInfo(intId)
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
		entity.FullName = strings.TrimSpace(row.Name)
	}
	if !found {
		return players.PlayerBioEntity{}, errors.New("missing requested player biography")
	}
	return entity, nil
}

// GetGamesStatsByPeriod проверяет календарь каждого дня и собирает завершённые игры без повторов.
func (a Adapter) GetGamesStatsByPeriod(from, to time.Time) ([]games.GameStatEntity, error) {
	var entries []calendar.Entry
	for day := from.UTC().Truncate(24 * time.Hour); !day.After(to); day = day.AddDate(0, 0, 1) {
		date := day.Format(time.DateOnly)
		response, err := a.client.Games(0, date, "", "", "", "")
		if err != nil {
			return nil, fmt.Errorf("games for %s: %w", date, err)
		}
		if len(response.Errors) > 0 || response.Response == nil {
			return nil, fmt.Errorf("invalid games response for %s", date)
		}
		for _, raw := range response.Response {
			if raw.League.Id != a.leagueId || raw.Status.Short != "FT" && raw.Status.Short != "AOT" {
				continue
			}
			game := a.entityTransformer.TransformWithoutPlayers(raw)
			game.ExternalGameId = strconv.Itoa(int(raw.Id))
			game.HomeTeamExternalId = raw.Teams.Home.Id
			game.AwayTeamExternalId = raw.Teams.Away.Id
			if game.GameModel.ScheduledAt.IsZero() {
				game.RetryDateUTC = day
			}
			entries = append(entries, calendar.Entry{Game: game})
		}
	}
	return calendar.Unique(entries, "API_BASKETBALL", a.options), nil
}

// EnrichGameStats запрашивает строки игроков и сверяет их с игрой календаря.
func (a Adapter) EnrichGameStats(game games.GameStatEntity) (games.GameStatEntity, error) {
	gameId, err := externalid.Numeric(game.ExternalGameId)
	if err != nil {
		return games.GameStatEntity{}, fmt.Errorf("game: %w", err)
	}
	playerStatsResponse, err := a.client.PlayersStatistics(gameId, 0, 0)
	if err != nil {
		return games.GameStatEntity{}, fmt.Errorf("PlayersStatistics with %v from %s returned error: %w", gameId, reflect.TypeOf(a.client), err)
	}

	err = a.entityTransformer.MapPlayerStatistics(playerStatsResponse, &game)
	if err != nil {
		return games.GameStatEntity{}, fmt.Errorf("MapPlayerStatistics returned error: %w", err)
	}

	return game, nil
}

// NewAdapter создаёт адаптер источника статистики.
func NewAdapter(client ClientInterface, source Endpoints, transformer EntityTransformer, leagueId int, options ports.PollOptions) Adapter {
	return Adapter{options: options, leagueId: leagueId,
		client: client, source: source,
		entityTransformer: transformer,
	}
}

// Source возвращает правила номеров и адреса источника.
func (a Adapter) Source() ports.StatsSource { return a.source }

// RegulationMinutes возвращает длину матча без овертайма, если в турнире она не указана.
func (a Adapter) RegulationMinutes() int { return 40 }

// NeedsBio проверяет только имя: дату рождения источник не сообщает.
func (a Adapter) NeedsBio(player players.PlayerModel) bool {
	return strings.TrimSpace(player.FullName) == ""
}

var _ ports.TournamentPeriodProvider = (*Adapter)(nil)
var _ ports.StatsProvider = (*Adapter)(nil)
