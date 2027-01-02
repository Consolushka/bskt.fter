// Package externalid проверяет числовые номера игр и игроков.
package externalid

import (
	"errors"
	"strconv"
)

// CheckNumeric проверяет номер источников, у которых он записан числом.
// Пустая строка и ноль означают, что номера нет, это не ошибка.
func CheckNumeric(id string) (present bool, err error) {
	if id == "" || id == "0" {
		return false, nil
	}
	_, err = Numeric(id)
	return err == nil, err
}

// Numeric разбирает обязательный положительный номер без знака и ведущих нулей.
func Numeric(id string) (int, error) {
	n, err := strconv.Atoi(id)
	if err != nil || n <= 0 || strconv.Itoa(n) != id {
		return 0, errors.New("invalid numeric ID")
	}
	return n, nil
}
