package games_repo

import (
	"IMP/app/internal/core/games"
	"IMP/app/internal/ports"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Gorm работает с играми в базе данных.
type Gorm struct{ db *gorm.DB }

// NewGormRepo создаёт репозиторий игр на заданном соединении или транзакции.
func NewGormRepo(db *gorm.DB) Gorm { return Gorm{db: db} }

// Exists проверяет наличие игры по всем трём полям уникального ключа.
func (g Gorm) Exists(model games.GameModel) (bool, error) {
	var count int64
	err := g.byKey(model).Count(&count).Error
	return count > 0, err
}

// CreateIfAbsent добавляет игру, оставляя прежнюю запись без изменений при повторе.
func (g Gorm) CreateIfAbsent(game games.GameModel) (games.GameModel, bool, error) {
	result := g.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "scheduled_at"}, {Name: "tournament_id"}, {Name: "title"}}, DoNothing: true}).Create(&game)
	return game, result.RowsAffected == 1, result.Error
}

// GetIdentity читает доступные стороны и источник, включая игры без привязки.
func (g Gorm) GetIdentity(game games.GameModel) (games.GameIdentity, error) {
	var id games.GameIdentity
	err := g.byKey(game).
		Select("h.team_id AS home_team_id, a.team_id AS away_team_id, s.scope, s.external_id").
		Joins("LEFT JOIN game_team_stats h ON h.game_id = games.id AND h.is_home").
		Joins("LEFT JOIN game_team_stats a ON a.game_id = games.id AND NOT a.is_home").
		Joins("LEFT JOIN game_sources s ON s.game_id = games.id").Take(&id).Error
	return id, err
}

// CreateSource закрепляет номер матча только за новой игрой.
func (g Gorm) CreateSource(source games.GameSource) error {
	result := g.db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tournament_id"}, {Name: "scope"}, {Name: "external_id"}}, DoNothing: true}).Create(&source)
	if result.Error == nil && result.RowsAffected == 0 {
		return ports.ErrSourceConflict
	}
	return result.Error
}

var _ ports.GamesRepo = (*Gorm)(nil)

func (g Gorm) byKey(game games.GameModel) *gorm.DB {
	return g.db.Model(&games.GameModel{}).Where("games.scheduled_at = ? AND games.tournament_id = ? AND games.title = ?", game.ScheduledAt, game.TournamentId, game.Title)
}
