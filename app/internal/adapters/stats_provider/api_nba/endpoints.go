package api_nba

import (
	"IMP/app/internal/adapters/stats_provider/apisports"
	"IMP/app/internal/core/externalid"
	"IMP/app/internal/ports"
	"IMP/app/pkg/http"
	"fmt"
)

// BaseURL задаёт адрес API для импорта и ссылок на статистику.
const BaseURL = "https://" + host

// Endpoints хранит адреса API NBA без настроек доступа и сетевого клиента.
type Endpoints struct {
	baseUrl string
}

// NewEndpoints возвращает адреса API NBA без ключа доступа.
func NewEndpoints() Endpoints {
	return Endpoints{baseUrl: BaseURL}
}

// Games описывает запрос календаря. Нулевой номер и пустые строки не ограничивают выборку.
func (e Endpoints) Games(id int, date, leagueId, season, teamId, timezone string) http.Endpoint {
	return apisports.Games(e.baseUrl, apiKeyHeader, id, date, leagueId, season, teamId, timezone)
}

// PlayersStatistics описывает запрос статистики по игроку, матчу, команде и сезону.
func (e Endpoints) PlayersStatistics(playerId, gameId, teamId int, season string) http.Endpoint {
	return apisports.Endpoint(e.baseUrl+"/players/statistics", apiKeyHeader,
		map[string]int{"id": playerId, "game": gameId, "team": teamId}, map[string]string{"season": season})
}

// PlayerInfo описывает поиск игроков по непустым фильтрам.
func (e Endpoints) PlayerInfo(playerId int, name string, teamId, season int, country, search string) http.Endpoint {
	return apisports.Endpoint(e.baseUrl+"/players", apiKeyHeader,
		map[string]int{"id": playerId, "team": teamId, "season": season},
		map[string]string{"name": name, "country": country, "search": search})
}

// GameStatsEndpoint описывает запрос статистики всех игроков за один матч.
func (e Endpoints) GameStatsEndpoint(externalID string) (http.Endpoint, bool) {
	id, err := externalid.Numeric(externalID)
	if err != nil {
		return http.Endpoint{}, false
	}
	return e.PlayersStatistics(0, id, 0, ""), true
}

// Scope возвращает имя базы номеров, общей для всех турниров API NBA.
func (e Endpoints) Scope() string { return Name }

// CheckID проверяет запись номера игры или игрока.
func (e Endpoints) CheckID(id string) (bool, error) {
	present, err := externalid.CheckNumeric(id)
	if err != nil {
		return false, fmt.Errorf("%s: %w", Name, err)
	}
	return present, nil
}

var _ ports.StatsSource = Endpoints{}

const (
	host         = "v2.nba.api-sports.io"
	apiKeyHeader = "x-rapidapi-key"
)
