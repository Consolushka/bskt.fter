package espn

import (
	"IMP/app/pkg/http"
	"context"
	"errors"
	"fmt"
	"time"

	"golang.org/x/time/rate"
)

type ClientInterface interface {
	// Scoreboard: date — YYYYMMDD, календарный день US Eastern.
	Scoreboard(date string) (ScoreboardResponse, error)
	Summary(eventId string) (SummaryResponse, error)
	Athlete(id string) (AthleteResponse, error)
}

// Client получает данные ESPN с ограничением частоты запросов.
type Client struct {
	// Endpoints задаёт адреса запросов к источнику.
	Endpoints
	limiter *rate.Limiter
	headers map[string]string
}

// NewClient создаёт клиент ESPN с отдельным адресом для биографий.
func NewClient(rateLimit int) *Client {
	// При нуле time.Minute/0 паникует (как в api_nba), поэтому без лимита — бесконечный лимитер.
	limiter := rate.NewLimiter(rate.Inf, 1)
	if rateLimit > 0 {
		limiter = rate.NewLimiter(rate.Every(time.Minute/time.Duration(rateLimit)), 1)
	}

	return &Client{
		Endpoints: NewEndpoints(),
		limiter:   limiter,
		headers:   map[string]string{"User-Agent": "Argus/1.0 (+bskt.imp)"},
	}
}

// Scoreboard загружает календарь игр за один день.
func (c Client) Scoreboard(date string) (ScoreboardResponse, error) {
	resp, err := get[ScoreboardResponse](c, c.Endpoints.Scoreboard(date).URL)
	if err != nil {
		return resp, fmt.Errorf("scoreboard %s returned error: %w", date, err)
	}
	return resp, nil
}

// Summary загружает протокол матча по номеру события.
func (c Client) Summary(eventId string) (SummaryResponse, error) {
	endpoint, ok := c.GameStatsEndpoint(eventId)
	if !ok {
		return SummaryResponse{}, errors.New("invalid ESPN game ID")
	}
	resp, err := get[SummaryResponse](c, endpoint.URL)
	if err != nil {
		return resp, fmt.Errorf("summary %s returned error: %w", eventId, err)
	}
	return resp, nil
}

// Athlete загружает карточку игрока по номеру ESPN.
func (c Client) Athlete(id string) (AthleteResponse, error) {
	endpoint, ok := c.Endpoints.Athlete(id)
	if !ok {
		return AthleteResponse{}, errors.New("invalid ESPN player ID")
	}
	resp, err := get[AthleteResponse](c, endpoint.URL)
	if err != nil {
		return resp, fmt.Errorf("athlete %s returned error: %w", id, err)
	}
	return resp, nil
}

const requestTimeout = 30 * time.Second

func get[T any](c Client, url string) (T, error) {
	// Ожидание лимитера — на фоновом контексте, чтобы оно не съедало таймаут запроса.
	_ = c.limiter.Wait(context.Background())

	ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
	defer cancel()

	return http.GetWithContext[T](ctx, url, &c.headers)
}
