package externalid

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestValidate_NumericProviders проверяет каноническую запись числовых ID.
func TestValidate_NumericProviders(t *testing.T) {
	maxInt := int(^uint(0) >> 1)
	for _, scope := range []string{"API_NBA", "API_BASKETBALL", "SPORTOTEKA", "INFOBASKET:reg"} {
		t.Run(scope, func(t *testing.T) {
			for _, id := range []string{"123", strconv.Itoa(maxInt)} {
				present, err := Validate(scope, id)
				require.NoError(t, err)
				assert.True(t, present, id)
			}
			for _, id := range []string{"", "0"} {
				present, err := Validate(scope, id)
				require.NoError(t, err)
				assert.False(t, present, id)
			}
			for _, id := range []string{"00", "00123", " 123", "123 ", "+123", "-123", "abc", "١٢٣", "1_23", "12.3", strconv.Itoa(maxInt) + "0"} {
				present, err := Validate(scope, id)
				require.Error(t, err, id)
				assert.False(t, present, id)
			}
		})
	}
}

// TestValidate_ESPN проверяет строковые ID с ведущими нулями и без ограничения диапазоном int.
func TestValidate_ESPN(t *testing.T) {
	for _, id := range []string{"123", "00123", "99999999999999999999999999999999"} {
		present, err := Validate("ESPN_NBA", id)
		require.NoError(t, err)
		assert.True(t, present, id)
	}
	for _, id := range []string{"", "0", "00"} {
		present, err := Validate("ESPN_NBA", id)
		require.NoError(t, err)
		assert.False(t, present, id)
	}
	for _, id := range []string{" 123", "123 ", "123\n", "+123", "-123", "abc", "１２３", "1_23", "12.3"} {
		present, err := Validate("ESPN_NBA", id)
		require.Error(t, err, id)
		assert.False(t, present, id)
	}
}

// TestValidate_UnknownScope проверяет отказ для неизвестного источника даже при отсутствии ID.
func TestValidate_UnknownScope(t *testing.T) {
	for _, scope := range []string{"", " ", "ESPN", "INFOBASKET", "INFOBASKET:", "INFOBASKET: \t", "INFOBASKET:reg.test"} {
		for _, id := range []string{"123", ""} {
			present, err := Validate(scope, id)
			require.Error(t, err, scope)
			assert.False(t, present, scope)
		}
	}
}

// TestCheckNumeric проверяет, что отсутствующий номер не считается ошибкой, а неверный считается.
func TestCheckNumeric(t *testing.T) {
	present, err := CheckNumeric("123")
	require.NoError(t, err)
	assert.True(t, present)
	for _, id := range []string{"", "0"} {
		present, err = CheckNumeric(id)
		require.NoError(t, err)
		assert.False(t, present, id)
	}
	for _, id := range []string{"00123", "-1", "abc"} {
		present, err = CheckNumeric(id)
		require.Error(t, err, id)
		assert.False(t, present, id)
	}
}
