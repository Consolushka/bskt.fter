package service

import (
	"IMP/app/internal/adapters/stats_provider"
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/tournaments"
	"IMP/app/internal/infra/config"
	"IMP/app/internal/ports"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPollSettings проверяет начало поиска и интервал в предупреждении о пропущенной игре без даты.
func TestPollSettings(t *testing.T) {
	from := time.Date(2026, 6, 4, 15, 30, 0, 0, time.UTC)
	to := from.Add(48 * time.Hour)
	dayBefore := from.Add(-24 * time.Hour)
	for _, tc := range []struct {
		provider, scope string
		manualFrom      time.Time
	}{
		{"ESPN_NBA", "ESPN_NBA", dayBefore},
		{"API_NBA", "API_NBA", dayBefore},
		{"API_BASKETBALL", "API_BASKETBALL", dayBefore},
		{"INFOBASKET", "INFOBASKET:reg", dayBefore},
		{"SPORTOTEKA", "SPORTOTEKA", from},
	} {
		for _, manual := range []bool{true, false} {
			name, want := tc.provider+" planned", dayBefore
			if manual {
				name, want = tc.provider+" manual", tc.manualFrom
			}
			t.Run(name, func(t *testing.T) {
				searchFrom, options := pollSettings(testFactory(t, tc.provider), tournaments.TournamentModel{}, from, to, manual)
				assert.Equal(t, want, searchFrom)
				assert.Equal(t, manual, options.Manual)
				assert.Equal(t, manual, options.OnSkippedDate != nil)

				rec := recordWarnings(t)
				options.OnSkippedGame(testSource(t, tc.scope), games.GameStatEntity{ExternalGameId: "5"}, "invalid game time")
				warnings := rec.entries("Game skipped")
				require.Len(t, warnings, 1)
				assert.Equal(t, tc.scope, warnings[0]["scope"])
				assert.Equal(t, "invalid game time", warnings[0]["reason"])
				assert.Equal(t, want, warnings[0]["fromUTC"])
				assert.Equal(t, to, warnings[0]["toUTC"])
			})
		}
	}
}

// TestPollSettingsSkippedDate проверяет, что предупреждение получают только запрошенные оператором дни по UTC.
func TestPollSettingsSkippedDate(t *testing.T) {
	day := func(n int) time.Time { return time.Date(2026, 6, n, 0, 0, 0, 0, time.UTC) }
	afternoon := time.Date(2026, 6, 4, 15, 30, 0, 0, time.UTC)
	// В UTC это ещё 3 июня, 22:30.
	moscowNight := time.Date(2026, 6, 4, 1, 30, 0, 0, time.FixedZone("UTC+3", 3*60*60))
	to := time.Date(2026, 6, 6, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		from time.Time
		day  time.Time
		want string
	}{
		{"day of from", afternoon, day(4), "2026-06-04"},
		{"day of to", afternoon, day(6), "2026-06-06"},
		{"day before from", afternoon, day(3), ""},
		{"day after to", afternoon, day(7), ""},
		{"UTC day of from in another zone", moscowNight, day(3), "2026-06-03"},
		{"day before from in another zone", moscowNight, day(2), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tournament := tournaments.TournamentModel{Id: 7, Name: "NBA"}
			_, options := pollSettings(testFactory(t, "API_NBA"), tournament, tc.from, to, true)
			rec := recordWarnings(t)
			options.OnSkippedDate(testSource(t, "API_NBA"), tc.day, "48-hour limit")
			warnings := rec.entries("Calendar date skipped")
			if tc.want == "" {
				assert.Empty(t, warnings)
				return
			}
			assert.Equal(t, []map[string]any{{
				"scope": "API_NBA", "tournamentId": uint(7), "tournamentName": "NBA", "dateUTC": tc.want, "reason": "48-hour limit",
			}}, warnings)
		})
	}
}

func testFactory(t *testing.T, provider string) ports.StatsFactory {
	t.Helper()
	factory, err := stats_provider.NewRegistry(config.ProvidersConfig{}).ByName(provider)
	require.NoError(t, err)
	return factory
}
