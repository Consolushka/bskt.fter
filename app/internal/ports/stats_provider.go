package ports

import (
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/players"
	"IMP/app/internal/core/tournaments"
	"IMP/app/pkg/http"
	"time"
)

// StatsSource знает правила одного источника и не обращается к сети.
type StatsSource interface {
	// Scope возвращает имя базы, в пределах которой номера уникальны.
	Scope() string
	// CheckID различает отсутствующий номер (false, nil) и неверный (false, err).
	CheckID(id string) (present bool, err error)
	// GameStatsEndpoint возвращает адрес протокола и имя заголовка для ключа. Неверный номер даёт false.
	GameStatsEndpoint(externalID string) (http.Endpoint, bool)
}

// StatsSources находит правила источника по сохранённому scope. Клиента и ключей для этого не нужно.
type StatsSources interface {
	ByScope(scope string) (StatsSource, error)
}

// StatsFactory собирает всё, что нужно для опроса турниров одного провайдера.
type StatsFactory interface {
	// SearchFrom возвращает начало поиска игр для периода, который начинается в from.
	SearchFrom(from time.Time, manual bool) time.Time
	StatsProvider(settings tournaments.TournamentProvider, options PollOptions) (StatsProvider, error)
}

// StatsFactories находит фабрику по имени провайдера из настроек турнира.
type StatsFactories interface {
	ByName(name string) (StatsFactory, error)
}

// StatsProvider получает игры, протоколы и карточки игроков для одного турнира.
type StatsProvider interface {
	// Source возвращает правила источника, из которого получены игры.
	Source() StatsSource
	// RegulationMinutes возвращает длину матча без овертайма, если в турнире она не указана.
	RegulationMinutes() int
	// NeedsBio сообщает, может ли карточка игрока дополнить данные протокола.
	NeedsBio(player players.PlayerModel) bool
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
	// OnSkippedDate сообщает о дне, который источник не может отдать, и о причине.
	OnSkippedDate func(source StatsSource, day time.Time, reason string)
	// OnSkippedGame принимает источник, доступные данные игры и безопасное описание причины пропуска.
	OnSkippedGame func(source StatsSource, game games.GameStatEntity, reason string)
}
