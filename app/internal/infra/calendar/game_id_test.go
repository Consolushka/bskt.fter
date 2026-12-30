package calendar

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestCalendarFields проверяет очистку значений при повторном разборе и сохранность номеров в кеше.
func TestCalendarFields(t *testing.T) {
	for _, raw := range []string{"null", "0", "-1", "1.5", "9223372036854775808", `"123"`, `""`, `{}`} {
		id := GameID(42)
		require.NoError(t, json.Unmarshal([]byte(raw), &id))
		require.Zero(t, id)
	}
	for _, raw := range []string{"null", "0", "123", `"000"`, `"x"`, `"-1"`} {
		id := EventID("42")
		require.NoError(t, json.Unmarshal([]byte(raw), &id))
		require.Empty(t, id)
	}
	type record struct {
		Game  GameID
		Event EventID
	}
	original := record{Game: 42, Event: "00123"}
	data, err := json.Marshal(original)
	require.NoError(t, err)
	var parsed record
	require.NoError(t, json.Unmarshal(data, &parsed))
	require.Equal(t, original, parsed)
	var start GameTime
	require.NoError(t, json.Unmarshal([]byte(`"2026-01-01T10:00:00+03:00"`), &start))
	require.Equal(t, 7, time.Time(start).UTC().Hour())
	for _, raw := range []string{"null", `"bad date"`, `""`, "1"} {
		start = GameTime(time.Now())
		require.NoError(t, json.Unmarshal([]byte(raw), &start))
		require.Zero(t, start)
	}
}
