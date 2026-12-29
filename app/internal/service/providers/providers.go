package providers

import (
	"IMP/app/internal/adapters/stats_provider"
	"IMP/app/internal/core/externalid"
	"IMP/app/internal/core/players"
	"IMP/app/internal/infra/api_basketball"
	"IMP/app/internal/infra/api_nba"
	"IMP/app/internal/infra/config"
	"IMP/app/internal/infra/espn"
	"IMP/app/internal/infra/infobasket"
	"IMP/app/internal/infra/sportoteka"
	"IMP/app/internal/ports"
	"IMP/app/pkg/http"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

type Provider string

const (
	EspnNba       = "ESPN_NBA"
	ApiNba        = "API_NBA"
	ApiBasketball = "API_BASKETBALL"
	Infobasket    = "INFOBASKET"
	Sportoteka    = "SPORTOTEKA"
)

// GameStatsSource описывает запрос статистики матча без обращения к провайдеру.
type GameStatsSource interface {
	// GameStatsEndpoint возвращает адрес и имя заголовка для ключа. Неверный номер даёт false.
	GameStatsEndpoint(externalID string) (http.Endpoint, bool)
}

// NeedsBio сообщает, может ли карточка дополнить данные протокола.
func NeedsBio(name string, player players.PlayerModel) bool {
	switch name {
	case EspnNba, ApiNba:
		return strings.TrimSpace(player.FullName) == "" || !players.IsKnownBirthDate(player.BirthDate)
	case ApiBasketball:
		return strings.TrimSpace(player.FullName) == ""
	}
	return false
}

// NewProvider создаёт клиента и адаптер для одного турнира.
func NewProvider(providerName string, externalId *string, params *map[string]interface{}, cfg config.ProvidersConfig, options ports.PollOptions) (ports.StatsProvider, error) {
	switch providerName {
	case ApiBasketball:
		if externalId == nil {
			return nil, errors.New("external id (league id) must be set")
		}

		leagueId, err := strconv.Atoi(*externalId)
		if err != nil {
			return nil, fmt.Errorf("atoi %v returned error: %w", *externalId, err)
		}

		return stats_provider.NewApiBasketballStatsProviderAdapter(
			api_basketball.NewClient(api_basketball.BaseURL, cfg.ApiSportApiKey, cfg.ApiBasketballRateLimit),
			leagueId, options,
		), nil
	case ApiNba:
		return stats_provider.NewApiNbaStatsProviderAdapter(
			api_nba.NewClient(api_nba.BaseURL, cfg.ApiSportApiKey, cfg.ApiNbaRateLimit), options,
		), nil
	case EspnNba:
		adapter, err := stats_provider.NewEspnNbaStatsProviderAdapter(espn.NewClient(cfg.EspnRateLimit), options)
		if err != nil {
			return nil, fmt.Errorf("espn adapter: %w", err)
		}
		return adapter, nil
	case Infobasket:
		if externalId == nil {
			return nil, errors.New("external id must be set")
		}

		intExternalId, err := strconv.Atoi(*externalId)
		if err != nil {
			return nil, fmt.Errorf("atoi %v returned error: %w", *externalId, err)
		}

		if params == nil {
			return nil, errors.New("params must be set")
		}
		host, _ := (*params)["leadHost"].(string)
		leadHost, ok := externalid.InfobasketHost(host)
		if !ok {
			return nil, errors.New("leadHost must be set")
		}

		return stats_provider.NewInfobasketStatsProviderAdapter(
			infobasket.NewInfobasketClient(leadHost, cfg.InfobasketRateLimit),
			intExternalId,
			leadHost, options,
		), nil
	case Sportoteka:
		if externalId == nil {
			return nil, errors.New("external id must be set")
		}

		if params == nil {
			return nil, errors.New("params must be set")
		}
		year := (*params)["year"]
		if year == nil {
			return nil, errors.New("year must be set")
		}

		return stats_provider.NewSportotekaStatsProvider(
			sportoteka.NewClient(cfg.SportotekaRateLimit),
			*externalId,
			int(year.(float64)), options,
		), nil
	}

	return nil, errors.New("unknown provider: " + providerName)
}

// NewGameStatsSource выбирает адреса источника без создания клиента и чтения ключей.
func NewGameStatsSource(scope string) (GameStatsSource, error) {
	switch scope {
	case EspnNba:
		return espn.NewEndpoints(), nil
	case ApiNba:
		return api_nba.NewEndpoints(), nil
	case ApiBasketball:
		return api_basketball.NewEndpoints(), nil
	case Sportoteka:
		return sportoteka.NewEndpoints(), nil
	}
	if host, found := strings.CutPrefix(scope, Infobasket+":"); found {
		source, err := infobasket.NewEndpoints(host)
		if err != nil {
			return nil, fmt.Errorf("game statistics source: %w", err)
		}
		return source, nil
	}
	return nil, errors.New("unknown game statistics source")
}
