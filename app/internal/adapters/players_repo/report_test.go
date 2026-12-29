package players_repo

import (
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/leagues"
	"IMP/app/internal/core/players"
	"IMP/app/internal/core/teams"
	"IMP/app/internal/core/tournaments"
	"IMP/app/internal/ports"
	"IMP/app/pkg/dbtest"
	"context"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// TestLastGamesPostgresQuery проверяет, что весь список игроков передаётся одним параметром без подключения к БД.
func TestLastGamesPostgresQuery(t *testing.T) {
	db, err := gorm.Open(postgres.Open(""), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	require.NoError(t, err)
	reader := reportReader{db}
	query, err := reader.lastGamesQuery([]uint{17, 42})
	require.NoError(t, err)
	require.Contains(t, query.Statement.SQL.String(), "= ANY(CAST($1 AS integer[]))")
	require.Equal(t, []any{"{17,42}"}, query.Statement.Vars)
	for _, id := range []uint{0, math.MaxInt32 + 1} {
		_, err = reader.ListLastGames([]uint{17, id})
		require.Error(t, err)
	}
}

// TestPlayerReport проверяет данные отчёта, включая игры без источника и игроков без матчей.
func TestPlayerReport(t *testing.T) {
	suite.Run(t, new(reportSuite))
}

// SetupSuite создаёт таблицы отчёта один раз для всех проверок.
func (s *reportSuite) SetupSuite() {
	s.db = dbtest.Setup(s.T(), &players.PlayerModel{}, &players.DistinctPlayerModel{}, &players.GameTeamPlayerStatModel{},
		&teams.TeamModel{}, &leagues.LeagueModel{}, &tournaments.TournamentModel{}, &games.GameModel{}, &games.GameSource{})
}

// SetupTest открывает отдельную транзакцию для каждой проверки.
func (s *reportSuite) SetupTest() {
	s.tx = s.db.Begin()
	s.Require().NoError(s.tx.Error)
	s.repo = NewGormRepo(s.tx)
}

// TearDownTest отменяет данные отдельной проверки.
func (s *reportSuite) TearDownTest() {
	s.Require().NoError(s.tx.Rollback().Error)
}

// TestSnapshot проверяет исходные данные для поиска, порядок отметок и историю без повторов.
func (s *reportSuite) TestSnapshot() {
	day := time.Date(2001, 3, 7, 23, 55, 0, 0, time.UTC)
	rows := []players.PlayerModel{{Id: 17, FullName: "А. Коваль", BirthDate: day}, {Id: 42, FullName: "Андрей Коваль"}, {Id: 73, FullName: "Алексей Коваль"}}
	s.Require().NoError(s.tx.Create(&rows).Error)
	marks := []players.DistinctPlayerModel{{PlayerId1: 42, PlayerId2: 73}, {PlayerId1: 17, PlayerId2: 73}, {PlayerId1: 17, PlayerId2: 42}}
	s.Require().NoError(s.tx.Create(&marks).Error)
	s.Require().NoError(s.tx.Create(&[]teams.TeamModel{{Id: 1, Name: "А"}, {Id: 2, Name: "Б"}}).Error)
	s.Require().NoError(s.tx.Create(&[]players.GameTeamPlayerStatModel{
		{PlayerId: 17, TeamId: 1, GameId: 1}, {PlayerId: 17, TeamId: 1, GameId: 2}, {PlayerId: 17, TeamId: 2, GameId: 3}, {PlayerId: 42, TeamId: 1, GameId: 4},
	}).Error)
	err := s.repo.WithSnapshot(s.T().Context(), func(r ports.ReportReader) error {
		got, err := r.ListPlayers()
		s.Require().NoError(err)
		for i := range rows {
			rows[i].CreatedAt, rows[i].UpdatedAt = time.Time{}, time.Time{}
		}
		s.ElementsMatch(rows, got)
		distinct, err := r.ListDistinct()
		s.Require().NoError(err)
		s.Equal([]players.PlayerPair{{PlayerId1: 17, PlayerId2: 42}, {PlayerId1: 17, PlayerId2: 73}, {PlayerId1: 42, PlayerId2: 73}}, distinct)
		history, err := r.ListTeams()
		s.Require().NoError(err)
		s.ElementsMatch([]players.PlayerTeam{{PlayerId: 17, TeamId: 1, Name: "А"}, {PlayerId: 17, TeamId: 2, Name: "Б"}, {PlayerId: 42, TeamId: 1, Name: "А"}}, history)
		return nil
	})
	s.Require().NoError(err)
}

// TestLastGames проверяет выбор матча по расписанию, номеру игры и команды до присоединения источника.
func (s *reportSuite) TestLastGames() {
	at := time.Date(2024, 5, 4, 19, 0, 0, 0, time.UTC)
	s.Require().NoError(s.tx.Create(&[]leagues.LeagueModel{{Id: 1, Name: "Лига 1"}, {Id: 2, Name: "Лига 2"}}).Error)
	s.Require().NoError(s.tx.Create(&[]tournaments.TournamentModel{
		{Id: 1, LeagueId: 1, Name: "Первый", EndAt: &at}, {Id: 2, LeagueId: 2, Name: "Второй"},
		{Id: 3, LeagueId: 1, Name: "Удалён", DeletedAt: gorm.DeletedAt{Time: at, Valid: true}},
	}).Error)
	s.Require().NoError(s.tx.Create(&[]teams.TeamModel{{Id: 1, Name: "Север"}, {Id: 2, Name: "Юг"}, {Id: 3, Name: "Запад"}}).Error)
	s.Require().NoError(s.tx.Create(&[]games.GameModel{
		{Id: 10, TournamentId: 1, ScheduledAt: at}, {Id: 11, TournamentId: 2, ScheduledAt: at},
		{Id: 12, TournamentId: 1, ScheduledAt: at.Add(-time.Hour)}, {Id: 13, TournamentId: 3, ScheduledAt: at.Add(time.Hour)},
	}).Error)
	s.Require().NoError(s.tx.Create(&[]games.GameSource{
		{GameId: 10, TournamentId: 1, Scope: "API_NBA", ExternalId: "123"},
		{GameId: 12, TournamentId: 1, Scope: "ESPN_NBA", ExternalId: "007"},
	}).Error)
	s.Require().NoError(s.tx.Create(&[]players.GameTeamPlayerStatModel{
		{PlayerId: 17, TeamId: 1, GameId: 10, PlayedSeconds: 60}, {PlayerId: 42, TeamId: 2, GameId: 10},
		{PlayerId: 17, TeamId: 3, GameId: 11}, {PlayerId: 17, TeamId: 2, GameId: 11}, {PlayerId: 73, TeamId: 1, GameId: 11},
		{PlayerId: 17, TeamId: 1, GameId: 12}, {PlayerId: 42, TeamId: 1, GameId: 13}, {PlayerId: 88, TeamId: 2, GameId: 13},
	}).Error)
	err := s.repo.WithSnapshot(s.T().Context(), func(r ports.ReportReader) error {
		got, err := r.ListLastGames([]uint{17, 42, 73, 88, 99, 42})
		s.Require().NoError(err)
		s.Equal(map[uint]players.LastGame{
			17: {ScheduledAt: at, League: "Лига 2", Tournament: "Второй", Team: "Юг"},
			42: {ScheduledAt: at, League: "Лига 1", Tournament: "Первый", Team: "Юг", Scope: "API_NBA", ExternalId: "123"},
			73: {ScheduledAt: at, League: "Лига 2", Tournament: "Второй", Team: "Север"},
		}, got)
		return nil
	})
	s.Require().NoError(err)
}

// TestReadFailure проверяет отмену чтения и пропуск пустого запроса даже при недоступной таблице.
func (s *reportSuite) TestReadFailure() {
	failure := errors.New("stop")
	err := s.repo.WithSnapshot(s.T().Context(), func(ports.ReportReader) error { return failure })
	s.Require().ErrorIs(err, failure)
	s.Require().NoError(s.tx.Exec("DROP TABLE game_sources").Error)
	err = s.repo.WithSnapshot(s.T().Context(), func(r ports.ReportReader) error {
		empty, readErr := r.ListLastGames(nil)
		s.Require().NoError(readErr)
		s.Empty(empty)
		_, readErr = r.ListLastGames([]uint{17})
		s.Require().Error(readErr)
		return fmt.Errorf("games: %w", readErr)
	})
	s.Require().ErrorContains(err, "game_sources")
	ctx, cancel := context.WithCancel(s.T().Context())
	err = s.repo.WithSnapshot(ctx, func(r ports.ReportReader) error {
		cancel()
		_, readErr := r.ListPlayers()
		s.Require().Error(readErr)
		return fmt.Errorf("players: %w", readErr)
	})
	cancel()
	s.Require().ErrorIs(err, context.Canceled)
}

type reportSuite struct {
	suite.Suite
	db, tx *gorm.DB
	repo   Gorm
}
