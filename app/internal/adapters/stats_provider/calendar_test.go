package stats_provider

import (
	"IMP/app/internal/core/games"
	"IMP/app/internal/ports"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// TestUniqueGames проверяет порядок игр и одно предупреждение на конфликтующий номер.
func TestUniqueGames(t *testing.T) {
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	entry := calendarEntry{game: games.GameStatEntity{
		ExternalGameId: "20", HomeTeamExternalId: 1, AwayTeamExternalId: 2,
		GameModel: games.GameModel{ScheduledAt: day},
		Periods:   4,
	}}
	second, third := entry, entry
	second.game.ExternalGameId, third.game.ExternalGameId = "30", "10"
	for _, tc := range []struct {
		name         string
		firstPeriods int
		otherPeriods int
		reason       string
		conflict     bool
	}{
		{"same instant in another zone", 4, 4, "", false},
		{"regulation then overtime", 4, 5, "", true},
		{"overtime then regulation", 5, 4, "", true},
		{"invalid middle copy", 4, 4, "invalid event", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := entry
			first.game.Periods = tc.firstPeriods
			other := first
			other.game.GameModel.ScheduledAt = day.In(time.FixedZone("NY", -5*60*60))
			other.game.Periods, other.reason = tc.otherPeriods, tc.reason
			var warnings []string
			options := ports.PollOptions{OnSkippedGame: func(scope string, game games.GameStatEntity, reason string) {
				warnings = append(warnings, scope+" "+game.ExternalGameId+" "+reason)
			}}
			got := uniqueGames([]calendarEntry{first, second, other, third, first}, "API_NBA", options)
			if tc.conflict {
				assert.Equal(t, []games.GameStatEntity{second.game, third.game}, got)
				assert.Equal(t, []string{"API_NBA 20 conflicting calendar entries"}, warnings)
				return
			}
			assert.Equal(t, []games.GameStatEntity{first.game, second.game, third.game}, got)
			assert.Empty(t, warnings)
		})
	}
}

// TestCalendarEntrySkipReason проверяет приоритет причины пропуска игры.
func TestCalendarEntrySkipReason(t *testing.T) {
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, reason, want string
		start              time.Time
		home               int
	}{
		{name: "stored reason", reason: "invalid event", want: "invalid event"},
		{name: "missing time", want: "invalid game start time"},
		{name: "invalid team", start: day, want: "invalid team IDs"},
		{name: "valid", start: day, home: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := calendarEntry{reason: tc.reason, game: games.GameStatEntity{
				GameModel: games.GameModel{ScheduledAt: tc.start}, HomeTeamExternalId: tc.home, AwayTeamExternalId: 2,
			}}
			assert.Equal(t, tc.want, entry.skipReason())
		})
	}
}
