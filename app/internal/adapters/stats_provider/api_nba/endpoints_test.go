package api_nba

import (
	apphttp "IMP/app/pkg/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestEndpoints проверяет все запросы API NBA без сети, включая пропуск нулевых фильтров.
func TestEndpoints(t *testing.T) {
	e := NewEndpoints()
	for _, tc := range []struct {
		got  apphttp.Endpoint
		path string
	}{
		{e.Games(0, "", "", "", "", ""), "/games"},
		{e.Games(7, "2026-10-28", "1", "2026/27", "0", "Etc/GMT+3"), "/games?date=2026-10-28&id=7&league=1&season=2026%2F27&team=0&timezone=Etc%2FGMT%2B3"},
		{e.PlayersStatistics(0, 0, 0, ""), "/players/statistics"},
		{e.PlayersStatistics(7, 8, 9, "2026/27"), "/players/statistics?game=8&id=7&season=2026%2F27&team=9"},
		{e.PlayerInfo(0, "", 0, 0, "", ""), "/players"},
		{e.PlayerInfo(4, "A & B", 9, 2026, "U S", "A+B?"), "/players?country=U+S&id=4&name=A+%26+B&search=A%2BB%3F&season=2026&team=9"},
	} {
		require.Equal(t, apphttp.Endpoint{URL: BaseURL + tc.path, APIKeyHeader: "x-rapidapi-key"}, tc.got)
	}
	endpoint, ok := e.GameStatsEndpoint("8")
	require.True(t, ok)
	require.Equal(t, e.PlayersStatistics(0, 8, 0, ""), endpoint)
}
