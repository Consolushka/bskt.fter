package teams_repo

import (
	"IMP/app/internal/core/teams"
	"IMP/app/pkg/dbtest"
	"testing"

	"github.com/stretchr/testify/suite"
	"gorm.io/gorm"
)

type TeamRepoSuite struct {
	suite.Suite
	db   *gorm.DB
	tx   *gorm.DB
	repo Gorm
}

func (s *TeamRepoSuite) SetupSuite() {
	s.db = dbtest.Setup(s.T(), &teams.TeamModel{}, &teams.GameTeamStatModel{}, &teams.TeamExternalIdModel{})
	s.Require().NoError(s.db.Exec("CREATE UNIQUE INDEX team_stat ON game_team_stats(game_id,team_id)").Error)
	s.Require().NoError(s.db.Exec("CREATE UNIQUE INDEX home ON game_team_stats(game_id) WHERE is_home").Error)
}

func (s *TeamRepoSuite) SetupTest() {
	s.tx = s.db.Begin()
	s.repo = NewGormRepo(s.tx)
}

func (s *TeamRepoSuite) TearDownTest() {
	s.tx.Rollback()
}

func (s *TeamRepoSuite) TestFirstOrCreate_DuplicateInsertIsRejected() {
	s.Require().NoError(s.tx.Create(&teams.TeamModel{Name: "Lakers", HomeTown: "Los Angeles", Alias: "LAL"}).Error)

	err := s.tx.Create(&teams.TeamModel{Name: "Lakers", HomeTown: "Los Angeles", Alias: "LAK"}).Error

	s.Require().Error(err)
}

func (s *TeamRepoSuite) TestFirstOrCreate_ConcurrentCreateReturnsExistingTeam() {
	// Эмулируем другой воркер: чужая строка появляется после поиска, но до нашей вставки.
	const hook = "test:insert_conflicting_team"
	inserted := false
	err := s.db.Callback().Create().Before("gorm:create").Register(hook, func(tx *gorm.DB) {
		if inserted || tx.Statement.Table != "teams" {
			return
		}
		inserted = true
		tx.Session(&gorm.Session{NewDB: true}).Exec(
			"INSERT INTO teams (name, home_town, alias, created_at, updated_at) VALUES (?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)",
			"Lakers", "Los Angeles", "LAL")
	})
	s.Require().NoError(err)
	defer func() { s.Require().NoError(s.db.Callback().Create().Remove(hook)) }()

	got, created, err := s.repo.FirstOrCreate(teams.TeamModel{Name: "Lakers", HomeTown: "Los Angeles", Alias: "LAK"})

	s.Require().NoError(err)
	s.True(inserted)
	s.False(created)
	s.Equal("LAL", got.Alias)
	s.NotZero(got.Id)
	var count int64
	s.Require().NoError(s.tx.Model(&teams.TeamModel{}).Count(&count).Error)
	s.Equal(int64(1), count)
}

func (s *TeamRepoSuite) TestFirstOrCreate_FindExisting() {
	// 1. Seed two teams
	lakers := teams.TeamModel{Name: "Lakers", HomeTown: "Los Angeles"}
	bulls := teams.TeamModel{Name: "Bulls", HomeTown: "Chicago"}
	s.tx.Create(&lakers)
	s.tx.Create(&bulls)

	// 2. Try to find Lakers
	input := teams.TeamModel{Name: "Lakers", HomeTown: "Los Angeles"}
	res, created, err := s.repo.FirstOrCreate(input)

	// 3. Assert
	s.Require().NoError(err)
	s.False(created)
	s.Equal(lakers.Id, res.Id, "Should find the existing Lakers team")

	var count int64
	s.tx.Model(&teams.TeamModel{}).Count(&count)
	s.Equal(int64(2), count, "Total teams count should remain 2")
}

func (s *TeamRepoSuite) TestFirstOrCreate_ExistingKeepsAlias() {
	lakers := teams.TeamModel{Name: "Lakers", HomeTown: "Los Angeles", Alias: "LAL"}
	s.tx.Create(&lakers)

	res, created, err := s.repo.FirstOrCreate(teams.TeamModel{Name: "Lakers", HomeTown: "Los Angeles", Alias: "LAK"})

	s.Require().NoError(err)
	s.False(created)
	s.Equal("LAL", res.Alias)

	var stored teams.TeamModel
	s.tx.First(&stored, lakers.Id)
	s.Equal("LAL", stored.Alias)
}

func (s *TeamRepoSuite) TestFirstOrCreate_CreateNewGeneratesAlias() {
	res, created, err := s.repo.FirstOrCreate(teams.TeamModel{Name: `BK "Tambov"`, HomeTown: "Tambov"})

	s.Require().NoError(err)
	s.True(created)
	s.Equal("TAMBOV", res.Alias)
}

