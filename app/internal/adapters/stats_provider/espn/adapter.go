package espn

import (
	"IMP/app/internal/adapters/stats_provider/calendar"
	"IMP/app/internal/core/externalid"
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/players"
	"IMP/app/internal/ports"
	"errors"
	"fmt"
	"strings"
	"time"

	// Дни ESPN считаются по нью-йоркскому времени. Описание этого часового пояса встраиваем
	// в саму программу, чтобы не зависеть от того, есть ли база часовых поясов на сервере.
	_ "time/tzdata"
)

// Adapter импортирует матчи NBA из ESPN.
type Adapter struct {
	options           ports.PollOptions
	client            ClientInterface
	source            Endpoints
	entityTransformer EntityTransformer
	location          *time.Location // America/New_York
}

// NewAdapter задаёт часовой пояс календаря ESPN.
func NewAdapter(client ClientInterface, source Endpoints, transformer EntityTransformer, options ports.PollOptions) (Adapter, error) {
	location, err := time.LoadLocation("America/New_York")
	if err != nil {
		return Adapter{}, fmt.Errorf("load America/New_York location: %w", err)
	}

	return Adapter{
		options: options, client: client, source: source,
		entityTransformer: transformer,
		location:          location,
	}, nil
}

// Source возвращает правила номеров и адреса источника.
func (a Adapter) Source() ports.StatsSource { return a.source }

// RegulationMinutes возвращает длину матча без овертайма, если в турнире она не указана.
func (a Adapter) RegulationMinutes() int { return 48 }

// NeedsBio просит карточку, если в протоколе нет имени или даты рождения.
func (a Adapter) NeedsBio(player players.PlayerModel) bool {
	return strings.TrimSpace(player.FullName) == "" || !players.IsKnownBirthDate(player.BirthDate)
}

// GetGamesStatsByPeriod сверяет копии завершённых игр за дни по времени Нью-Йорка.
func (a Adapter) GetGamesStatsByPeriod(from, to time.Time) ([]games.GameStatEntity, error) {
	start := from.In(a.location)
	end := to.In(a.location)
	day := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, a.location)
	last := time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, a.location)

	var entries []calendar.Entry
	for d := day; !d.After(last); d = d.AddDate(0, 0, 1) {
		date := d.Format("20060102")

		resp, err := a.client.Scoreboard(date)
		if err != nil {
			return nil, fmt.Errorf("scoreboard for %s returned error: %w", date, err)
		}

		if resp.Events == nil {
			return nil, fmt.Errorf("missing scoreboard events for %s", date)
		}
		for _, event := range resp.Events {
			game, ok, parseErr := a.entityTransformer.TransformEvent(event)
			if parseErr != nil {
				game.ExternalGameId = string(event.Id)
				entries = append(entries, calendar.Entry{Game: game, Reason: "invalid event, time or teams"})
				continue
			}
			if ok {
				entries = append(entries, calendar.Entry{Game: game})
			}
		}
	}
	return calendar.Unique(entries, "ESPN_NBA", a.options), nil
}

// EnrichGameStats проверяет протокол и сверяет итог при наличии обеих сторон.
func (a Adapter) EnrichGameStats(game games.GameStatEntity) (games.GameStatEntity, error) {
	if ok, _ := externalid.ESPN(game.ExternalGameId); !ok {
		return game, errors.New("invalid ESPN game ID")
	}

	// На любой ошибке возвращаем входную игру: процессор пишет предупреждение с полями из неё.
	resp, err := a.client.Summary(game.ExternalGameId)
	if err != nil {
		return game, fmt.Errorf("ESPN event %s (%s): summary returned error: %w", game.ExternalGameId, game.GameModel.Title, err)
	}

	err = a.entityTransformer.MapBoxScore(resp, &game)
	if err != nil {
		return game, fmt.Errorf("ESPN event %s (%s): transform returned error: %w", game.ExternalGameId, game.GameModel.Title, err)
	}

	if len(game.HomeTeamStat.PlayerStats) == 0 || len(game.AwayTeamStat.PlayerStats) == 0 {
		return game, nil
	}
	err = a.entityTransformer.VerifyTotals(game)
	if err != nil {
		return game, fmt.Errorf("ESPN event %s (%s): verify returned error: %w", game.ExternalGameId, game.GameModel.Title, games.ProtocolError(err.Error()))
	}

	return game, nil
}

// GetPlayerBio проверяет номер карточки перед чтением имени и даты рождения.
func (a Adapter) GetPlayerBio(id string) (players.PlayerBioEntity, error) {
	if ok, _ := externalid.ESPN(id); !ok {
		return players.PlayerBioEntity{}, errors.New("invalid ESPN player ID")
	}
	resp, err := a.client.Athlete(id)
	if err != nil {
		return players.PlayerBioEntity{}, fmt.Errorf("ESPN athlete %s: %w", id, err)
	}

	if resp.Id != id {
		return players.PlayerBioEntity{}, errors.New("ESPN athlete ID mismatch")
	}
	bio, err := a.entityTransformer.MapAthleteBio(resp)
	if err != nil {
		return players.PlayerBioEntity{}, fmt.Errorf("ESPN athlete %s: map returned error: %w", id, err)
	}

	return bio, nil
}

var _ ports.StatsProvider = (*Adapter)(nil)
