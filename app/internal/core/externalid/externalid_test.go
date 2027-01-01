package externalid

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCheckNumeric проверяет, что отсутствующий номер не считается ошибкой, а неверная запись считается.
func TestCheckNumeric(t *testing.T) {
	maxInt := strconv.Itoa(int(^uint(0) >> 1))
	for _, id := range []string{"123", maxInt} {
		present, err := CheckNumeric(id)
		require.NoError(t, err, id)
		assert.True(t, present, id)
	}
	for _, id := range []string{"", "0"} {
		present, err := CheckNumeric(id)
		require.NoError(t, err, id)
		assert.False(t, present, id)
	}
	for _, id := range []string{"00", "00123", " 123", "123 ", "+123", "-123", "abc", "١٢٣", "1_23", "12.3", maxInt + "0"} {
		present, err := CheckNumeric(id)
		require.Error(t, err, id)
		assert.False(t, present, id)
	}
}
