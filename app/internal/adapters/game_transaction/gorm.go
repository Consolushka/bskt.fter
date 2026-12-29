package game_transaction

import (
	"IMP/app/internal/adapters/games_repo"
	"IMP/app/internal/adapters/players_repo"
	"IMP/app/internal/adapters/teams_repo"
	"IMP/app/internal/ports"
	"database/sql"
	"fmt"

	"gorm.io/gorm"
)

// Gorm выполняет запись матча в одной транзакции.
type Gorm struct{ db *gorm.DB }

// NewGorm связывает запись матча с указанной базой.
func NewGorm(db *gorm.DB) Gorm { return Gorm{db: db} }

// Within передаёт репозитории одной транзакции и фиксирует её только при успехе.
func (g Gorm) Within(fn func(ports.GamesRepo, ports.TeamsRepo, ports.PlayersRepo) error) error {
	err := g.db.Transaction(func(tx *gorm.DB) error {
		return fn(games_repo.NewGormRepo(tx), teams_repo.NewGormRepo(tx), players_repo.NewGormRepo(tx))
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("save game transaction: %w", err)
	}
	return nil
}

var _ ports.GameTransaction = (*Gorm)(nil)
