package service

import (
	"IMP/app/internal/adapters/game_transaction"
	"IMP/app/internal/adapters/games_repo"
	"IMP/app/internal/adapters/players_repo"
	"IMP/app/internal/adapters/teams_repo"
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/players"
	"IMP/app/internal/core/teams"
	"IMP/app/internal/ports"
	"errors"
	"testing"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/require"
)

// TestSaveGameInvalid проверяет отказ до обращения к базе.
func TestSaveGameInvalid(t *testing.T) {
	service := NewPersistenceService(game_transaction.NewMockGameTransaction(gomock.NewController(t)))
	for name, change := range map[string]func(*games.GameStatEntity){
		"missing home": func(g *games.GameStatEntity) { g.HomeTeamStat.PlayerStats = nil },
		"missing away": func(g *games.GameStatEntity) { g.AwayTeamStat.PlayerStats = nil },
		"missing team": func(g *games.GameStatEntity) { g.HomeTeamStat.TeamModel.Id = 0 },
		"same team":    func(g *games.GameStatEntity) { g.HomeTeamStat.TeamModel = g.AwayTeamStat.TeamModel },
		"zero time":    func(g *games.GameStatEntity) { g.GameModel.ScheduledAt = time.Time{} },
		"missing ID":   func(g *games.GameStatEntity) { g.ExternalGameId = "0" },
		"bad player":   func(g *games.GameStatEntity) { g.HomeTeamStat.PlayerStats[0].PlayerExternalId = "abc" },
		"same player":  func(g *games.GameStatEntity) { g.HomeTeamStat.PlayerStats[0].PlayerExternalId = "1" },
	} {
		t.Run(name, func(t *testing.T) {
			g := saveInput()
			change(&g)
			created, err := service.SaveGame(g, testSource(t, "API_NBA"))
			require.Error(t, err)
			require.False(t, created)
		})
	}
}

// TestSaveGameRollback проверяет результат вставки, повторы и ошибки вплоть до фиксации.
func TestSaveGameRollback(t *testing.T) {
	for _, stage := range []string{"success", "source", "last player", "commit", "repeat", "conflict", "read"} {
		t.Run(stage, func(t *testing.T) {
			g := saveInput()
			failure := errors.New("test error")
			m := newSaveMocks(t, 1, stage == "commit")
			saved := g.GameModel
			saved.Id = 7
			switch stage {
			case "repeat", "conflict", "read":
				m.games.EXPECT().CreateIfAbsent(g.GameModel).Return(games.GameModel{}, false, nil)
				var readErr error
				var id games.GameIdentity
				if stage == "read" {
					readErr = failure
				}
				if stage == "conflict" {
					id.HomeTeamId = 99
				}
				m.games.EXPECT().GetIdentity(g.GameModel).Return(id, readErr)
			case "source":
				m.games.EXPECT().CreateIfAbsent(g.GameModel).Return(saved, true, nil)
				m.games.EXPECT().CreateSource(games.GameSource{GameId: 7, TournamentId: 3, Scope: "API_NBA", ExternalId: "4"}).Return(ports.ErrSourceConflict)
			default:
				m.expectInsert(g, 7, 1)
				expectNewPlayers(m.players, g, true)
				var statErr error
				if stage == "last player" {
					statErr = failure
				}
				gomock.InOrder(
					m.players.EXPECT().CreateStat(players.GameTeamPlayerStatModel{GameId: 7, TeamId: 2, PlayerId: 8}),
					m.players.EXPECT().CreateStat(players.GameTeamPlayerStatModel{GameId: 7, TeamId: 1, PlayerId: 9}).Return(statErr))
			}
			created, err := m.service.SaveGame(g, testSource(t, "API_NBA"))
			require.Equal(t, stage == "success", created)
			require.Equal(t, stage != "success" && stage != "repeat", err != nil)
			require.Equal(t, saveInput(), g)
		})
	}
}

// TestSaveGameRace проверяет повтор с новыми номерами и ограничение в две попытки.
func TestSaveGameRace(t *testing.T) {
	for _, again := range []bool{false, true} {
		g := saveInput()
		m := newSaveMocks(t, 2, false)
		m.expectInsert(g, 7, 1)
		expectNewPlayers(m.players, g, false)
		m.expectInsert(g, 12, 1)
		if again {
			expectNewPlayers(m.players, g, false)
		} else {
			locked := []players.PlayerModel{{Id: 31}, {Id: 32}}
			gomock.InOrder(
				m.players.EXPECT().ListByExternalIds("API_NBA", []string{"2", "1"}).Return(map[string]players.PlayerModel{"1": locked[1], "2": locked[0]}, nil),
				m.players.EXPECT().LockByIds([]uint{31, 32}).Return(locked, nil),
				m.players.EXPECT().ListLinks([]uint{31, 32}).Return([]players.PlayerExternalIdModel{{PlayerId: 32, Scope: "API_NBA", ExternalId: "1"}, {PlayerId: 31, Scope: "API_NBA", ExternalId: "2"}}, nil),
				m.players.EXPECT().CreateStat(players.GameTeamPlayerStatModel{GameId: 12, TeamId: 2, PlayerId: 32}),
				m.players.EXPECT().CreateStat(players.GameTeamPlayerStatModel{GameId: 12, TeamId: 1, PlayerId: 31}))
		}
		created, err := m.service.SaveGame(g, testSource(t, "API_NBA"))
		require.Equal(t, !again, created)
		require.Equal(t, again, errors.Is(err, errPlayerRace))
		require.Equal(t, saveInput(), g)
	}
}

