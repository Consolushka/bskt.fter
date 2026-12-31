package api_basketball

import (
	"IMP/app/internal/adapters/stats_provider/calendar"
	"IMP/app/internal/core/tournaments"
	"IMP/app/internal/ports"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"
)

// Name — имя провайдера в настройках турнира и в сохранённых привязках.
const Name = "API_BASKETBALL"

// Factory собирает опросы API Basketball. Клиент один на фабрику, поэтому лимит запросов общий для всех турниров.
type Factory struct {
	client func() *Client
}

// NewFactory откладывает создание клиента до первого опроса: правила источника доступны и без настроек доступа.
func NewFactory(apiKey string, rateLimit int) Factory {
	return Factory{client: sync.OnceValue(func() *Client { return NewClient(BaseURL, apiKey, rateLimit) })}
}

// Source возвращает правила источника, если scope совпадает с именем провайдера.
func (f Factory) Source(scope string) (ports.StatsSource, error) {
	if scope != Name {
		return nil, errors.New("scope must be " + Name)
	}
	return NewEndpoints(), nil
}

// SearchFrom захватывает игры, которые начались до периода, а завершились внутри него.
func (f Factory) SearchFrom(from time.Time, _ bool) time.Time {
	return from.Add(-calendar.SearchMargin)
}

// StatsProvider создаёт опрос лиги, номер которой записан в настройках турнира.
func (f Factory) StatsProvider(settings tournaments.TournamentProvider, options ports.PollOptions) (ports.StatsProvider, error) {
	if settings.ExternalId == nil {
		return nil, errors.New("external id (league id) must be set")
	}
	leagueId, err := strconv.Atoi(*settings.ExternalId)
	if err != nil {
		return nil, fmt.Errorf("atoi %v returned error: %w", *settings.ExternalId, err)
	}
	return NewAdapter(f.client(), NewEndpoints(), NewEntityTransformer(), leagueId, options), nil
}