func (s *TeamRepoSuite) TestFirstOrCreate_CreateNew() {
	// 1. Seed one team
	lakers := teams.TeamModel{Name: "Lakers", HomeTown: "Los Angeles"}
	s.tx.Create(&lakers)

	// 2. Try to find/create Bulls
	input := teams.TeamModel{Name: "Bulls", HomeTown: "Chicago"}
	res, created, err := s.repo.FirstOrCreate(input)

	// 3. Assert
	s.Require().NoError(err)
	s.True(created)
	s.NotZero(res.Id)
	s.NotEqual(lakers.Id, res.Id)
	s.Equal("Bulls", res.Name)

	var count int64
	s.tx.Model(&teams.TeamModel{}).Count(&count)
	s.Equal(int64(2), count, "Total teams count should be 2 after creation")
}

// TestCreateStats проверяет роли команд и отказ при повторной вставке.
func (s *TeamRepoSuite) TestCreateStats() {
	home := teams.GameTeamStatModel{GameId: 1, TeamId: 10, IsHome: true}
	away := teams.GameTeamStatModel{GameId: 1, TeamId: 20}
	s.Require().NoError(s.repo.CreateStats(home))
	s.Require().NoError(s.repo.CreateStats(away))
	s.Require().Error(s.repo.CreateStats(away))
	var rows []teams.GameTeamStatModel
	s.Require().NoError(s.tx.Order("team_id").Find(&rows).Error)
	s.Require().Len(rows, 2)
	s.True(rows[0].IsHome)
	s.False(rows[1].IsHome)
}

func TestTeamRepoSuite(t *testing.T) {
	suite.Run(t, new(TeamRepoSuite))
}

func (s *TeamRepoSuite) TestFirstOrCreate_EmptyHomeTownMatchesByName() {
	existing := teams.TeamModel{Name: "Real Madrid", HomeTown: "Madrid", Alias: "RMA"}
	s.tx.Create(&existing)

	res, created, err := s.repo.FirstOrCreate(teams.TeamModel{Name: "Real Madrid"})

	s.Require().NoError(err)
	s.False(created)
	s.Equal(existing.Id, res.Id)
	s.Equal("RMA", res.Alias)

	var count int64
	s.tx.Model(&teams.TeamModel{}).Count(&count)
	s.Equal(int64(1), count)
}

func (s *TeamRepoSuite) TestFirstOrCreate_TooLongAliasIsRegenerated() {
	res, created, err := s.repo.FirstOrCreate(teams.TeamModel{Name: "Warriors", HomeTown: "Golden State", Alias: "ABCDEFGHIJK"})

	s.Require().NoError(err)
	s.True(created)
	s.Equal("WAR", res.Alias)
}

func (s *TeamRepoSuite) TestFindByExternalId_Found() {
	team := teams.TeamModel{Name: "Lakers", HomeTown: "Los Angeles", Alias: "LAL"}
	s.tx.Create(&team)
	s.tx.Create(&teams.TeamExternalIdModel{Scope: "ESPN_NBA", ExternalId: 9, TeamId: team.Id})

	res, found, err := s.repo.FindByExternalId("ESPN_NBA", 9)

	s.Require().NoError(err)
	s.True(found)
	s.Equal(team.Id, res.Id)
	s.Equal("Lakers", res.Name)
	s.Equal("LAL", res.Alias)
}

func (s *TeamRepoSuite) TestFindByExternalId_NotFound() {
	_, found, err := s.repo.FindByExternalId("ESPN_NBA", 9)

	s.Require().NoError(err)
	s.False(found)
}

func (s *TeamRepoSuite) TestFindByExternalId_ScopeIsPartOfKey() {
	team := teams.TeamModel{Name: "Lakers", HomeTown: "Los Angeles", Alias: "LAL"}
	s.tx.Create(&team)
	s.tx.Create(&teams.TeamExternalIdModel{Scope: "INFOBASKET:org", ExternalId: 9, TeamId: team.Id})

	_, found, err := s.repo.FindByExternalId("INFOBASKET:reg", 9)

	s.Require().NoError(err)
	s.False(found)
}

func (s *TeamRepoSuite) TestLinkExternalId_Creates() {
	team := teams.TeamModel{Name: "Lakers", HomeTown: "Los Angeles", Alias: "LAL"}
	s.tx.Create(&team)

	s.Require().NoError(s.repo.LinkExternalId("ESPN_NBA", 9, team.Id))

	res, found, err := s.repo.FindByExternalId("ESPN_NBA", 9)
	s.Require().NoError(err)
	s.True(found)
	s.Equal(team.Id, res.Id)
}

func (s *TeamRepoSuite) TestLinkExternalId_ExistingLinkIsKept() {
	first := teams.TeamModel{Name: "Lakers", HomeTown: "Los Angeles", Alias: "LAL"}
	second := teams.TeamModel{Name: "Bulls", HomeTown: "Chicago", Alias: "CHI"}
	s.tx.Create(&first)
	s.tx.Create(&second)

	s.Require().NoError(s.repo.LinkExternalId("ESPN_NBA", 9, first.Id))
	s.Require().NoError(s.repo.LinkExternalId("ESPN_NBA", 9, second.Id))

	res, found, err := s.repo.FindByExternalId("ESPN_NBA", 9)
	s.Require().NoError(err)
	s.True(found)
	s.Equal(first.Id, res.Id)

	var count int64
	s.tx.Model(&teams.TeamExternalIdModel{}).Count(&count)
	s.Equal(int64(1), count)
}
