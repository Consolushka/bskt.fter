package ports

import (
	"IMP/app/internal/core/players"
	"context"
)

// PlayerReportRepo предоставляет данные для сравнения игроков на один момент времени.
type PlayerReportRepo interface {
	// WithSnapshot выполняет read в транзакции только для чтения. При ошибке результат использовать нельзя.
	WithSnapshot(ctx context.Context, read func(ReportReader) error) error
}

// ReportReader доступен только на время вызова read в WithSnapshot.
type ReportReader interface {
	// ListPlayers возвращает всех игроков, включая тех, у кого нет матчей.
	ListPlayers() ([]players.PlayerModel, error)
	// ListDistinct возвращает отмеченные оператором пары по возрастанию номеров.
	ListDistinct() ([]players.PlayerPair, error)
	// ListTeams возвращает по одной записи на каждую команду игрока за все сезоны.
	ListTeams() ([]players.PlayerTeam, error)
	// ListLastGames возвращает последние матчи по номерам игроков. Игроки без матчей в результат не входят.
	ListLastGames(ids []uint) (map[uint]players.LastGame, error)
}
