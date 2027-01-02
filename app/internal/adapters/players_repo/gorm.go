package players_repo

import (
	"IMP/app/internal/core/players"
	"IMP/app/internal/ports"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Gorm работает с игроками в базе данных.
type Gorm struct{ db *gorm.DB }

// NewGormRepo создаёт репозиторий игроков на заданном соединении или транзакции.
func NewGormRepo(db *gorm.DB) Gorm { return Gorm{db: db} }

// ListByExternalIds одним запросом находит известные привязки в указанном источнике.
func (g Gorm) ListByExternalIds(scope string, ids []string) (map[string]players.PlayerModel, error) {
	var rows []struct {
		players.PlayerModel
		ExternalId string
	}
	err := g.db.Model(&players.PlayerModel{}).Select("players.*, e.external_id").
		Joins("JOIN player_external_ids e ON e.player_id = players.id").
		Where("e.scope = ? AND e.external_id IN ?", scope, ids).Find(&rows).Error
	result := make(map[string]players.PlayerModel, len(rows))
	for _, r := range rows {
		result[r.ExternalId] = r.PlayerModel
	}
	return result, err
}

// ListByNameAndDay учитывает старые записи с ненулевым временем суток.
func (g Gorm) ListByNameAndDay(name string, day time.Time) ([]players.PlayerModel, error) {
	day = players.CalendarDay(day)
	var rows []players.PlayerModel
	err := g.db.Where("full_name = ? AND birth_date_at >= ? AND birth_date_at < ?", name, day, day.AddDate(0, 0, 1)).Order("id").Find(&rows).Error
	return rows, err
}

// LockByIds блокирует существующих игроков по возрастанию номера до конца транзакции.
func (g Gorm) LockByIds(ids []uint) ([]players.PlayerModel, error) {
	var rows []players.PlayerModel
	err := g.db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id IN ?", ids).Order("id").Find(&rows).Error
	return rows, err
}

// ListLinks возвращает все привязки игроков с разрешёнными датами рождения.
func (g Gorm) ListLinks(ids []uint) ([]players.PlayerExternalIdModel, error) {
	var rows []players.PlayerExternalIdModel
	err := g.db.Where("player_id IN ?", ids).Order("player_id, scope, external_id").Find(&rows).Error
	return rows, err
}

// CreateIfAbsent записывает нового игрока с началом дня в дате рождения.
func (g Gorm) CreateIfAbsent(player players.PlayerModel) (players.PlayerModel, bool, error) {
	player.BirthDate = players.CalendarDay(player.BirthDate)
	result := g.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "full_name"}, {Name: "birth_date_at"}}, DoNothing: true}).Create(&player)
	return player, result.RowsAffected == 1, result.Error
}

// LinkIfAbsent создаёт привязку, если номер свободен в указанном источнике.
func (g Gorm) LinkIfAbsent(scope, externalId string, playerId uint) (bool, error) {
	link := players.PlayerExternalIdModel{PlayerId: playerId, Scope: scope, ExternalId: externalId}
	result := g.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "scope"}, {Name: "external_id"}}, DoNothing: true}).Create(&link)
	return result.RowsAffected == 1, result.Error
}

// CreateStat вставляет строку статистики. При повторе возвращает ошибку.
func (g Gorm) CreateStat(stat players.GameTeamPlayerStatModel) error {
	return g.db.Create(&stat).Error
}

var _ ports.PlayersRepo = (*Gorm)(nil)
