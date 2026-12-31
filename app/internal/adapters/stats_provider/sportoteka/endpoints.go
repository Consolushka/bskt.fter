package sportoteka

import (
	"IMP/app/internal/core/externalid"
	"IMP/app/internal/ports"
	"IMP/app/pkg/http"
	"fmt"
	"net/url"
	"time"
)

// Endpoints хранит адреса Sportoteka без настроек доступа и сетевого клиента.
type Endpoints struct {
	baseUrl string
}

// NewEndpoints возвращает адреса Sportoteka.
func NewEndpoints() Endpoints {
	return Endpoints{baseUrl: "https://basket.sportoteka.org"}
}

// Calendar описывает запрос календаря без изменения границ периода.
func (e Endpoints) Calendar(tag string, year int, from, to time.Time) http.Endpoint {
	return http.Endpoint{URL: e.baseUrl + fmt.Sprintf("/api/abc/comps/calendar?tag=%s&season=%d&maxResultCount=1000&from=%s&to=%s",
		url.QueryEscape(tag), year, from.Format(time.DateOnly), to.Format(time.DateOnly))}
}

// GameStatsEndpoint описывает запрос протокола матча Sportoteka.
func (e Endpoints) GameStatsEndpoint(externalID string) (http.Endpoint, bool) {
	if _, err := externalid.Numeric(externalID); err != nil {
		return http.Endpoint{}, false
	}
	return http.Endpoint{URL: e.baseUrl + "/api/abc/games/game?id=" + externalID + "&lang=en"}, true
}

// Scope возвращает имя базы номеров, общей для всех турниров Sportoteka.
func (e Endpoints) Scope() string { return Name }

// CheckID проверяет запись номера игры или игрока.
func (e Endpoints) CheckID(id string) (bool, error) {
	present, err := externalid.CheckNumeric(id)
	if err != nil {
		return false, fmt.Errorf("%s: %w", Name, err)
	}
	return present, nil
}

var _ ports.StatsSource = Endpoints{}