// TestSaveGameConcurrentInsert проверяет, что после отката повтор видит уже записанный матч.
func TestSaveGameConcurrentInsert(t *testing.T) {
	g := saveInput()
	m := newSaveMocks(t, 2, false)
	m.expectInsert(g, 7, 1)
	expectNewPlayers(m.players, g, false)
	m.games.EXPECT().CreateIfAbsent(g.GameModel).Return(games.GameModel{}, false, nil)
	m.games.EXPECT().GetIdentity(g.GameModel).Return(games.GameIdentity{HomeTeamId: 1, AwayTeamId: 2, Scope: "API_NBA", ExternalId: "4"}, nil)

	created, err := m.service.SaveGame(g, testSource(t, "API_NBA"))
	require.NoError(t, err)
	require.False(t, created)
}

type saveMocks struct {
	games   *games_repo.MockGamesRepo
	teams   *teams_repo.MockTeamsRepo
	players *players_repo.MockPlayersRepo
	service *PersistenceService
}

func newSaveMocks(t *testing.T, attempts int, commitErr bool) *saveMocks {
	ctrl := gomock.NewController(t)
	tx := game_transaction.NewMockGameTransaction(ctrl)
	m := &saveMocks{games_repo.NewMockGamesRepo(ctrl), teams_repo.NewMockTeamsRepo(ctrl), players_repo.NewMockPlayersRepo(ctrl), NewPersistenceService(tx)}
	tx.EXPECT().Within(gomock.Any()).DoAndReturn(func(fn func(ports.GamesRepo, ports.TeamsRepo, ports.PlayersRepo) error) error {
		err := fn(m.games, m.teams, m.players)
		if err == nil && commitErr {
			return errors.New("commit failed")
		}
		return err
	}).Times(attempts)
	return m
}

func (m *saveMocks) expectInsert(g games.GameStatEntity, id uint, n int) {
	saved := g.GameModel
	saved.Id = id
	gomock.InOrder(
		m.games.EXPECT().CreateIfAbsent(g.GameModel).Return(saved, true, nil).Times(n),
		m.games.EXPECT().CreateSource(games.GameSource{GameId: id, TournamentId: 3, Scope: "API_NBA", ExternalId: "4"}).Times(n),
		m.teams.EXPECT().CreateStats(teams.GameTeamStatModel{GameId: id, TeamId: 1, IsHome: true}).Times(n),
		m.teams.EXPECT().CreateStats(teams.GameTeamStatModel{GameId: id, TeamId: 2}).Times(n))
}

func expectNewPlayers(repo *players_repo.MockPlayersRepo, game games.GameStatEntity, created bool) {
	home, away := game.HomeTeamStat.PlayerStats[0], game.AwayTeamStat.PlayerStats[0]
	gomock.InOrder(
		repo.EXPECT().ListByExternalIds("API_NBA", []string{home.PlayerExternalId, away.PlayerExternalId}),
		repo.EXPECT().ListByNameAndDay(home.PlayerModel.FullName, time.Time{}),
		repo.EXPECT().ListByNameAndDay(away.PlayerModel.FullName, time.Time{}),
		repo.EXPECT().CreateIfAbsent(players.PlayerModel{FullName: "Aaron"}).Return(players.PlayerModel{Id: 8}, true, nil),
		repo.EXPECT().CreateIfAbsent(players.PlayerModel{FullName: "Zed"}).Return(players.PlayerModel{Id: 9}, true, nil),
		repo.EXPECT().LinkIfAbsent("API_NBA", "1", uint(8)).Return(true, nil),
		repo.EXPECT().LinkIfAbsent("API_NBA", "2", uint(9)).Return(created, nil))
}

func saveInput() games.GameStatEntity {
	g := games.GameStatEntity{Periods: 4, GameModel: games.GameModel{TournamentId: 3, ScheduledAt: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}, ExternalGameId: "4"}
	g.AssignTeams(teams.TeamModel{Id: 1, Alias: "A", Name: "Home"}, teams.TeamModel{Id: 2, Alias: "B", Name: "Away"})
	g.HomeTeamStat.PlayerStats = []players.PlayerStatisticEntity{{PlayerModel: players.PlayerModel{FullName: "Zed"}, PlayerExternalId: "2"}}
	g.AwayTeamStat.PlayerStats = []players.PlayerStatisticEntity{{PlayerModel: players.PlayerModel{FullName: "Aaron"}, PlayerExternalId: "1"}}
	return g
}
