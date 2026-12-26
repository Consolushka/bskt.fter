package players

import (
	"errors"
	"regexp"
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

// InfobasketHost проверяет поддомен до приведения к нижнему регистру.
func InfobasketHost(host string) (string, bool) {
	if !dnsLabel.MatchString(host) {
		return "", false
	}
	return strings.ToLower(host), true
}

// LinkScope проверяет обязательный внешний номер и возвращает источник в том же виде, что при импорте.
func LinkScope(scope, id string) (string, error) {
	if host, ok := strings.CutPrefix(scope, "INFOBASKET:"); ok {
		label, valid := InfobasketHost(host)
		if !valid {
			return "", errors.New("неверный поддомен Infobasket")
		}
		scope = "INFOBASKET:" + label
	}
	if ok, err := ValidateExternalID(scope, id); err != nil || !ok {
		return "", errors.New("неверный источник или номер игрока")
	}
	return scope, nil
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

var dnsLabel = regexp.MustCompile("^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$")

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
