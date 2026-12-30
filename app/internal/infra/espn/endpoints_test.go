package espn

import (
	apphttp "IMP/app/pkg/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestEndpoints проверяет два адреса ESPN, экранирование даты и сохранность номеров.
func TestEndpoints(t *testing.T) {
	e := NewEndpoints()
	const site = "https://site.api.espn.com/apis/site/v2/sports/basketball/nba"
	require.Equal(t, apphttp.Endpoint{URL: site + "/scoreboard?dates=20261028%26other%3D1"}, e.Scoreboard("20261028&other=1"))
	game, ok := e.GameStatsEndpoint("00123")
	require.True(t, ok)
	require.Equal(t, apphttp.Endpoint{URL: site + "/summary?event=00123"}, game)
	athlete, ok := e.Athlete("00123")
	require.True(t, ok)
	require.Equal(t, apphttp.Endpoint{URL: "https://sports.core.api.espn.com/v2/sports/basketball/leagues/nba/athletes/00123"}, athlete)
	for _, id := range []string{"", "000", "1?key=test", "-1", "1/2"} {
		bad, valid := e.Athlete(id)
		require.False(t, valid)
		require.Empty(t, bad)
	}
}
