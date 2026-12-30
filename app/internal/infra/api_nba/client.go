package api_nba

import (
	"IMP/app/pkg/http"
	"context"
	"time"

	"golang.org/x/time/rate"
)

type ClientInterface interface {
	Games(id int, date string, leagueId string, season string, teamId string, timezone string) (GamesResponse, error)
	PlayersStatistics(playerId int, gameId int, teamId int, season string) (PlayerStatisticResponse, error)
	PlayerInfo(playerId int, name string, teamId int, season int, country string, search string) (PlayersResponse, error)
}

// Client получает данные API NBA с ограничением частоты запросов.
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
func (c Client) Games(id int, date, leagueId, season, teamId, timezone string) (GamesResponse, error) {
	return get[GamesResponse](c, c.Endpoints.Games(id, date, leagueId, season, teamId, timezone))
}

// PlayersStatistics загружает статистику игроков с указанными фильтрами.
func (c Client) PlayersStatistics(playerId, gameId, teamId int, season string) (PlayerStatisticResponse, error) {
	return get[PlayerStatisticResponse](c, c.Endpoints.PlayersStatistics(playerId, gameId, teamId, season))
}

// PlayerInfo загружает данные игроков с указанными фильтрами.
func (c Client) PlayerInfo(playerId int, name string, teamId, season int, country, search string) (PlayersResponse, error) {
	return get[PlayersResponse](c, c.Endpoints.PlayerInfo(playerId, name, teamId, season, country, search))
}

func get[T any](c Client, endpoint http.Endpoint) (T, error) {
	if c.limiter != nil {
		_ = c.limiter.Wait(context.Background())
	}
	headers := map[string]string{endpoint.APIKeyHeader: c.token, "x-rapidapi-host": host}
	return http.Get[T](endpoint.URL, &headers)
}
