package players

import (
	"IMP/app/internal/core/externalid"
	"errors"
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

// LinkScope проверяет обязательный внешний номер и возвращает источник в том же виде, что при импорте.
func LinkScope(scope, id string) (string, error) {
	if host, ok := strings.CutPrefix(scope, "INFOBASKET:"); ok {
		label, valid := externalid.InfobasketHost(host)
		if !valid {
			return "", errors.New("неверный поддомен Infobasket")
		}
		scope = "INFOBASKET:" + label
	}
	if ok, err := externalid.Validate(scope, id); err != nil || !ok {
		return "", errors.New("неверный источник или номер игрока")
	}
	return scope, nil
}
