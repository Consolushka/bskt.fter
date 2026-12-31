package sportoteka

import (
	"IMP/app/internal/adapters/stats_provider/calendar"
	"IMP/app/internal/core/tournaments"
	"IMP/app/internal/ports"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Name — имя провайдера в настройках турнира и в сохранённых привязках.
const Name = "SPORTOTEKA"

// Factory собирает опросы Sportoteka. Клиент один на фабрику, поэтому лимит запросов общий для всех турниров.
type Factory struct {
	client func() Client
}

// NewFactory откладывает создание клиента до первого опроса: правила источника доступны и без настроек доступа.
func NewFactory(rateLimit int) Factory {
	return Factory{client: sync.OnceValue(func() Client { return NewClient(rateLimit) })}
}

// Source возвращает правила источника, если scope совпадает с именем провайдера.
func (f Factory) Source(scope string) (ports.StatsSource, error) {
	if scope != Name {
		return nil, errors.New("scope must be " + Name)
	}
	return NewEndpoints(), nil
}

// SearchFrom при ручном опросе не расширяет период: оператор задаёт его точно.
func (f Factory) SearchFrom(from time.Time, manual bool) time.Time {
	if manual {
		return from
	}
	return from.Add(-calendar.SearchMargin)
}

// StatsProvider создаёт опрос соревнования. Тег соревнования и сезон берутся из настроек турнира.
func (f Factory) StatsProvider(settings tournaments.TournamentProvider, options ports.PollOptions) (ports.StatsProvider, error) {
	if settings.ExternalId == nil {
		return nil, errors.New("external id must be set")
	}
	var params *struct {
		Year *int `json:"year"`
	}
	if len(settings.Params) > 0 {
		if err := json.Unmarshal(settings.Params, &params); err != nil {
			return nil, fmt.Errorf("params: %w", err)
		}
	}
	if params == nil {
		return nil, errors.New("params must be set")
	}
	if params.Year == nil {
		return nil, errors.New("year must be set")
	}
	return NewAdapter(f.client(), NewEndpoints(), NewEntityTransformer(), *settings.ExternalId, *params.Year, options), nil
}
