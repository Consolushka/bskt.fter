package infobasket

import (
	"IMP/app/internal/adapters/stats_provider/calendar"
	"IMP/app/internal/core/tournaments"
	"IMP/app/internal/ports"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// Name — имя провайдера в настройках турнира и в сохранённых привязках.
const Name = "INFOBASKET"

// Factory собирает опросы Infobasket. Клиент привязан к поддомену, поэтому общим для всех турниров остаётся ограничитель.
type Factory struct {
	limiter func() *rate.Limiter
}

// NewFactory откладывает создание ограничителя до первого опроса: правила источника доступны и без настроек лимита.
func NewFactory(rateLimit int) Factory {
	return Factory{limiter: sync.OnceValue(func() *rate.Limiter { return NewLimiter(rateLimit) })}
}

// Source возвращает правила источника для поддомена, записанного в scope после имени провайдера.
func (f Factory) Source(scope string) (ports.StatsSource, error) {
	host, found := strings.CutPrefix(scope, Name+":")
	if !found {
		return nil, errors.New("scope must be " + Name + ":<host>")
	}
	source, err := NewEndpoints(host)
	if err != nil {
		return nil, err
	}
	return source, nil
}

// SearchFrom захватывает игры, которые начались до периода, а завершились внутри него.
func (f Factory) SearchFrom(from time.Time, _ bool) time.Time {
	return from.Add(-calendar.SearchMargin)
}

// StatsProvider создаёт опрос соревнования. Номер соревнования и поддомен берутся из настроек турнира.
func (f Factory) StatsProvider(settings tournaments.TournamentProvider, options ports.PollOptions) (ports.StatsProvider, error) {
	if settings.ExternalId == nil {
		return nil, errors.New("external id must be set")
	}
	compId, err := strconv.Atoi(*settings.ExternalId)
	if err != nil {
		return nil, fmt.Errorf("atoi %v returned error: %w", *settings.ExternalId, err)
	}
	var params *struct {
		LeadHost string `json:"leadHost"`
	}
	if len(settings.Params) > 0 {
		if err = json.Unmarshal(settings.Params, &params); err != nil {
			return nil, fmt.Errorf("params: %w", err)
		}
	}
	if params == nil {
		return nil, errors.New("params must be set")
	}
	source, err := NewEndpoints(params.LeadHost)
	if err != nil {
		return nil, errors.New("leadHost must be set")
	}
	// Ограничитель создаём последним: при нулевом лимите его расчёт делит на ноль.
	client := NewInfobasketClient(source.leadHost, f.limiter())
	return NewAdapter(client, source, NewEntityTransformer(), compId, options), nil
}
