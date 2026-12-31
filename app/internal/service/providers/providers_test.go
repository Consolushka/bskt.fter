package providers

import (
	"IMP/app/internal/adapters/stats_provider/api_basketball"
	"IMP/app/internal/adapters/stats_provider/api_nba"
	"IMP/app/internal/adapters/stats_provider/espn"
	"IMP/app/internal/adapters/stats_provider/infobasket"
	"IMP/app/internal/adapters/stats_provider/sportoteka"
	"IMP/app/pkg/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestGameStatsSource сверяет описание запроса у клиента и у источника для отчёта.
func TestGameStatsSource(t *testing.T) {
	for _, tc := range []struct {
		scope, id, url, keyHeader string
		client                    GameStatsSource
	}{
		{EspnNba, "00123", "https://site.api.espn.com/apis/site/v2/sports/basketball/nba/summary?event=00123", "", espn.NewClient(60)},
		{ApiNba, "123", "https://v2.nba.api-sports.io/players/statistics?game=123", "x-rapidapi-key", api_nba.NewClient(api_nba.BaseURL, "test-secret", 60)},
		{ApiBasketball, "123", "https://v1.basketball.api-sports.io/games/statistics/players?id=123", "x-apisports-key", api_basketball.NewClient(api_basketball.BaseURL, "test-secret", 60)},
		{Sportoteka, "123", "https://basket.sportoteka.org/api/abc/games/game?id=123&lang=en", "", sportoteka.NewClient(60)},
		{"INFOBASKET:ReG", "123", "https://reg.infobasket.su/Widget/GetOnline/123?format=json&lang=ru", "", infobasket.NewInfobasketClient("reg", infobasket.NewLimiter(60))},
		{"INFOBASKET:org", "123", "https://org.infobasket.su/Widget/GetOnline/123?format=json&lang=ru", "", infobasket.NewInfobasketClient("org", infobasket.NewLimiter(60))},
	} {
		t.Run(tc.scope, func(t *testing.T) {
			source, err := NewGameStatsSource(tc.scope)
			require.NoError(t, err)
			invalidIDs := []string{"", "0", "00", "-1", "+1", " 1", "1?key=test", "1&two"}
			if tc.scope != EspnNba {
				invalidIDs = append(invalidIDs, "00123", strings.Repeat("9", 3500))
			}
			for _, target := range []GameStatsSource{source, tc.client} {
				endpoint, valid := target.GameStatsEndpoint(tc.id)
				require.True(t, valid)
				require.Equal(t, http.Endpoint{URL: tc.url, APIKeyHeader: tc.keyHeader}, endpoint)
				require.Equal(t, tc.keyHeader != "", endpoint.RequiresKey())
				for _, invalid := range invalidIDs {
					bad, accepted := target.GameStatsEndpoint(invalid)
					require.False(t, accepted)
					require.Empty(t, bad)
				}
			}
		})
	}
	for _, scope := range []string{"UNKNOWN", "INFOBASKET", "INFOBASKET:", "INFOBASKET:a.b", "INFOBASKET:x/y", "INFOBASKET:a@host"} {
		source, err := NewGameStatsSource(scope)
		require.Error(t, err)
		require.Nil(t, source)
	}
}
