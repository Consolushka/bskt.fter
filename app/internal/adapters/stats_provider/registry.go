package stats_provider

import (
	"IMP/app/internal/adapters/stats_provider/api_basketball"
	"IMP/app/internal/adapters/stats_provider/api_nba"
	"IMP/app/internal/adapters/stats_provider/espn"
	"IMP/app/internal/adapters/stats_provider/infobasket"
	"IMP/app/internal/adapters/stats_provider/sportoteka"
	"IMP/app/internal/infra/config"
	"IMP/app/internal/ports"
	"errors"
	"fmt"
	"strings"
)

// factory объединяет создание провайдера и правила источника. Наружу реестр отдаёт их порознь.
type factory interface {
	ports.StatsFactory
	Source(scope string) (ports.StatsSource, error)
}

// Registry хранит по одной фабрике на провайдера. Нужен один на процесс: вместе с фабриками живут клиенты и общий лимит запросов.
type Registry map[string]factory

// NewRegistry создаёт фабрики всех провайдеров. Настройки доступа понадобятся только при первом опросе.
func NewRegistry(cfg config.ProvidersConfig) Registry {
	return Registry{
		espn.Name:           espn.NewFactory(cfg.EspnRateLimit),
		api_nba.Name:        api_nba.NewFactory(cfg.ApiSportApiKey, cfg.ApiNbaRateLimit),
		api_basketball.Name: api_basketball.NewFactory(cfg.ApiSportApiKey, cfg.ApiBasketballRateLimit),
		infobasket.Name:     infobasket.NewFactory(cfg.InfobasketRateLimit),
		sportoteka.Name:     sportoteka.NewFactory(cfg.SportotekaRateLimit),
	}
}

// NewSources отдаёт только правила источников, поэтому настройки провайдеров не нужны.
func NewSources() ports.StatsSources { return NewRegistry(config.ProvidersConfig{}) }

// ByName находит фабрику по имени провайдера из настроек турнира.
func (r Registry) ByName(name string) (ports.StatsFactory, error) {
	found, ok := r[name]
	if !ok {
		return nil, errors.New("unknown provider: " + name)
	}
	return found, nil
}

// ByScope находит правила источника по сохранённому scope. Имя провайдера стоит в нём до первого двоеточия.
func (r Registry) ByScope(scope string) (ports.StatsSource, error) {
	name, _, _ := strings.Cut(scope, ":")
	found, ok := r[name]
	if !ok {
		return nil, errors.New("unknown game statistics source")
	}
	source, err := found.Source(scope)
	if err != nil {
		return nil, fmt.Errorf("game statistics source: %w", err)
	}
	return source, nil
}

var _ ports.StatsFactories = Registry(nil)
var _ ports.StatsSources = Registry(nil)
