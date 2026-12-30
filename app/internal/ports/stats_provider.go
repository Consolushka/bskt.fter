package ports

import (
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/players"
	"time"
)

type StatsProvider interface {
	// GetGamesStatsByPeriod возвращает завершённые игры с числом периодов.
	// Процессор рассчитывает длительность по регламенту турнира перед вызовом EnrichGameStats.
	GetGamesStatsByPeriod(from, to time.Time) ([]games.GameStatEntity, error)
	// EnrichGameStats дополняет статистику, сохраняя команды, название и длительность матча.
	EnrichGameStats(game games.GameStatEntity) (games.GameStatEntity, error)
	GetPlayerBio(id string) (players.PlayerBioEntity, error)
}

// PollOptions задаёт режим получения календаря и обработку пропусков до передачи игр процессору.
type PollOptions struct {
	// Manual указывает на ручной запрос за выбранный период.
	Manual bool
	// OnSkippedDate сообщает о пропуске дня из-за ограничения API NBA.
	OnSkippedDate func(day time.Time)
	// OnSkippedGame принимает доступные данные игры и безопасное описание причины пропуска.
	OnSkippedGame func(scope string, game games.GameStatEntity, reason string)
}
