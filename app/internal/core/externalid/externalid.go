// Package externalid проверяет внешние номера игр и игроков по правилам источника.
package externalid

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// InfobasketHost проверяет поддомен до приведения к нижнему регистру.
func InfobasketHost(host string) (string, bool) {
	if !dnsLabel.MatchString(host) {
		return "", false
	}
	return strings.ToLower(host), true
}

// Validate проверяет номер у известного источника. Отсутствие номера даёт false без ошибки.
// У игры номер обязателен, поэтому для неё допустим только результат true.
func Validate(scope, id string) (present bool, err error) {
	switch scope {
	case "ESPN_NBA":
		return ESPN(id)
	case "API_NBA", "API_BASKETBALL", "SPORTOTEKA":
	default:
		host, found := strings.CutPrefix(scope, "INFOBASKET:")
		if !found || !dnsLabel.MatchString(host) {
			return false, errors.New("unknown scope for external ID")
		}
	}
	return CheckNumeric(id)
}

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

// ESPN разрешает ведущие нули и не ограничивает длину номера диапазоном int.
// Пустая строка и последовательность из одних нулей означают отсутствие номера.
func ESPN(id string) (bool, error) {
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

var dnsLabel = regexp.MustCompile("^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$")
