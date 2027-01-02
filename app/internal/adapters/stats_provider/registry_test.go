package stats_provider

import (
	"IMP/app/internal/core/players"
	"IMP/app/internal/core/tournaments"
	"IMP/app/internal/infra/config"
	"IMP/app/internal/ports"
	apphttp "IMP/app/pkg/http"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Лимиты у всех разные, чтобы тест заметил, если провайдер получит чужой.
var testLimits = config.ProvidersConfig{
	ApiSportApiKey:         "test-key",
	ApiNbaRateLimit:        10,
	ApiBasketballRateLimit: 12,
	InfobasketRateLimit:    20,
	SportotekaRateLimit:    30,
	EspnRateLimit:          60,
}

func settings(externalID, params string) tournaments.TournamentProvider {
	return tournaments.TournamentProvider{ExternalId: &externalID, Params: []byte(params)}
}

// TestRegistryRules проверяет правила номеров и то, что ссылка есть только у верного номера.
func TestRegistryRules(t *testing.T) {
	tooLong := strings.Repeat("9", 30)
	for _, scope := range []string{"ESPN_NBA", "API_NBA", "API_BASKETBALL", "INFOBASKET:reg", "SPORTOTEKA"} {
		t.Run(scope, func(t *testing.T) {
			valid := []string{"123"}
			missing := []string{"", "0"}
			invalid := []string{"abc", "-1", "+1", " 1", "1?key=test", "1&two"}
			if scope == "ESPN_NBA" {
				valid = append(valid, "00123", tooLong)
				missing = append(missing, "000")
			} else {
				invalid = append(invalid, "00", "00123", tooLong)
			}
			source, err := NewSources().ByScope(scope)
			require.NoError(t, err)
			assert.Equal(t, scope, source.Scope())

			for _, id := range valid {
				present, checkErr := source.CheckID(id)
				require.NoError(t, checkErr, id)
				assert.True(t, present, id)
				endpoint, ok := source.GameStatsEndpoint(id)
				assert.True(t, ok, id)
				assert.Regexp(t, "[/=]"+id+"([?&]|$)", endpoint.URL)
			}
			for _, id := range missing {
				present, checkErr := source.CheckID(id)
				require.NoError(t, checkErr, id)
				assert.False(t, present, id)
			}
			for _, id := range invalid {
				present, checkErr := source.CheckID(id)
				require.Error(t, checkErr, id)
				assert.False(t, present, id)
			}
			for _, id := range append(missing, invalid...) {
				endpoint, ok := source.GameStatsEndpoint(id)
				assert.False(t, ok, id)
				assert.Empty(t, endpoint, id)
			}
		})
	}
}

// TestRegistryScopes проверяет единую запись поддомена и отказ от неизвестных источников.
func TestRegistryScopes(t *testing.T) {
	for scope, want := range map[string]string{"INFOBASKET:reg": "INFOBASKET:reg", "INFOBASKET:ReG": "INFOBASKET:reg",
		"INFOBASKET:REG": "INFOBASKET:reg", "INFOBASKET:ReG-1": "INFOBASKET:reg-1"} {
		source, err := NewSources().ByScope(scope)
		require.NoError(t, err, scope)
		assert.Equal(t, want, source.Scope(), scope)
	}

	for _, scope := range []string{"", " ", "UNKNOWN", "ESPN", "espn_nba", "ESPN_NBA:reg", "API_NBA:", "INFOBASKET", "INFOBASKET:",
		"INFOBASKET: \t", "INFOBASKET:reg.test", "INFOBASKET:user@host", "INFOBASKET:\u212a",
		"INFOBASKET:a.b", "INFOBASKET:x/y", "INFOBASKET:-reg", "INFOBASKET:reg-", "INFOBASKET:" + strings.Repeat("x", 64)} {
		source, err := NewSources().ByScope(scope)
		require.ErrorContains(t, err, "game statistics source", scope)
		assert.Nil(t, source, scope)
	}

	found, err := NewRegistry(testLimits).ByName("UNKNOWN")
	require.EqualError(t, err, "unknown provider: UNKNOWN")
	assert.Nil(t, found)
}

// TestRegistryEndpoints проверяет адрес протокола и необходимость ключа у каждого источника.
func TestRegistryEndpoints(t *testing.T) {
	for _, tc := range []struct{ scope, id, url, keyHeader string }{
		{"ESPN_NBA", "00123", "https://site.api.espn.com/apis/site/v2/sports/basketball/nba/summary?event=00123", ""},
		{"API_NBA", "123", "https://v2.nba.api-sports.io/players/statistics?game=123", "x-rapidapi-key"},
		{"API_BASKETBALL", "123", "https://v1.basketball.api-sports.io/games/statistics/players?id=123", "x-apisports-key"},
		{"SPORTOTEKA", "123", "https://basket.sportoteka.org/api/abc/games/game?id=123&lang=en", ""},
		{"INFOBASKET:ReG", "123", "https://reg.infobasket.su/Widget/GetOnline/123?format=json&lang=ru", ""},
		{"INFOBASKET:org", "123", "https://org.infobasket.su/Widget/GetOnline/123?format=json&lang=ru", ""},
	} {
		t.Run(tc.scope, func(t *testing.T) {
			source, err := NewSources().ByScope(tc.scope)
			require.NoError(t, err)
			endpoint, ok := source.GameStatsEndpoint(tc.id)
			require.True(t, ok)
			assert.Equal(t, apphttp.Endpoint{URL: tc.url, APIKeyHeader: tc.keyHeader}, endpoint)
			assert.Equal(t, tc.keyHeader != "", endpoint.RequiresKey())
		})
	}
}

// TestRegistryProviders проверяет правила каждого провайдера после создания из настроек турнира.
func TestRegistryProviders(t *testing.T) {
	from := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	dayBefore := from.Add(-24 * time.Hour)
	birth := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	complete := players.PlayerModel{FullName: "Test Player", BirthDate: birth}
	nameless := players.PlayerModel{FullName: "  ", BirthDate: birth}
	dateless := players.PlayerModel{FullName: "Test Player"}

	for _, tc := range []struct {
		name, scope                string
		settings                   tournaments.TournamentProvider
		minutes                    int
		needsForName, needsForDate bool
		manualFrom                 time.Time
		reportsPeriod              bool
	}{
		{name: "ESPN_NBA", scope: "ESPN_NBA", minutes: 48, needsForName: true, needsForDate: true, manualFrom: dayBefore},
		{name: "API_NBA", scope: "API_NBA", minutes: 48, needsForName: true, needsForDate: true, manualFrom: dayBefore},
		{name: "API_BASKETBALL", scope: "API_BASKETBALL", settings: settings("12", ""), minutes: 40, needsForName: true, manualFrom: dayBefore, reportsPeriod: true},
		{name: "INFOBASKET", scope: "INFOBASKET:reg", settings: settings("12", `{"leadHost":"ReG"}`), minutes: 40, manualFrom: dayBefore},
		{name: "SPORTOTEKA", scope: "SPORTOTEKA", settings: settings("vbl", `{"year":2025}`), minutes: 40, manualFrom: from},
	} {
		t.Run(tc.name, func(t *testing.T) {
			found, err := NewRegistry(testLimits).ByName(tc.name)
			require.NoError(t, err)
			assert.Equal(t, tc.manualFrom, found.SearchFrom(from, true))
			assert.Equal(t, dayBefore, found.SearchFrom(from, false))

			provider, err := found.StatsProvider(tc.settings, ports.PollOptions{})
			require.NoError(t, err)
			assert.Equal(t, tc.scope, provider.Source().Scope())
			assert.Equal(t, tc.minutes, provider.RegulationMinutes())
			assert.False(t, provider.NeedsBio(complete))
			assert.Equal(t, tc.needsForName, provider.NeedsBio(nameless))
			assert.Equal(t, tc.needsForDate, provider.NeedsBio(dateless))
			_, reportsPeriod := provider.(ports.TournamentPeriodProvider)
			assert.Equal(t, tc.reportsPeriod, reportsPeriod)
		})
	}
}

// TestRegistrySettings проверяет отказ от неверных настроек. Лимиты нулевые, поэтому создание клиента до проверки вызвало бы panic.
func TestRegistrySettings(t *testing.T) {
	for _, tc := range []struct {
		name, provider string
		settings       tournaments.TournamentProvider
		want           string
	}{
		{"basketball without league", "API_BASKETBALL", tournaments.TournamentProvider{}, "external id (league id) must be set"},
		{"basketball league is not a number", "API_BASKETBALL", settings("abc", ""), "atoi abc returned error"},
		{"infobasket without competition", "INFOBASKET", tournaments.TournamentProvider{Params: []byte(`{"leadHost":"reg"}`)}, "external id must be set"},
		{"infobasket competition is not a number", "INFOBASKET", settings("abc", `{"leadHost":"reg"}`), "atoi abc returned error"},
		{"infobasket without params", "INFOBASKET", settings("12", ""), "params must be set"},
		{"infobasket null params", "INFOBASKET", settings("12", "null"), "params must be set"},
		{"infobasket without host", "INFOBASKET", settings("12", "{}"), "leadHost must be set"},
		{"infobasket numeric host", "INFOBASKET", settings("12", `{"leadHost":123}`), "params: json: cannot unmarshal number"},
		{"infobasket invalid host", "INFOBASKET", settings("12", `{"leadHost":"a.b"}`), "leadHost must be set"},
		{"sportoteka without tag", "SPORTOTEKA", tournaments.TournamentProvider{Params: []byte(`{"year":2025}`)}, "external id must be set"},
		{"sportoteka without params", "SPORTOTEKA", settings("vbl", ""), "params must be set"},
		{"sportoteka null params", "SPORTOTEKA", settings("vbl", "null"), "params must be set"},
		{"sportoteka without year", "SPORTOTEKA", settings("vbl", "{}"), "year must be set"},
		{"sportoteka year as string", "SPORTOTEKA", settings("vbl", `{"year":"2025"}`), "params: json: cannot unmarshal string"},
		{"sportoteka fractional year", "SPORTOTEKA", settings("vbl", `{"year":2025.5}`), "params: json: cannot unmarshal number"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			found, err := NewRegistry(config.ProvidersConfig{}).ByName(tc.provider)
			require.NoError(t, err)
			provider, err := found.StatsProvider(tc.settings, ports.PollOptions{})
			require.ErrorContains(t, err, tc.want)
			assert.Nil(t, provider)
		})
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// TestSharedRateLimit опрашивает два турнира одновременно, каждый дважды. Проверяет, что лимит запросов у них общий,
// а фабрика передала клиенту верные адрес, ключ и настройки турнира.
func TestSharedRateLimit(t *testing.T) {
	from := time.Date(1999, 6, 1, 12, 0, 0, 0, time.UTC)
	to := time.Date(1999, 6, 3, 12, 0, 0, 0, time.UTC)
	const apiSports = `{"errors":[],"results":0,"response":[]}`
	for _, tc := range []struct {
		name           string
		first, second  tournaments.TournamentProvider
		response       string
		interval       time.Duration
		keyHeader, key string
		requests       map[string]int
	}{
		{name: "ESPN_NBA", response: `{"events":[]}`, interval: time.Second, requests: map[string]int{
			"https://site.api.espn.com/apis/site/v2/sports/basketball/nba/scoreboard?dates=19990601": 4,
			"https://site.api.espn.com/apis/site/v2/sports/basketball/nba/scoreboard?dates=19990602": 4,
			"https://site.api.espn.com/apis/site/v2/sports/basketball/nba/scoreboard?dates=19990603": 4,
		}},
		{name: "API_NBA", response: apiSports, interval: 6 * time.Second, keyHeader: "x-rapidapi-key", key: "test-key", requests: map[string]int{
			"https://v2.nba.api-sports.io/games?date=1999-06-01": 4,
			"https://v2.nba.api-sports.io/games?date=1999-06-02": 4,
			"https://v2.nba.api-sports.io/games?date=1999-06-03": 4,
		}},
		{"API_BASKETBALL", settings("1", ""), settings("2", ""), apiSports, 5 * time.Second, "x-apisports-key", "test-key", map[string]int{
			"https://v1.basketball.api-sports.io/games?date=1999-06-01": 4,
			"https://v1.basketball.api-sports.io/games?date=1999-06-02": 4,
			"https://v1.basketball.api-sports.io/games?date=1999-06-03": 4,
			"https://v1.basketball.api-sports.io/leagues?id=1":          1,
			"https://v1.basketball.api-sports.io/leagues?id=2":          1,
		}},
		{"INFOBASKET", settings("1", `{"leadHost":"a"}`), settings("2", `{"leadHost":"B"}`), `[]`, 3 * time.Second, "", "", map[string]int{
			"https://a.infobasket.su/Comp/GetCalendar/?comps=1&format=json": 2,
			"https://b.infobasket.su/Comp/GetCalendar/?comps=2&format=json": 2,
		}},
		{"SPORTOTEKA", settings("a", `{"year":1999}`), settings("b", `{"year":2000}`), `{"status":"Ok","totalCount":0,"items":[]}`, 2 * time.Second, "", "", map[string]int{
			"https://basket.sportoteka.org/api/abc/comps/calendar?tag=a&season=1999&maxResultCount=1000&from=1999-06-01&to=1999-06-03": 2,
			"https://basket.sportoteka.org/api/abc/comps/calendar?tag=b&season=2000&maxResultCount=1000&from=1999-06-01&to=1999-06-03": 2,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var sent []time.Time
			requests := map[string]int{}
			original := http.DefaultTransport
			t.Cleanup(func() { http.DefaultTransport = original })
			http.DefaultTransport = transportFunc(func(r *http.Request) (*http.Response, error) {
				mu.Lock()
				defer mu.Unlock()
				sent = append(sent, time.Now())
				requests[r.URL.String()]++
				assert.Equal(t, tc.key, r.Header.Get(tc.keyHeader))
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.response)), Request: r}, nil
			})

			synctest.Test(t, func(t *testing.T) {
				found, err := NewRegistry(testLimits).ByName(tc.name)
				require.NoError(t, err)
				var polls sync.WaitGroup
				errs := make(chan error, 4)
				for _, tournament := range []tournaments.TournamentProvider{tc.first, tc.second} {
					provider, createErr := found.StatsProvider(tournament, ports.PollOptions{Manual: true})
					require.NoError(t, createErr)
					polls.Go(func() {
						for range 2 {
							_, pollErr := provider.GetGamesStatsByPeriod(from, to)
							errs <- pollErr
						}
						// Номер лиги API Basketball есть только в этом запросе. Ответ пустой, поэтому ошибка ожидаема.
						if seasons, ok := provider.(ports.TournamentPeriodProvider); ok {
							_, _, _ = seasons.GetTournamentPeriod("1999")
						}
					})
				}
				polls.Wait()
				close(errs)
				for pollErr := range errs {
					require.NoError(t, pollErr)
				}
			})

			assert.Equal(t, tc.requests, requests)
			for i := 1; i < len(sent); i++ {
				// Ограничитель считает в числах с плавающей точкой, поэтому допускаем погрешность в миллисекунду.
				assert.WithinDuration(t, sent[i-1].Add(tc.interval), sent[i], time.Millisecond)
			}
		})
	}
}
