package providers

import (
	"IMP/app/internal/adapters/stats_provider/api_basketball"
	"IMP/app/internal/adapters/stats_provider/api_nba"
	"IMP/app/internal/adapters/stats_provider/espn"
	"IMP/app/internal/adapters/stats_provider/infobasket"
	"IMP/app/internal/adapters/stats_provider/sportoteka"
	"IMP/app/pkg/http"
	"errors"
	"fmt"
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
