package games

import "time"

type GameModel struct {
	Id           uint      `gorm:"column:id"`
	TournamentId uint      `gorm:"column:tournament_id"`
	ScheduledAt  time.Time `gorm:"column:scheduled_at"`
	Title        string    `gorm:"column:title"`
	Duration     int       `gorm:"column:duration"`
	CreatedAt    time.Time `gorm:"column:created_at"`
	UpdatedAt    time.Time `gorm:"column:updated_at"`
}

func (GameModel) TableName() string {
	return "games"
}

// GameSource хранит внешний номер и источник статистики, из которого импортировали игру.
type GameSource struct {
	// GameId указывает на сохранённую игру.
	GameId uint `gorm:"column:game_id;type:int;primaryKey;autoIncrement:false;not null"`
	// TournamentId берётся из той же сохранённой игры.
	TournamentId uint `gorm:"column:tournament_id;type:int;not null;uniqueIndex:game_sources_tournament_scope_external_id_key,priority:1"`
	// Scope определяет источник номера игры на момент импорта.
	Scope string `gorm:"column:scope;not null;uniqueIndex:game_sources_tournament_scope_external_id_key,priority:2"`
	// ExternalId хранит проверенный номер игры у источника.
	ExternalId string `gorm:"column:external_id;not null;uniqueIndex:game_sources_tournament_scope_external_id_key,priority:3"`
}

// TableName возвращает имя таблицы источников игр.
func (GameSource) TableName() string {
	return "game_sources"
}
