package players

import "time"

// CalendarDay возвращает исходную календарную дату в полночь UTC.
func CalendarDay(t time.Time) time.Time {
	year, month, day := t.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// IsKnownBirthDate сообщает, указана ли дата рождения. День 0001-01-01 означает отсутствие даты.
func IsKnownBirthDate(t time.Time) bool {
	return !CalendarDay(t).IsZero()
}
