package calendar

import "time"

// GameTime хранит время начала матча с исходным смещением.
type GameTime time.Time

// UnmarshalJSON обнуляет ошибочную или отсутствующую дату только у этой игры.
func (t *GameTime) UnmarshalJSON(data []byte) error {
	var value time.Time
	if value.UnmarshalJSON(data) != nil {
		value = time.Time{}
	}
	*t = GameTime(value)
	return nil
}
