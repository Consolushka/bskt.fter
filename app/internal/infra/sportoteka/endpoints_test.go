package sportoteka

import (
	apphttp "IMP/app/pkg/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestEndpoints проверяет тег с особыми символами и календарные даты в исходном часовом поясе.
func TestEndpoints(t *testing.T) {
	e := NewEndpoints()
	from := time.Date(2026, 12, 31, 0, 30, 0, 0, time.FixedZone("MSK", 3*60*60))
	calendar := e.Calendar("A&B + C/1", 2026, from, from.AddDate(0, 0, 1))
	require.Equal(t, apphttp.Endpoint{URL: "https://basket.sportoteka.org/api/abc/comps/calendar?tag=A%26B+%2B+C%2F1&season=2026&maxResultCount=1000&from=2026-12-31&to=2027-01-01"}, calendar)
	game, ok := e.GameStatsEndpoint("123")
	require.True(t, ok)
	require.Equal(t, apphttp.Endpoint{URL: "https://basket.sportoteka.org/api/abc/games/game?id=123&lang=en"}, game)
}
