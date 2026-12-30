package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestParseOvertimeDuration проверяет минуты и явный выбор игры без таймера.
func TestParseOvertimeDuration(t *testing.T) {
	minutes, err := parseOvertimeDuration("3")
	require.NoError(t, err)
	require.Equal(t, 3, *minutes)
	minutes, err = parseOvertimeDuration("untimed")
	require.NoError(t, err)
	require.Nil(t, minutes)
	for _, invalid := range []string{"", "0", "-1", "3.5", "2147483648"} {
		_, err = parseOvertimeDuration(invalid)
		require.Error(t, err, invalid)
	}
}
