package games_repo

import (
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/teams"
	"IMP/app/internal/ports"
	"IMP/app/pkg/dbtest"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"gorm.io/gorm"
)

type GameRepoSuite struct {
	suite.Suite
	db   *gorm.DB
	tx   *gorm.DB
	repo Gorm
}

func (s *GameRepoSuite) SetupSuite() {
	s.db = dbtest.Setup(s.T(), &games.GameModel{}, &teams.GameTeamStatModel{}, &games.GameSource{})
	s.Require().NoError(s.db.Exec("CREATE UNIQUE INDEX game_key ON games(scheduled_at,tournament_id,title)").Error)
}

func (s *GameRepoSuite) SetupTest() {
	s.tx = s.db.Begin()
	s.repo = NewGormRepo(s.tx)
}

func (s *GameRepoSuite) TearDownTest() {
	s.tx.Rollback()
}

func (s *GameRepoSuite) TestExists() {
	now := time.Now().UTC().Truncate(time.Second)

	// Seed one game
	existingGame := games.GameModel{
		TournamentId: 1,
		Title:        "Lakers vs Bulls",
		ScheduledAt:  now,
	}
	s.tx.Create(&existingGame)

	// 1. Case: Something exists but NOT what we are looking for (Different Title)
	exists, err := s.repo.Exists(games.GameModel{
		TournamentId: 1,
		Title:        "Warriors vs Celtics",
		ScheduledAt:  now,
	})
	s.Require().NoError(err)
	s.False(exists, "Should return false for different title")

	// 1.1 Case: Different TournamentId
	exists, err = s.repo.Exists(games.GameModel{
		TournamentId: 2,
		Title:        "Lakers vs Bulls",
		ScheduledAt:  now,
	})
	s.Require().NoError(err)
	s.False(exists, "Should return false for different tournament id")

	// 2. Case: What we are looking for exists
	exists, err = s.repo.Exists(games.GameModel{
		TournamentId: 1,
		Title:        "Lakers vs Bulls",
		ScheduledAt:  now,
	})
	s.Require().NoError(err)
	s.True(exists, "Should return true for existing game")
}

// TestCreateAndVerify проверяет повтор импорта и игру без источника.
func (s *GameRepoSuite) TestCreateAndVerify() {
	game := games.GameModel{TournamentId: 1, Title: "A - B", ScheduledAt: time.Now().UTC().Truncate(time.Second)}
	saved, created, err := s.repo.CreateIfAbsent(game)
	s.Require().NoError(err)
	s.True(created)
	s.NotZero(saved.Id)
	_, created, err = s.repo.CreateIfAbsent(game)
	s.Require().NoError(err)
	s.False(created)
	exists, err := s.repo.Exists(games.GameModel{TournamentId: 1, ScheduledAt: game.ScheduledAt})
	s.Require().NoError(err)
	s.False(exists)
	_, err = s.repo.GetIdentity(games.GameModel{TournamentId: 1, Title: game.Title})
	s.Require().ErrorIs(err, gorm.ErrRecordNotFound)
	s.Require().NoError(s.tx.Create(&[]teams.GameTeamStatModel{{TeamId: 20, GameId: saved.Id}, {TeamId: 10, IsHome: true, GameId: saved.Id}}).Error)
	id, err := s.repo.GetIdentity(game)
	s.Require().NoError(err)
	s.Equal(games.GameIdentity{HomeTeamId: 10, AwayTeamId: 20}, id)
	source := games.GameSource{GameId: saved.Id, TournamentId: saved.TournamentId, Scope: "API_NBA", ExternalId: "1"}
	s.Require().NoError(s.repo.CreateSource(source))
	moved := game
	moved.ScheduledAt = moved.ScheduledAt.Add(time.Hour)
	second, created, err := s.repo.CreateIfAbsent(moved)
	s.Require().NoError(err)
	s.Require().True(created)
	source.GameId = second.Id
	s.Require().ErrorIs(s.repo.CreateSource(source), ports.ErrSourceConflict)
	source.Scope = "ESPN_NBA"
	s.Require().NoError(s.repo.CreateSource(source))
	id, err = s.repo.GetIdentity(game)
	s.Require().NoError(err)
	s.Equal(games.GameIdentity{HomeTeamId: 10, AwayTeamId: 20, Scope: "API_NBA", ExternalId: "1"}, id)
}

func TestGameRepoSuite(t *testing.T) {
	suite.Run(t, new(GameRepoSuite))
}
