package ports

import (
	"IMP/app/internal/core/players"
	"time"
)

// PlayersRepo находит игроков и записывает их привязки и статистику.
type PlayersRepo interface {
	// ListByExternalIds возвращает игроков по привязанным номерам указанного источника.
	ListByExternalIds(scope string, ids []string) (map[string]players.PlayerModel, error)
	// ListByNameAndDay учитывает календарный день без перевода часового пояса, включая неизвестную дату.
	ListByNameAndDay(name string, day time.Time) ([]players.PlayerModel, error)
	// LockByIds блокирует найденные строки в порядке ID до конца транзакции.
	LockByIds(ids []uint) ([]players.PlayerModel, error)
	// ListLinks возвращает все привязки выбранных игроков.
	ListLinks(ids []uint) ([]players.PlayerExternalIdModel, error)
	// CreateIfAbsent возвращает true, если сочетание имени и даты было свободно и игрок создан.
	CreateIfAbsent(player players.PlayerModel) (players.PlayerModel, bool, error)
	// LinkIfAbsent возвращает true только при создании привязки.
	LinkIfAbsent(scope, externalId string, playerId uint) (bool, error)
	// CreateStat записывает статистику одного игрока. Повтор строки считается ошибкой.
	CreateStat(stat players.GameTeamPlayerStatModel) error
}
