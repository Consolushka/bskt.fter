// Package calendar изолирует ошибки отдельных полей календаря в пределах одной игры.
package calendar

import "IMP/app/internal/core/externalid"

// GameID хранит положительный номер игры числового источника.
type GameID int

// UnmarshalJSON обнуляет недопустимый номер, не прерывая чтение остальных игр.
func (id *GameID) UnmarshalJSON(data []byte) error {
	*id = 0
	if value, err := externalid.Numeric(string(data)); err == nil {
		*id = GameID(value)
	}
	return nil
}
