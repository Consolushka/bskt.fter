package espn

import (
	"encoding/json"
	"errors"
)

// EventID сохраняет цифры номера события вместе с ведущими нулями.
type EventID string

// UnmarshalJSON принимает только строку цифр с хотя бы одной ненулевой цифрой.
// Недопустимый номер становится пустым, не прерывая чтение остальных игр.
func (id *EventID) UnmarshalJSON(data []byte) error {
	*id = ""
	var value string
	if json.Unmarshal(data, &value) == nil {
		if ok, _ := checkID(value); ok {
			*id = EventID(value)
		}
	}
	return nil
}

// checkID разрешает ведущие нули и не ограничивает длину номера диапазоном int.
// Пустая строка и последовательность из одних нулей означают отсутствие номера.
func checkID(id string) (bool, error) {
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
