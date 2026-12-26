package players

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

// TestValidateExternalID_NumericProviders проверяет каноническую запись числовых ID.
func TestValidateExternalID_NumericProviders(t *testing.T) {
	maxInt := int(^uint(0) >> 1)
	for _, scope := range []string{"API_NBA", "API_BASKETBALL", "SPORTOTEKA", "INFOBASKET:reg"} {
		t.Run(scope, func(t *testing.T) {
			for _, id := range []string{"123", strconv.Itoa(maxInt)} {
				present, err := ValidateExternalID(scope, id)
				require.NoError(t, err)
				assert.True(t, present, id)
			}
			for _, id := range []string{"", "0"} {
				present, err := ValidateExternalID(scope, id)
				require.NoError(t, err)
				assert.False(t, present, id)
			}
			for _, id := range []string{"00", "00123", " 123", "123 ", "+123", "-123", "abc", "١٢٣", "1_23", "12.3", strconv.Itoa(maxInt) + "0"} {
				present, err := ValidateExternalID(scope, id)
				require.Error(t, err, id)
				assert.False(t, present, id)
			}
		})
	}
}

// TestValidateExternalID_ESPN проверяет строковые ID с ведущими нулями и без ограничения диапазоном int.
func TestValidateExternalID_ESPN(t *testing.T) {
	for _, id := range []string{"123", "00123", "99999999999999999999999999999999"} {
		present, err := ValidateExternalID("ESPN_NBA", id)
		require.NoError(t, err)
		assert.True(t, present, id)
	}
	for _, id := range []string{"", "0", "00"} {
		present, err := ValidateExternalID("ESPN_NBA", id)
		require.NoError(t, err)
		assert.False(t, present, id)
	}
	for _, id := range []string{" 123", "123 ", "123\n", "+123", "-123", "abc", "１２３", "1_23", "12.3"} {
		present, err := ValidateExternalID("ESPN_NBA", id)
		require.Error(t, err, id)
		assert.False(t, present, id)
	}
}

// TestValidateExternalID_UnknownScope проверяет отказ для неизвестного источника даже при отсутствии ID.
func TestValidateExternalID_UnknownScope(t *testing.T) {
	for _, scope := range []string{"", " ", "ESPN", "INFOBASKET", "INFOBASKET:", "INFOBASKET: \t"} {
		for _, id := range []string{"123", ""} {
			present, err := ValidateExternalID(scope, id)
			require.Error(t, err, scope)
			assert.False(t, present, scope)
		}
	}
}

// TestLinkScope проверяет единый формат поддомена и обязательность номера для ручной привязки.
func TestLinkScope(t *testing.T) {
	scope, err := LinkScope("INFOBASKET:ReG-1", "123")
	require.NoError(t, err)
	assert.Equal(t, "INFOBASKET:reg-1", scope)
	for _, host := range []string{"-reg", "reg-", "reg.test", "K", "user@host"} {
		_, err = LinkScope("INFOBASKET:"+host, "1")
		require.Error(t, err, host)
	}
	for _, id := range []string{"", "0", "00"} {
		_, err = LinkScope("ESPN_NBA", id)
		require.Error(t, err)
	}
}
