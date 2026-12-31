package api_basketball

import (
	apphttp "IMP/app/pkg/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestEndpoints проверяет все запросы API Basketball с фильтрами и без них.
func TestEndpoints(t *testing.T) {
	e := NewEndpoints()
	for _, tc := range []struct {
		got  apphttp.Endpoint
		path string
	}{
		{e.Games(0, "", "", "", "", ""), "/games"},
		{e.Games(7, "2026-10-28", "A&B", "2026/27", "9", "US/Eastern"), "/games?date=2026-10-28&id=7&league=A%26B&season=2026%2F27&team=9&timezone=US%2FEastern"},
		{e.PlayersStatistics(0, 0, 0), "/games/statistics/players"},
		{e.PlayersStatistics(7, 8, 9), "/games/statistics/players?id=7&player=9&team=8"},
		{e.PlayerInfo(0), "/players"},
		{e.PlayerInfo(4), "/players?id=4"},
		{e.Leagues(0), "/leagues"},
		{e.Leagues(12), "/leagues?id=12"},
		{e.TeamStatistics(0, 0), "/games/statistics/teams"},
		{e.TeamStatistics(7, 8), "/games/statistics/teams?id=7&team=8"},
	} {
		require.Equal(t, apphttp.Endpoint{URL: BaseURL + tc.path, APIKeyHeader: "x-apisports-key"}, tc.got)
	}
	endpoint, ok := e.GameStatsEndpoint("7")
	require.True(t, ok)
	require.Equal(t, e.PlayersStatistics(7, 0, 0), endpoint)
}
