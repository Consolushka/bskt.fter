package espn

import (
	"IMP/app/internal/core/externalid"
	"IMP/app/internal/ports"
	"IMP/app/pkg/http"
	"fmt"
	"net/url"
)

// Endpoints хранит адреса ESPN без настроек доступа и сетевого клиента.
type Endpoints struct {
	siteBaseUrl string
	coreBaseUrl string
}

// NewEndpoints возвращает адреса публичного API ESPN.
func NewEndpoints() Endpoints {
	return Endpoints{siteBaseUrl: siteBaseUrl, coreBaseUrl: coreBaseUrl}
}

// Scoreboard описывает запрос календаря ESPN за день в формате YYYYMMDD.
func (e Endpoints) Scoreboard(date string) http.Endpoint {
	return http.Endpoint{URL: e.siteBaseUrl + "/scoreboard?dates=" + url.QueryEscape(date)}
}

// Athlete описывает запрос карточки игрока и сохраняет ведущие нули его номера.
func (e Endpoints) Athlete(id string) (http.Endpoint, bool) {
	if valid, _ := externalid.ESPN(id); !valid {
		return http.Endpoint{}, false
	}
	return http.Endpoint{URL: e.coreBaseUrl + "/athletes/" + id}, true
}

// GameStatsEndpoint описывает запрос протокола ESPN с исходным номером события.
func (e Endpoints) GameStatsEndpoint(externalID string) (http.Endpoint, bool) {
	if valid, _ := externalid.ESPN(externalID); !valid {
		return http.Endpoint{}, false
	}
	return http.Endpoint{URL: e.siteBaseUrl + "/summary?event=" + externalID}, true
}

// Scope возвращает имя базы номеров, общей для всех турниров ESPN.
func (e Endpoints) Scope() string { return Name }

// CheckID проверяет запись номера игры или игрока.
func (e Endpoints) CheckID(id string) (bool, error) {
	present, err := externalid.ESPN(id)
	if err != nil {
		return false, fmt.Errorf("%s: %w", Name, err)
	}
	return present, nil
}

var _ ports.StatsSource = Endpoints{}

const (
	siteBaseUrl = "https://site.api.espn.com/apis/site/v2/sports/basketball/nba"
	coreBaseUrl = "https://sports.core.api.espn.com/v2/sports/basketball/leagues/nba"
)
