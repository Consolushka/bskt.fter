package infobasket

import (
	"IMP/app/pkg/http"
	"context"
	"errors"
	"time"

	"golang.org/x/time/rate"
)

type ClientInterface interface {
	BoxScore(gameId string) (GameBoxScoreResponse, error)
	ScheduledGames(compId int) ([]GameScheduleDto, error)
}

// Client получает данные Infobasket с ограничением частоты запросов.
type Client struct {
	// Endpoints задаёт адреса запросов к источнику.
	Endpoints
	limiter *rate.Limiter
}

// BoxScore загружает протокол матча по номеру игры.
func (c *Client) BoxScore(gameId string) (GameBoxScoreResponse, error) {
	endpoint, ok := c.GameStatsEndpoint(gameId)
	if !ok {
		return GameBoxScoreResponse{}, errors.New("invalid game ID")
	}
	_ = c.limiter.Wait(context.Background())
	return http.Get[GameBoxScoreResponse](endpoint.URL, nil)
}

// ScheduledGames загружает календарь соревнования.
func (c *Client) ScheduledGames(compId int) ([]GameScheduleDto, error) {
	_ = c.limiter.Wait(context.Background())
	return http.Get[[]GameScheduleDto](c.Endpoints.ScheduledGames(compId).URL, nil)
}

// NewLimiter создаёт ограничитель, общий для всех поддоменов Infobasket.
func NewLimiter(perMinute int) *rate.Limiter {
	return rate.NewLimiter(rate.Every(time.Minute/time.Duration(perMinute)), 1)
}

// NewInfobasketClient принимает проверенный поддомен в нижнем регистре, общий с кешем расписания.
func NewInfobasketClient(leadHost string, limiter *rate.Limiter) *Client {
	return &Client{Endpoints: endpoints(leadHost), limiter: limiter}
}
