package players_repo

import (
	"IMP/app/internal/core/players"
	"IMP/app/pkg/dbtest"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"gorm.io/gorm"
)

// TestPlayerReview проверяет сохранение решений оператора и полный откат при отказе.
func TestPlayerReview(t *testing.T) {
	suite.Run(t, new(reviewSuite))
}

type reviewSuite struct {
	suite.Suite
	db, tx *gorm.DB
	repo   Gorm
	day    time.Time
}

// SetupSuite создаёт таблицы и уникальный ключ статистики один раз.
func (s *reviewSuite) SetupSuite() {
	s.db = dbtest.Setup(s.T(), &players.PlayerModel{}, &players.DistinctPlayerModel{}, &players.PlayerExternalIdModel{}, &players.GameTeamPlayerStatModel{})
	s.Require().NoError(s.db.Exec("CREATE UNIQUE INDEX stat_key ON game_team_player_stats(game_id,team_id,player_id)").Error)
	s.day = time.Date(2000, 5, 10, 0, 0, 0, 0, time.UTC)
}

// SetupTest подготавливает игроков в отдельной транзакции.
func (s *reviewSuite) SetupTest() {
	s.tx = s.db.Begin()
	s.repo = NewGormRepo(s.tx)
	for i, name := range []string{"First", "Second", "Third", "Fourth", "Fifth"} {
		s.Require().NoError(s.tx.Create(&players.PlayerModel{Id: uint(i + 1), FullName: name, BirthDate: s.day}).Error)
	}
}

// TearDownTest отменяет данные отдельной проверки.
func (s *reviewSuite) TearDownTest() {
	s.Require().NoError(s.tx.Rollback().Error)
}

// TestDistinct проверяет повторы, прямой запрет на слияние и явную отмену.
func (s *reviewSuite) TestDistinct() {
	original := players.DistinctPlayerModel{PlayerId1: 1, PlayerId2: 2, CreatedAt: s.day}
	s.Require().NoError(s.tx.Create(&original).Error)
	s.Require().NoError(s.repo.SetDistinct(2, 1, true))
	plan, err := s.repo.PreviewMerge(1, 2)
	s.Require().NoError(err)
	s.True(plan.Distinct)
	_, err = s.repo.Merge(2, 1, nil)
	s.Require().ErrorContains(err, "разные люди")
	s.Equal([]players.DistinctPlayerModel{original}, s.marks())
	s.Require().NoError(s.repo.SetDistinct(1, 2, false))
	s.Require().NoError(s.repo.SetDistinct(2, 1, false))
	s.Empty(s.marks())
	s.Require().Error(s.repo.SetDistinct(2, 2, true))
	s.Require().ErrorIs(s.repo.SetDistinct(2, 99, false), players.ErrPlayerNotFound)
}

// TestLink проверяет привязку второго номера и отказ при попытке изменить владельца.
func (s *reviewSuite) TestLink() {
	first := players.PlayerExternalIdModel{PlayerId: 1, Scope: "INFOBASKET:reg", ExternalId: "7", ConfirmedSourceBirthDate: &s.day}
	s.Require().NoError(s.tx.Create(&first).Error)
	s.Require().NoError(s.repo.LinkExternalId("INFOBASKET:ReG", "7", 1))
	s.Require().NoError(s.repo.LinkExternalId("INFOBASKET:ReG", "8", 1))
	s.Require().ErrorContains(s.repo.LinkExternalId("INFOBASKET:reg", "7", 2), "игроку 1")
	s.Require().Error(s.repo.LinkExternalId("API_NBA", "00123", 1))
	s.Require().ErrorIs(s.repo.LinkExternalId("ESPN_NBA", "00123", 99), players.ErrPlayerNotFound)
	links, err := s.repo.ListLinks([]uint{1, 2})
	s.Require().NoError(err)
	s.Equal([]players.PlayerExternalIdModel{first, {PlayerId: 1, Scope: "INFOBASKET:reg", ExternalId: "8"}}, links)
}

