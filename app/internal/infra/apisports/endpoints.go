// Package apisports собирает запросы, общие для API NBA и API Basketball.
package apisports

import (
	"IMP/app/pkg/http"
	"net/url"
	"strconv"
)

// Games описывает запрос календаря с необязательными фильтрами.
func Games(baseURL, keyHeader string, id int, date, leagueID, season, teamID, timezone string) http.Endpoint {
	return Endpoint(baseURL+"/games", keyHeader, map[string]int{"id": id}, map[string]string{
		"date": date, "league": leagueID, "season": season, "team": teamID, "timezone": timezone,
	})
}

// Endpoint добавляет только заданные фильтры. Нули и пустые строки означают отсутствие фильтра.
func Endpoint(address, keyHeader string, numbers map[string]int, text map[string]string) http.Endpoint {
	params := url.Values{}
	for name, n := range numbers {
		if n != 0 {
			params.Set(name, strconv.Itoa(n))
		}
	}
	for name, value := range text {
		if value != "" {
			params.Set(name, value)
		}
	}
	if len(params) > 0 {
		address += "?" + params.Encode()
	}
	return http.Endpoint{URL: address, APIKeyHeader: keyHeader}
}
