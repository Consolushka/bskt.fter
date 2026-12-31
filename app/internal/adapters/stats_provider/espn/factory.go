package espn

import (
	"IMP/app/internal/adapters/stats_provider/calendar"
	"IMP/app/internal/core/tournaments"
	"IMP/app/internal/ports"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Name — имя провайдера в настройках турнира и в сохранённых привязках.
const Name = "ESPN_NBA"

// Factory собирает опросы ESPN. Клиент один на фабрику, поэтому лимит запросов общий для всех турниров.
type Factory struct {
	client func() *Client
}

// NewFactory откладывает создание клиента до первого опроса: правила источника доступны и без настроек доступа.
func NewFactory(rateLimit int) Factory {
	return Factory{client: sync.OnceValue(func() *Client { return NewClient(rateLimit) })}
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

// StatsProvider создаёт опрос NBA. Настройки турнира не нужны: источник отдаёт одну лигу.
func (f Factory) StatsProvider(_ tournaments.TournamentProvider, options ports.PollOptions) (ports.StatsProvider, error) {
	adapter, err := NewAdapter(f.client(), NewEndpoints(), NewEntityTransformer(), options)
	if err != nil {
		return nil, fmt.Errorf("espn adapter: %w", err)
	}
	return adapter, nil
}
