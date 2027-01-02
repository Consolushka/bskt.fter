package players

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// TestCalendarDay проверяет перевод в полночь UTC с сохранением исходной даты.
func TestCalendarDay(t *testing.T) {
	local := time.Date(2026, time.March, 4, 0, 0, 0, 0, time.FixedZone("UTC+3", 3*60*60))
	expected := time.Date(2026, time.March, 4, 0, 0, 0, 0, time.UTC)

	assert.Equal(t, expected, CalendarDay(local))
}

// TestIsKnownBirthDate проверяет, что время суток не влияет на распознавание заглушки.
func TestIsKnownBirthDate(t *testing.T) {
	placeholder := time.Date(1, time.January, 1, 23, 30, 0, 0, time.FixedZone("UTC-3", -3*60*60))
	known := time.Date(1, time.January, 2, 0, 0, 0, 0, time.UTC)

	assert.False(t, IsKnownBirthDate(time.Time{}))
	assert.False(t, IsKnownBirthDate(placeholder))
	assert.True(t, IsKnownBirthDate(known))
}
