package players_repo

import (
	"IMP/app/internal/core/players"
	"IMP/app/pkg/dbtest"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"gorm.io/gorm"
)

type PlayerRepoSuite struct {
	suite.Suite
	db   *gorm.DB
	tx   *gorm.DB
	repo Gorm
}

func (s *PlayerRepoSuite) SetupSuite() {
	s.db = dbtest.Setup(s.T(), &players.PlayerModel{}, &players.GameTeamPlayerStatModel{}, &players.PlayerExternalIdModel{})
	s.Require().NoError(s.db.Exec("CREATE UNIQUE INDEX player_key ON players(full_name,birth_date_at)").Error)
	s.Require().NoError(s.db.Exec("CREATE UNIQUE INDEX stat_key ON game_team_player_stats(game_id,team_id,player_id)").Error)
}

func (s *PlayerRepoSuite) SetupTest() {
	s.tx = s.db.Begin()
	s.repo = NewGormRepo(s.tx)
}

func (s *PlayerRepoSuite) TearDownTest() {
	s.tx.Rollback()
}

// TestListByNameAndDay проверяет старые строки со временем и занятые неизвестные даты.
func (s *PlayerRepoSuite) TestListByNameAndDay() {
	day := time.Date(1990, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, date := range []time.Time{day, day.Add(time.Hour), day.Add(24 * time.Hour), time.Time{}.Add(time.Hour)} {
		s.Require().NoError(s.tx.Create(&players.PlayerModel{FullName: "John Doe", BirthDate: date}).Error)
	}
	rows, err := s.repo.ListByNameAndDay("John Doe", day.Add(time.Hour))
	s.Require().NoError(err)
	s.Len(rows, 2)
	rows, err = s.repo.ListByNameAndDay("John Doe", time.Time{})
	s.Require().NoError(err)
	s.Len(rows, 1)
}

// TestLinks проверяет два источника, порядок блокировки и конфликты записей.
func (s *PlayerRepoSuite) TestLinks() {
	first, created, err := s.repo.CreateIfAbsent(players.PlayerModel{FullName: "John Doe"})
	s.Require().NoError(err)
	s.True(created)
	_, created, err = s.repo.CreateIfAbsent(players.PlayerModel{FullName: "John Doe"})
	s.Require().NoError(err)
	s.False(created)
	second, created, err := s.repo.CreateIfAbsent(players.PlayerModel{FullName: "John Doe", BirthDate: time.Now()})
	s.Require().NoError(err)
	s.True(created)
	s.Zero(second.BirthDate.Hour())
	ids := []uint{second.Id, first.Id}
	locked, err := s.repo.LockByIds(ids)
	s.Require().NoError(err)
	s.Require().Len(locked, 2)
	s.Equal(first.Id, locked[0].Id)
	for scope, id := range map[string]uint{"INFOBASKET:org": first.Id, "INFOBASKET:reg": second.Id} {
		ok, linkErr := s.repo.LinkIfAbsent(scope, "7", id)
		s.Require().NoError(linkErr)
		s.True(ok)
		ok, linkErr = s.repo.LinkIfAbsent(scope, "7", 100)
		s.Require().NoError(linkErr)
		s.False(ok)
		found, findErr := s.repo.ListByExternalIds(scope, []string{"7", "8"})
		s.Require().NoError(findErr)
		s.Len(found, 1)
		s.Equal(id, found["7"].Id)
	}
	links, err := s.repo.ListLinks(ids)
	s.Require().NoError(err)
	s.Len(links, 2)
	stat := players.GameTeamPlayerStatModel{GameId: 1, TeamId: 2, PlayerId: first.Id}
	s.Require().NoError(s.repo.CreateStat(stat))
	s.Require().Error(s.repo.CreateStat(stat))
}

func TestPlayerRepoSuite(t *testing.T) {
	suite.Run(t, new(PlayerRepoSuite))
}
