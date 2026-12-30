package games

import (
	"IMP/app/internal/core/players"
	"IMP/app/internal/core/teams"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestGameStatEntity_AssignTeams(t *testing.T) {
	homeStats := teams.GameTeamStatModel{Score: 81}
	awayStats := teams.GameTeamStatModel{Score: 77}
	homePlayers := []players.PlayerStatisticEntity{{PlayerExternalId: "1"}}
	awayPlayers := []players.PlayerStatisticEntity{{PlayerExternalId: "2"}}

	game := GameStatEntity{
		GameModel: GameModel{Title: "UNIT - BK \"Ta"},
		HomeTeamStat: teams.TeamStatEntity{
			TeamModel:         teams.TeamModel{Name: "UNICS"},
			GameTeamStatModel: homeStats,
			PlayerStats:       homePlayers,
		},
		AwayTeamStat: teams.TeamStatEntity{
			TeamModel:         teams.TeamModel{Name: "BK \"Tambov\""},
			GameTeamStatModel: awayStats,
			PlayerStats:       awayPlayers,
		},
	}
	home := teams.TeamModel{Id: 1, Alias: "UNIT"}
	away := teams.TeamModel{Id: 2, Alias: "TAMBOV"}

	game.AssignTeams(home, away)

	assert.Equal(t, "UNIT - TAMBOV", game.GameModel.Title)
	assert.Equal(t, home, game.HomeTeamStat.TeamModel)
	assert.Equal(t, away, game.AwayTeamStat.TeamModel)
	assert.Equal(t, homeStats, game.HomeTeamStat.GameTeamStatModel)
	assert.Equal(t, awayStats, game.AwayTeamStat.GameTeamStatModel)
	assert.Equal(t, homePlayers, game.HomeTeamStat.PlayerStats)
	assert.Equal(t, awayPlayers, game.AwayTeamStat.PlayerStats)
}

// TestGameStatEntity_HasValidExternalTeamIDs проверяет допустимые номера обеих сторон.
func TestGameStatEntity_HasValidExternalTeamIDs(t *testing.T) {
	for _, tc := range []struct {
		name       string
		home, away int
		valid      bool
	}{
		{"distinct positive IDs", 1, 2, true},
		{"same IDs", 1, 1, false},
		{"zero home ID", 0, 2, false},
		{"zero away ID", 1, 0, false},
		{"negative home ID", -1, 2, false},
		{"negative away ID", 1, -2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			game := GameStatEntity{HomeTeamExternalId: tc.home, AwayTeamExternalId: tc.away}
			assert.Equal(t, tc.valid, game.HasValidExternalTeamIDs())
		})
	}
}

// TestGameIdentity проверяет доступные стороны и номера игр при смене источника.
func TestGameIdentity(t *testing.T) {
	game := GameStatEntity{ExternalGameId: "5"}
	game.AssignTeams(teams.TeamModel{Id: 1}, teams.TeamModel{Id: 2})
	for _, tc := range []struct {
		name     string
		stored   GameIdentity
		conflict bool
	}{
		{"missing side", GameIdentity{HomeTeamId: 1}, false},
		{"different scope", GameIdentity{HomeTeamId: 1, AwayTeamId: 2, Scope: "API_NBA", ExternalId: "7"}, false},
		{"different number", GameIdentity{Scope: "ESPN_NBA", ExternalId: "7"}, true},
		{"swapped", GameIdentity{HomeTeamId: 2, AwayTeamId: 1}, true},
		{"different away", GameIdentity{AwayTeamId: 3}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.stored.Check(game, "ESPN_NBA")
			assert.Equal(t, tc.conflict, err != nil)
		})
	}
}
