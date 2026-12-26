package service

import (
	"IMP/app/internal/core/players"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestPlayerResolution проверяет тёзок, отсутствие номера и разрешённые даты по каждой привязке.
func TestPlayerResolution(t *testing.T) {
	day := time.Date(1999, 3, 7, 0, 0, 0, 0, time.UTC)
	other := day.AddDate(0, 0, 1)
	known := players.PlayerModel{Id: 42, FullName: "Zed", BirthDate: day.Add(time.Hour)}
	for _, tc := range []struct {
		name      string
		id        string
		day       time.Time
		matches   []players.PlayerModel
		linked    bool
		confirmed *time.Time
		conflict  bool
	}{
		{"known day without ID", "", day, []players.PlayerModel{known}, false, nil, false},
		{"no data", "0", time.Time{}, nil, false, nil, true},
		{"two namesakes", "2", day, []players.PlayerModel{known, {Id: 43}}, false, nil, true},
		{"unknown date taken", "2", time.Time{}, []players.PlayerModel{{Id: 42, FullName: "Zed"}}, false, nil, true},
		{"other number", "2", day, []players.PlayerModel{known}, false, nil, true},
		{"date conflict", "2", other, nil, true, nil, true},
		{"confirmed", "2", other, nil, true, &other, false},
		{"different spelling", "2", day, nil, true, nil, false},
		{"missing date", "2", time.Time{}, nil, true, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newSaveMocks(t, 1, false)
			g := saveInput()
			p := &g.HomeTeamStat.PlayerStats[0]
			p.PlayerExternalId = tc.id
			p.PlayerModel.BirthDate = tc.day
			m.expectInsert(g, 7, 1)
			owners := map[string]players.PlayerModel{"1": {Id: 77}}
			links := []players.PlayerExternalIdModel{{PlayerId: 77, Scope: "API_NBA", ExternalId: "1"}, {PlayerId: 42, Scope: "API_NBA", ExternalId: "3", ConfirmedSourceBirthDate: &other}}
			ids := []string{"1"}
			if tc.id == "2" {
				ids = []string{"2", "1"}
			}
			if tc.linked {
				p.PlayerModel.FullName = "Z."
				owners["2"] = known
				links = append(links, players.PlayerExternalIdModel{PlayerId: 42, Scope: "API_NBA", ExternalId: "2", ConfirmedSourceBirthDate: tc.confirmed})
			} else if tc.id != "0" {
				m.players.EXPECT().ListByNameAndDay("Zed", tc.day).Return(tc.matches, nil)
			}
			m.players.EXPECT().ListByExternalIds("API_NBA", ids).Return(owners, nil)
			if tc.linked || len(tc.matches) == 1 {
				player := known
				if !tc.linked {
					player = tc.matches[0]
				}
				m.players.EXPECT().LockByIds([]uint{42, 77}).Return([]players.PlayerModel{player, {Id: 77}}, nil)
				m.players.EXPECT().ListLinks([]uint{42, 77}).Return(links, nil)
			}
			if !tc.conflict {
				m.players.EXPECT().CreateStat(players.GameTeamPlayerStatModel{GameId: 7, TeamId: 1, PlayerId: 42})
				m.players.EXPECT().CreateStat(players.GameTeamPlayerStatModel{GameId: 7, TeamId: 2, PlayerId: 77})
			}
			created, err := m.service.SaveGame(g, "API_NBA")
			if tc.conflict {
				var conflict *AmbiguousPlayerError
				require.ErrorAs(t, err, &conflict)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, !tc.conflict, created)
		})
	}
}

// TestNewNamesakes проверяет оба спорных номера и отсутствие временных ID.
func TestNewNamesakes(t *testing.T) {
	g := saveInput()
	g.AwayTeamStat.PlayerStats[0].PlayerModel.FullName = "Zed"
	m := newSaveMocks(t, 1, false)
	m.expectInsert(g, 7, 1)
	m.players.EXPECT().ListByExternalIds("API_NBA", []string{"2", "1"})
	m.players.EXPECT().ListByNameAndDay("Zed", time.Time{}).Times(2)
	_, err := m.service.SaveGame(g, "API_NBA")
	var conflict *AmbiguousPlayerError
	require.ErrorAs(t, err, &conflict)
	require.Empty(t, conflict.PlayerIDs)
	require.ElementsMatch(t, []string{"1", "2"}, conflict.ExternalIDs)
}
