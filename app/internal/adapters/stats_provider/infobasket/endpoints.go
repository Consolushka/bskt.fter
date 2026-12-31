package infobasket

import (
	"IMP/app/internal/core/externalid"
	"IMP/app/internal/ports"
	"IMP/app/pkg/http"
	"errors"
	"fmt"
)

// Endpoints хранит адреса Infobasket без настроек доступа и сетевого клиента.
type Endpoints struct {
	baseUrl  string
	leadHost string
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

// Scope разделяет базы номеров у разных поддоменов.
func (e Endpoints) Scope() string { return Name + ":" + e.leadHost }

// CheckID проверяет запись номера игры или игрока.
func (e Endpoints) CheckID(id string) (bool, error) {
	present, err := externalid.CheckNumeric(id)
	if err != nil {
		return false, fmt.Errorf("%s: %w", Name, err)
	}
	return present, nil
}

var _ ports.StatsSource = Endpoints{}

const (
	boxScoreEndpointPattern = "/Widget/GetOnline/%v?format=json&lang=ru"
	scheduleEndpointPattern = "/Comp/GetCalendar/?comps=%v&format=json"
)

func endpoints(leadHost string) Endpoints {
	return Endpoints{baseUrl: "https://" + leadHost + ".infobasket.su", leadHost: leadHost}
}
