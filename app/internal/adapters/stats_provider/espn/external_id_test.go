package espn

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCheckID проверяет строковые номера с ведущими нулями и без ограничения диапазоном int.
func TestCheckID(t *testing.T) {
	for _, id := range []string{"123", "00123", "99999999999999999999999999999999"} {
		present, err := checkID(id)
		require.NoError(t, err, id)
		assert.True(t, present, id)
	}
	for _, id := range []string{"", "0", "00"} {
		present, err := checkID(id)
		require.NoError(t, err, id)
		assert.False(t, present, id)
	}
	for _, id := range []string{" 123", "123 ", "123\n", "+123", "-123", "abc", "１２３", "1_23", "12.3"} {
		present, err := checkID(id)
		require.Error(t, err, id)
		assert.False(t, present, id)
	}
}

// TestEventID проверяет очистку номера при повторном разборе и сохранность ведущих нулей.
func TestEventID(t *testing.T) {
	for _, raw := range []string{"null", "0", "123", `"000"`, `"x"`, `"-1"`} {
		id := EventID("42")
		require.NoError(t, json.Unmarshal([]byte(raw), &id), raw)
		assert.Empty(t, id, raw)
	}
	data, err := json.Marshal(EventID("00123"))
	require.NoError(t, err)
	var parsed EventID
	require.NoError(t, json.Unmarshal(data, &parsed))
	assert.Equal(t, EventID("00123"), parsed)
}
