package api_basketball

import (
	"IMP/app/internal/adapters/stats_provider/apisports"
	"IMP/app/internal/core/externalid"
	"IMP/app/internal/ports"
	"IMP/app/pkg/http"
	"fmt"
)

// BaseURL задаёт адрес API для импорта и ссылок на статистику.
const BaseURL = "https://v1.basketball.api-sports.io"

// Endpoints хранит адреса API Basketball без настроек доступа и сетевого клиента.
type Endpoints struct {
	baseUrl string
}

// NewEndpoints возвращает адреса API Basketball без ключа доступа.
func NewEndpoints() Endpoints {
	return Endpoints{baseUrl: BaseURL}
}

// Games описывает запрос календаря. Нулевой номер и пустые строки не ограничивают выборку.
func (e Endpoints) Games(id int, date, leagueId, season, teamId, timezone string) http.Endpoint {
	return apisports.Games(e.baseUrl, apiKeyHeader, id, date, leagueId, season, teamId, timezone)
}

// PlayersStatistics описывает запрос статистики по матчу, команде и игроку.
func (e Endpoints) PlayersStatistics(gameId, teamId, playerId int) http.Endpoint {
	return apisports.Endpoint(e.baseUrl+"/games/statistics/players", apiKeyHeader,
		map[string]int{"id": gameId, "team": teamId, "player": playerId}, nil)
}

// PlayerInfo описывает запрос карточки игрока. Ноль снимает фильтр по номеру.
func (e Endpoints) PlayerInfo(playerId int) http.Endpoint {
	return apisports.Endpoint(e.baseUrl+"/players", apiKeyHeader, map[string]int{"id": playerId}, nil)
}

// TeamStatistics описывает запрос командной статистики по матчу и команде.
func (e Endpoints) TeamStatistics(gameId, teamId int) http.Endpoint {
	return apisports.Endpoint(e.baseUrl+"/games/statistics/teams", apiKeyHeader, map[string]int{"id": gameId, "team": teamId}, nil)
}

// Leagues описывает запрос лиг. Ноль снимает фильтр по номеру.
func (e Endpoints) Leagues(leagueId int) http.Endpoint {
	return apisports.Endpoint(e.baseUrl+"/leagues", apiKeyHeader, map[string]int{"id": leagueId}, nil)
}

// GameStatsEndpoint описывает запрос статистики всех игроков за один матч.
func (e Endpoints) GameStatsEndpoint(externalID string) (http.Endpoint, bool) {
	id, err := externalid.Numeric(externalID)
	if err != nil {
		return http.Endpoint{}, false
	}
	return e.PlayersStatistics(id, 0, 0), true
}

// Scope возвращает имя базы номеров, общей для всех турниров API Basketball.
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

const apiKeyHeader = "x-apisports-key"