// TestMerge проверяет перенос и объединение отметок с сохранением времени и статистики за разные команды.
func (s *reviewSuite) TestMerge() {
	later := s.day.AddDate(0, 0, 1)
	marks := []players.DistinctPlayerModel{
		{PlayerId1: 1, PlayerId2: 3, CreatedAt: s.day},
		{PlayerId1: 1, PlayerId2: 5, CreatedAt: s.day},
		{PlayerId1: 4, PlayerId2: 5, CreatedAt: later},
	}
	s.Require().NoError(s.tx.Create(&marks).Error)
	s.Require().NoError(s.repo.CreateStat(players.GameTeamPlayerStatModel{PlayerId: 1, GameId: 8, TeamId: 3, Points: 19}))
	s.Require().NoError(s.repo.CreateStat(players.GameTeamPlayerStatModel{PlayerId: 4, GameId: 8, TeamId: 5, Points: 3}))
	s.Require().NoError(s.repo.LinkExternalId("ESPN_NBA", "00123", 1))
	plan, err := s.repo.PreviewMerge(4, 1)
	s.Require().NoError(err)
	s.Equal("Fourth", plan.Keep.FullName)
	s.Equal("First", plan.From.FullName)
	s.EqualValues(1, plan.Stats)
	s.Require().Len(plan.Marks, 2)
	s.True(plan.Marks[1].Exists)
	s.Equal(marks, s.marks())
	s.Require().NoError(s.repo.CreateStat(players.GameTeamPlayerStatModel{PlayerId: 1, GameId: 9, TeamId: 3, Points: 10}))
	result, err := s.repo.Merge(4, 1, nil)
	s.Require().NoError(err)
	s.Equal(players.MergeResult{KeepId: 4, Stats: 2, Links: 1, Marks: 2}, result)
	s.Equal([]players.DistinctPlayerModel{{PlayerId1: 3, PlayerId2: 4, CreatedAt: s.day}, marks[2]}, s.marks())
	var stats []players.GameTeamPlayerStatModel
	s.Require().NoError(s.tx.Order("id").Find(&stats).Error)
	s.Require().Len(stats, 3)
	for i, stat := range stats {
		s.EqualValues(4, stat.PlayerId)
		s.Equal([]uint8{19, 3, 10}[i], stat.Points)
	}
	linked, err := s.repo.ListByExternalIds("ESPN_NBA", []string{"00123"})
	s.Require().NoError(err)
	s.Equal(plan.Keep, linked["00123"])
	_, err = s.repo.Merge(4, 1, nil)
	s.Require().ErrorIs(err, players.ErrPlayerNotFound)
	_, err = s.repo.PreviewMerge(1, 4)
	s.Require().ErrorIs(err, players.ErrPlayerNotFound)
}

// TestStatsConflict проверяет полный список общих игр за одну команду.
func (s *reviewSuite) TestStatsConflict() {
	for _, id := range []uint{1, 2} {
		for _, game := range []uint{8, 5} {
			s.Require().NoError(s.repo.CreateStat(players.GameTeamPlayerStatModel{PlayerId: id, GameId: game, TeamId: 3}))
		}
	}
	plan, err := s.repo.PreviewMerge(1, 2)
	s.Require().NoError(err)
	s.Equal([]players.StatConflict{{GameId: 5, TeamId: 3}, {GameId: 8, TeamId: 3}}, plan.Conflicts)
	_, err = s.repo.Merge(1, 2, nil)
	s.Require().ErrorContains(err, "игра 8")
	s.unchanged(plan)
}

// TestConfirmations проверяет точность подтверждений, замену и снятие исключения только на переносимых привязках.
func (s *reviewSuite) TestConfirmations() {
	b := s.day.AddDate(0, 0, 1)
	s.birth(2, b)
	links := []players.PlayerExternalIdModel{
		{PlayerId: 1, Scope: "API_NBA", ExternalId: "7", ConfirmedSourceBirthDate: &b},
		{PlayerId: 2, Scope: "API_NBA", ExternalId: "8", ConfirmedSourceBirthDate: &s.day},
		{PlayerId: 2, Scope: "ESPN_NBA", ExternalId: "007"},
	}
	s.Require().NoError(s.tx.Create(&links).Error)
	plan, err := s.repo.PreviewMerge(1, 2)
	s.Require().NoError(err)
	s.Equal(links[:1], plan.KeepLinks)
	s.Require().Len(plan.Links, 2)
	first := players.SourceDateConfirmation{Scope: "API_NBA", ExternalId: "8", Date: b}
	second := players.SourceDateConfirmation{Scope: "ESPN_NBA", ExternalId: "007", Date: b}
	for _, dates := range [][]players.SourceDateConfirmation{nil, {first}, {second, second}, {first, second, first},
		{first, {Scope: "ESPN_NBA", ExternalId: "7", Date: b}},
		{first, {Scope: "ESPN_NBA", ExternalId: "007", Date: s.day}},
		{second, {Scope: "API_BASKETBALL", ExternalId: "8", Date: b}},
	} {
		_, err = s.repo.Merge(1, 2, dates)
		s.Require().Error(err)
		s.unchanged(plan)
	}
	_, err = s.repo.Merge(1, 2, []players.SourceDateConfirmation{second, first})
	s.Require().NoError(err)
	for i := 1; i < len(links); i++ {
		links[i].PlayerId = 1
		links[i].ConfirmedSourceBirthDate = &b
	}
	got, err := s.repo.ListLinks([]uint{1, 2})
	s.Require().NoError(err)
	s.Equal(links, got)

	s.birth(3, time.Time{})
	s.Require().NoError(s.tx.Create(&players.PlayerExternalIdModel{PlayerId: 3, Scope: "API_NBA", ExternalId: "9", ConfirmedSourceBirthDate: &s.day}).Error)
	_, err = s.repo.Merge(1, 3, nil)
	s.Require().NoError(err)
	got, err = s.repo.ListLinks([]uint{1})
	s.Require().NoError(err)
	s.Require().Len(got, 4)
	s.Nil(got[2].ConfirmedSourceBirthDate)
}

