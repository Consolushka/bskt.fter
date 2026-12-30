package tournaments

import (
	"IMP/app/internal/core/leagues"
	"errors"
	"math"
	"time"

	"gorm.io/gorm"
)

type TournamentModel struct {
	Id                 uint       `gorm:"column:id"`
	LeagueId           uint       `gorm:"column:league_id"`
	Name               string     `gorm:"column:name"`
	Tier               *int16     `gorm:"column:tier"`
	StartAt            *time.Time `gorm:"column:start_at"`
	EndAt              *time.Time `gorm:"column:end_at"`
	RegulationDuration int        `gorm:"column:regulation_duration"`
	// OvertimeDuration задаёт минуты одного овертайма. nil означает игру без таймера.
	OvertimeDuration *int           `gorm:"column:overtime_duration"`
	CreatedAt        time.Time      `gorm:"column:created_at"`
	UpdatedAt        time.Time      `gorm:"column:updated_at"`
	DeletedAt        gorm.DeletedAt `gorm:"column:deleted_at"`

	League   leagues.LeagueModel `gorm:"foreignKey:LeagueId"`
	Provider TournamentProvider  `gorm:"foreignKey:TournamentId"`
}

func (TournamentModel) TableName() string {
	return "tournaments"
}

// GameDuration считает минуты завершённого матча по числу периодов.
// Длительность овертайма без таймера по числу периодов определить нельзя.
func (t TournamentModel) GameDuration(periods int) (int, error) {
	if periods <= 0 {
		return 0, errors.New("invalid number of periods")
	}
	if t.RegulationDuration <= 0 || t.RegulationDuration > math.MaxInt32 {
		return 0, errors.New("invalid regulation duration")
	}
	if periods <= 4 {
		return t.RegulationDuration, nil
	}
	if t.OvertimeDuration == nil {
		return 0, errors.New("untimed overtime")
	}
	overtime := *t.OvertimeDuration
	// games.duration хранится в PostgreSQL как целое число из четырёх байтов.
	if overtime <= 0 || periods-4 > (math.MaxInt32-t.RegulationDuration)/overtime {
		return 0, errors.New("invalid overtime duration or period count")
	}
	return t.RegulationDuration + (periods-4)*overtime, nil
}

// HasEnded сообщает, прошла ли дата окончания турнира. Неизвестная дата (NULL) — не закончился.
func (t TournamentModel) HasEnded(now time.Time) bool {
	return t.EndAt != nil && now.After(*t.EndAt)
}

// IsWithinPeriod сверяет момент с датами турнира. Неизвестная дата (NULL) не проверяется.
func (t TournamentModel) IsWithinPeriod(at time.Time) bool {
	if t.StartAt != nil && at.Before(*t.StartAt) {
		return false
	}
	if t.EndAt != nil && at.After(t.EndAt.Add(endDateTolerance)) {
		return false
	}
	return true
}

type TournamentProvider struct {
	TournamentId uint      `gorm:"column:tournament_id"`
	ProviderName string    `gorm:"column:provider_name"`
	ExternalId   *string   `gorm:"column:external_id"`
	Params       []byte    `gorm:"column:params;type:json"`
	CreatedAt    time.Time `gorm:"column:created_at"`
	UpdatedAt    time.Time `gorm:"column:updated_at"`
}

func (TournamentProvider) TableName() string {
	return "tournament_providers"
}

// end_at обычно задан датой без времени (полночь UTC), а вечерняя игра последнего дня
// в UTC уже приходится на следующие сутки — запас нужен, чтобы не считать её выходом за даты.
const endDateTolerance = 36 * time.Hour
