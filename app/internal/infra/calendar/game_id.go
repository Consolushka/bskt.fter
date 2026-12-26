// Package calendar изолирует ошибки отдельных полей календаря в пределах одной игры.
package calendar

import (
	"IMP/app/internal/core/players"
	"encoding/json"
	"strconv"
)

// GameID хранит положительный номер игры числового источника.
type GameID int

// EventID сохраняет цифры номера события ESPN вместе с ведущими нулями.
type EventID string

// UnmarshalJSON обнуляет недопустимый номер, не прерывая чтение остальных игр.
func (id *GameID) UnmarshalJSON(data []byte) error {
	*id = 0
	if value, err := strconv.Atoi(string(data)); err == nil && value > 0 {
		*id = GameID(value)
	}
	return nil
}

// UnmarshalJSON принимает только строку цифр с хотя бы одной ненулевой цифрой.
func (id *EventID) UnmarshalJSON(data []byte) error {
	*id = ""
	var value string
	if json.Unmarshal(data, &value) == nil {
		if ok, _ := players.ValidateExternalID("ESPN_NBA", value); ok {
			*id = EventID(value)
		}
	}
	return nil
}
