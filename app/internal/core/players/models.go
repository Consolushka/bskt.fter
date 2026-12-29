package players

import (
	"time"
)

type PlayerModel struct {
	Id        uint      `gorm:"column:id"`
	FullName  string    `gorm:"column:full_name"`
	BirthDate time.Time `gorm:"column:birth_date_at"`
	CreatedAt time.Time `gorm:"column:created_at"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

func (PlayerModel) TableName() string {
	return "players"
}

type GameTeamPlayerStatModel struct {
	Id                   uint      `gorm:"column:id"`
	GameId               uint      `gorm:"column:game_id"`
	TeamId               uint      `gorm:"column:team_id"`
	PlayerId             uint      `gorm:"column:player_id"`
	PlayedSeconds        int       `gorm:"column:played_seconds"`
	PlsMin               int8      `gorm:"column:plus_minus"`
	Points               uint8     `gorm:"column:points"`
	Assists              uint8     `gorm:"column:assists"`
	Rebounds             uint8     `gorm:"column:rebounds"`
	Steals               uint8     `gorm:"column:steals"`
	Blocks               uint8     `gorm:"column:blocks"`
	FieldGoalsPercentage float32   `gorm:"column:field_goals_percentage"`
	Turnovers            uint8     `gorm:"column:turnovers"`
	CreatedAt            time.Time `gorm:"column:created_at"`
	UpdatedAt            time.Time `gorm:"column:updated_at"`
}

func (GameTeamPlayerStatModel) TableName() string {
	return "game_team_player_stats"
}

// PlayerExternalIdModel связывает внешний номер игрока с его записью в базе.
type PlayerExternalIdModel struct {
	// Scope определяет источник номера. У Infobasket каждый поддомен задаёт отдельный источник.
	Scope string `gorm:"column:scope;primaryKey;not null;index:player_external_ids_player_id_scope_idx,priority:2"`
	// ExternalId хранит проверенный номер в записи провайдера.
	ExternalId string `gorm:"column:external_id;primaryKey;not null"`
	// PlayerId указывает на игрока в нашей базе.
	PlayerId uint `gorm:"column:player_id;type:int;not null;index:player_external_ids_player_id_scope_idx,priority:1"`
	// ConfirmedSourceBirthDate хранит подтверждённую оператором дополнительную дату рождения для этой связи.
	// Если дополнительной даты нет, поле равно nil.
	ConfirmedSourceBirthDate *time.Time `gorm:"column:confirmed_source_birth_date;type:date"`
}

// TableName возвращает имя таблицы привязок.
func (PlayerExternalIdModel) TableName() string {
	return "player_external_ids"
}

// DistinctPlayerModel хранит подтверждение оператора, что две записи относятся к разным людям.
type DistinctPlayerModel struct {
	// PlayerId1 указывает на игрока с меньшим ID.
	PlayerId1 uint `gorm:"column:player_id_1;type:int;primaryKey;autoIncrement:false;not null"`
	// PlayerId2 указывает на игрока с большим ID.
	PlayerId2 uint `gorm:"column:player_id_2;type:int;primaryKey;autoIncrement:false;not null"`
	// CreatedAt хранит время первого подтверждения.
	CreatedAt time.Time `gorm:"column:created_at;type:timestamp;not null;default:CURRENT_TIMESTAMP"`
}

// TableName возвращает имя таблицы отметок о разных людях.
func (DistinctPlayerModel) TableName() string {
	return "distinct_players"
}
