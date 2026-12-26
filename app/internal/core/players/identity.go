package players

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

// CalendarDay возвращает исходную календарную дату в полночь UTC.
func CalendarDay(t time.Time) time.Time {
	year, month, day := t.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// IsKnownBirthDate сообщает, указана ли дата рождения. День 0001-01-01 означает отсутствие даты.
func IsKnownBirthDate(t time.Time) bool {
	return !CalendarDay(t).IsZero()
}

// ValidateExternalID проверяет запись ID для указанного источника. Поддомен Infobasket передаётся уже проверенным.
// Возвращает false без ошибки, если источник не указал ID.
func ValidateExternalID(scope, id string) (present bool, err error) {
	switch scope {
	case "ESPN_NBA":
		return validateESPNExternalID(id)
	case "API_NBA", "API_BASKETBALL", "SPORTOTEKA":
	default:
		leadHost, isInfobasket := strings.CutPrefix(scope, "INFOBASKET:")
		if !isInfobasket || strings.TrimSpace(leadHost) == "" {
			return false, errors.New("unknown scope for external ID")
		}
	}

	if id == "" || id == "0" {
		return false, nil
	}
	number, err := strconv.Atoi(id)
	if err != nil || number <= 0 || strconv.Itoa(number) != id {
		return false, errors.New("external ID must be a positive integer in canonical decimal form")
	}
	return true, nil
}

func validateESPNExternalID(id string) (bool, error) {
	present := false
	for i := 0; i < len(id); i++ {
		digit := id[i]
		if digit < '0' || digit > '9' {
			return false, errors.New("ESPN external ID must contain only ASCII digits")
		}
		present = present || digit != '0'
	}
	return present, nil
}
