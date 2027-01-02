package api_basketball

import (
	"IMP/app/pkg/http"
	"context"
	"time"

	"golang.org/x/time/rate"
)

type ClientInterface interface {
	Games(id int, date string, leagueId string, season string, teamId string, timezone string) (GamesResponse, error)
	TeamStatistics(gameId int, teamId int) (TeamStatsResponse, error)
	PlayersStatistics(gameId int, teamId int, playerId int) (PlayerStatsResponse, error)
	PlayerInfo(playerId int) (PlayerInfoResponse, error)
	Leagues(leagueId int) (LeaguesResponse, error)
}

// Client получает данные API Basketball с ограничением частоты запросов.
type Client struct {
	// Endpoints задаёт адреса запросов к источнику.
	Endpoints
	token   string
	limiter *rate.Limiter
}

// NewClient создаёт клиент с указанным адресом API и ключом доступа.
func NewClient(baseUrl string, token string, rateLimit int) *Client {
	return &Client{
		Endpoints: Endpoints{baseUrl: baseUrl},
		token:     token,
		limiter:   rate.NewLimiter(rate.Every(time.Minute/time.Duration(rateLimit)), 1),
	}
}

// Games загружает календарь игр с указанными фильтрами.
func (c *Client) Games(id int, date, leagueId, season, teamId, timezone string) (GamesResponse, error) {
	return get[GamesResponse](c, c.Endpoints.Games(id, date, leagueId, season, teamId, timezone))
}

// PlayersStatistics загружает статистику игроков с указанными фильтрами.
func (c *Client) PlayersStatistics(gameId, teamId, playerId int) (PlayerStatsResponse, error) {
	return get[PlayerStatsResponse](c, c.Endpoints.PlayersStatistics(gameId, teamId, playerId))
}

// PlayerInfo загружает данные игроков с указанными фильтрами.
func (c *Client) PlayerInfo(playerId int) (PlayerInfoResponse, error) {
	return get[PlayerInfoResponse](c, c.Endpoints.PlayerInfo(playerId))
}

// TeamStatistics загружает командную статистику с указанными фильтрами.
func (c *Client) TeamStatistics(gameId, teamId int) (TeamStatsResponse, error) {
	return get[TeamStatsResponse](c, c.Endpoints.TeamStatistics(gameId, teamId))
}

// Leagues загружает данные лиг с указанными фильтрами.
func (c *Client) Leagues(leagueId int) (LeaguesResponse, error) {
	return get[LeaguesResponse](c, c.Endpoints.Leagues(leagueId))
}

func get[T any](c *Client, endpoint http.Endpoint) (T, error) {
	if c.limiter != nil {
		_ = c.limiter.Wait(context.Background())
	}
	headers := map[string]string{endpoint.APIKeyHeader: c.token}
	return http.Get[T](endpoint.URL, &headers)
}
