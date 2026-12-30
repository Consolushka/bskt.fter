package infobasket

import (
	"IMP/app/internal/core/externalid"
	"IMP/app/pkg/http"
	"errors"
	"fmt"
)

// Endpoints хранит адреса Infobasket без настроек доступа и сетевого клиента.
type Endpoints struct {
	baseUrl string
}

// NewEndpoints проверяет поддомен Infobasket и приводит его к нижнему регистру.
func NewEndpoints(leadHost string) (Endpoints, error) {
	host, ok := externalid.InfobasketHost(leadHost)
	if !ok {
		return Endpoints{}, errors.New("invalid Infobasket host")
	}
	return endpoints(host), nil
}

// ScheduledGames описывает запрос календаря по номеру соревнования.
func (e Endpoints) ScheduledGames(compId int) http.Endpoint {
	return http.Endpoint{URL: e.baseUrl + fmt.Sprintf(scheduleEndpointPattern, compId)}
}

// GameStatsEndpoint описывает запрос протокола матча Infobasket.
func (e Endpoints) GameStatsEndpoint(externalID string) (http.Endpoint, bool) {
	if _, err := externalid.Numeric(externalID); err != nil {
		return http.Endpoint{}, false
	}
	return http.Endpoint{URL: e.baseUrl + fmt.Sprintf(boxScoreEndpointPattern, externalID)}, true
}

const (
	boxScoreEndpointPattern = "/Widget/GetOnline/%v?format=json&lang=ru"
	scheduleEndpointPattern = "/Comp/GetCalendar/?comps=%v&format=json"
)

func endpoints(leadHost string) Endpoints {
	return Endpoints{baseUrl: "https://" + leadHost + ".infobasket.su"}
}