// TestDateLoss проверяет запрет без предварительного просмотра, с привязкой и без неё.
func (s *reviewSuite) TestDateLoss() {
	s.birth(1, time.Time{})
	_, err := s.repo.Merge(1, 2, nil)
	s.Require().ErrorContains(err, "направление")
	s.Require().NoError(s.repo.LinkExternalId("API_NBA", "7", 2))
	plan, err := s.repo.PreviewMerge(1, 2)
	s.Require().NoError(err)
	s.True(plan.DateLoss)
	_, err = s.repo.Merge(1, 2, []players.SourceDateConfirmation{{Scope: "API_NBA", ExternalId: "7", Date: s.day}})
	s.Require().Error(err)
	s.unchanged(plan)
	_, err = s.repo.Merge(2, 1, nil)
	s.Require().NoError(err)
}

// TestRollback имитирует сбой переноса привязки и пропуск удаления игрока после переноса отметок.
func (s *reviewSuite) TestRollback() {
	s.Require().NoError(s.repo.LinkExternalId("API_NBA", "7", 2))
	s.Require().NoError(s.repo.SetDistinct(3, 2, true))
	s.Require().NoError(s.repo.CreateStat(players.GameTeamPlayerStatModel{PlayerId: 2, GameId: 1, TeamId: 3}))
	plan, err := s.repo.PreviewMerge(1, 2)
	s.Require().NoError(err)
	for _, failure := range []string{"BEFORE UPDATE ON player_external_ids BEGIN SELECT RAISE(ABORT,'link'); END", "BEFORE DELETE ON players BEGIN SELECT RAISE(IGNORE); END"} {
		s.Require().NoError(s.tx.Exec("CREATE TRIGGER fail " + failure).Error)
		res, mergeErr := s.repo.Merge(1, 2, nil)
		s.Require().Error(mergeErr)
		s.Empty(res)
		s.unchanged(plan)
		s.Require().NoError(s.tx.Exec("DROP TRIGGER fail").Error)
	}
}

// TestNewNeighbor имитирует появление отметки во время ожидания блокировок.
func (s *reviewSuite) TestNewNeighbor() {
	s.Require().NoError(s.repo.SetDistinct(1, 5, true))
	reads := 0
	callback := s.db.Callback().Query()
	s.Require().NoError(callback.After("gorm:query").Register("review:stale_neighbors", func(tx *gorm.DB) {
		if marks, ok := tx.Statement.Dest.(*[]players.DistinctPlayerModel); ok {
			reads++
			if reads == 1 {
				*marks = nil
			}
		}
	}))
	defer func() { s.Require().NoError(callback.Remove("review:stale_neighbors")) }()
	_, err := s.repo.Merge(2, 1, nil)
	s.Require().NoError(err)
	s.Equal(4, reads)
	marks := s.marks()
	s.Require().Len(marks, 1)
	s.EqualValues(2, marks[0].PlayerId1)
	s.EqualValues(5, marks[0].PlayerId2)
}

func (s *reviewSuite) marks() []players.DistinctPlayerModel {
	var marks []players.DistinctPlayerModel
	s.Require().NoError(s.tx.Order("player_id_1, player_id_2").Find(&marks).Error)
	return marks
}

func (s *reviewSuite) birth(id uint, day time.Time) {
	s.Require().NoError(s.tx.Model(&players.PlayerModel{}).Where("id = ?", id).Update("birth_date_at", day).Error)
}

func (s *reviewSuite) unchanged(plan players.MergePlan) {
	got, err := s.repo.PreviewMerge(plan.Keep.Id, plan.From.Id)
	s.Require().NoError(err)
	s.Equal(plan, got)
}
