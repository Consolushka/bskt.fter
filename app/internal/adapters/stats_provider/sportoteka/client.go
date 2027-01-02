package sportoteka

import (
	"IMP/app/pkg/http"
	"context"
	"errors"
	"time"

	"golang.org/x/time/rate"
)

type ClientInterface interface {
	BoxScore(gameId string) (GameBoxScoreResponse, error)
	Calendar(tag string, year int, from time.Time, to time.Time) (CalendarResponse, error)
}

// Client получает данные Sportoteka с ограничением частоты запросов.
type Client struct {
	// Endpoints задаёт адреса запросов к источнику.
	Endpoints
	limiter *rate.Limiter
}

// Calendar загружает календарь соревнования за указанный период.
func (c Client) Calendar(tag string, year int, from time.Time, to time.Time) (CalendarResponse, error) {
	_ = c.limiter.Wait(context.Background())
	return http.Get[CalendarResponse](c.Endpoints.Calendar(tag, year, from, to).URL, nil)
}

// BoxScore загружает протокол матча.
func (c Client) BoxScore(gameId string) (GameBoxScoreResponse, error) {
	endpoint, ok := c.GameStatsEndpoint(gameId)
	if !ok {
		return GameBoxScoreResponse{}, errors.New("invalid game ID")
	}
	_ = c.limiter.Wait(context.Background())
	return http.Get[GameBoxScoreResponse](endpoint.URL, nil)
}

// NewClient создаёт клиент Sportoteka с заданным числом запросов в минуту.
func NewClient(rateLimit int) Client {
	return Client{
		Endpoints: NewEndpoints(),
		limiter:   rate.NewLimiter(rate.Every(time.Minute/time.Duration(rateLimit)), 1),
	}
}
