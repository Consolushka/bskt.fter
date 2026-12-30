package stats_provider

import (
	"IMP/app/internal/core/games"
	"IMP/app/internal/infra/infobasket"
	"IMP/app/internal/ports"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInfobasketStatsProviderAdapter_GetPlayerBio(t *testing.T) {
	adapter := InfobasketStatsProviderAdapter{}
	bio, err := adapter.GetPlayerBio("any-id")

	require.NoError(t, err)
	assert.Empty(t, bio.FullName)
}

func TestInfobasketStatsProviderAdapter_GetGamesStatsByPeriod(t *testing.T) {
	compId := 123
	from := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 2, 28, 23, 59, 59, 0, time.UTC)

	t.Run("successfully fetches games in period", func(t *testing.T) {
		_ = os.RemoveAll("tmp/cache/")
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		mockClient := infobasket.NewMockClientInterface(ctrl)
		adapter := NewInfobasketStatsProviderAdapter(mockClient, compId, "reg")

		schedule := []infobasket.GameScheduleDto{
			{GameID: 1, GameDate: "10.02.2026", GameTime: "18:00", GameTimeMsk: "18:00"}, // In period
			{GameID: 4, GameDate: "10.02.2026", GameTime: "18:00", GameTimeMsk: "18:00"},
			{GameID: 2, GameDate: "05.03.2026", GameTime: "19:00", GameTimeMsk: "19:00"}, // Out of period
			{GameID: 3, GameDate: "15.02.2026", GameTime: "--:--", GameTimeMsk: "--:--"}, // Not scheduled
		}

		mockClient.EXPECT().ScheduledGames(compId).Return(schedule, nil)
		box := infobasket.GameBoxScoreResponse{
			MaxPeriod:   5,
			GameStatus:  1, // Finished
			GameDate:    "10.02.2026",
			GameTimeMsk: "18.00",
			GameTeams: []infobasket.TeamBoxScoreDto{
				{
					TeamID: 2650,
					Score:  80,
					TeamName: infobasket.TeamNameBoxScoreDto{
						CompTeamAbcNameEn: "LAL",
						CompTeamNameEn:    "Lakers",
					},
				},
				{
					TeamID: 1390,
					Score:  75,
					TeamName: infobasket.TeamNameBoxScoreDto{
						CompTeamAbcNameEn: "BOS",
						CompTeamNameEn:    "Celtics",
					},
				},
			},
		}
		mockClient.EXPECT().BoxScore("1").Return(box, nil)
		mockClient.EXPECT().BoxScore("4").Return(box, nil)

		games, err := adapter.GetGamesStatsByPeriod(from, to)

		require.NoError(t, err)
		require.Len(t, games, 2)
		assert.Equal(t, "1", games[0].ExternalGameId)
		assert.Equal(t, "4", games[1].ExternalGameId)
		assert.Equal(t, 5, games[0].Periods)
		assert.Equal(t, 2650, games[0].HomeTeamExternalId)
		assert.Equal(t, 1390, games[0].AwayTeamExternalId)
	})

	t.Run("returns error when schedule loading fails", func(t *testing.T) {
		_ = os.RemoveAll("tmp/cache/")
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		mockClient := infobasket.NewMockClientInterface(ctrl)
		adapter := NewInfobasketStatsProviderAdapter(mockClient, compId, "reg")

		mockClient.EXPECT().ScheduledGames(compId).Return(nil, errors.New("network error"))

		games, err := adapter.GetGamesStatsByPeriod(from, to)

		require.Error(t, err)
		assert.Nil(t, games)
	})

	t.Run("skips game when BoxScore fails", func(t *testing.T) {
		_ = os.RemoveAll("tmp/cache/")
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		mockClient := infobasket.NewMockClientInterface(ctrl)
		adapter := NewInfobasketStatsProviderAdapter(mockClient, compId, "reg")

		schedule := []infobasket.GameScheduleDto{
			{GameID: 1, GameDate: "10.02.2026", GameTime: "18:00", GameTimeMsk: "18:00"},
		}

		mockClient.EXPECT().ScheduledGames(compId).Return(schedule, nil)
		mockClient.EXPECT().BoxScore("1").Return(infobasket.GameBoxScoreResponse{}, errors.New("box score error"))

		games, err := adapter.GetGamesStatsByPeriod(from, to)

		require.NoError(t, err)
		assert.Empty(t, games)
	})

	t.Run("skips game when not finished", func(t *testing.T) {
		_ = os.RemoveAll("tmp/cache/")
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		mockClient := infobasket.NewMockClientInterface(ctrl)
		adapter := NewInfobasketStatsProviderAdapter(mockClient, compId, "reg")

		schedule := []infobasket.GameScheduleDto{
			{GameID: 1, GameDate: "10.02.2026", GameTime: "18:00", GameTimeMsk: "18:00"},
		}

		mockClient.EXPECT().ScheduledGames(compId).Return(schedule, nil)
		mockClient.EXPECT().BoxScore("1").Return(infobasket.GameBoxScoreResponse{
			GameStatus: 0, // Scheduled/Live, but not finished
		}, nil)

		games, err := adapter.GetGamesStatsByPeriod(from, to)

		require.NoError(t, err)
		assert.Empty(t, games)
	})

	t.Run("skips game when schedule date is invalid", func(t *testing.T) {
		_ = os.RemoveAll("tmp/cache/")
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		mockClient := infobasket.NewMockClientInterface(ctrl)
		adapter := NewInfobasketStatsProviderAdapter(mockClient, compId, "reg")

		schedule := []infobasket.GameScheduleDto{
			{GameID: 1, GameDate: "invalid-date", GameTime: "18:00"},
		}

		mockClient.EXPECT().ScheduledGames(compId).Return(schedule, nil)

		games, err := adapter.GetGamesStatsByPeriod(from, to)

		require.NoError(t, err)
		assert.Empty(t, games)
	})

	t.Run("skips game when transformation fails", func(t *testing.T) {
		_ = os.RemoveAll("tmp/cache/")
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		mockClient := infobasket.NewMockClientInterface(ctrl)
		adapter := NewInfobasketStatsProviderAdapter(mockClient, compId, "reg")

		schedule := []infobasket.GameScheduleDto{
			{GameID: 1, GameDate: "10.02.2026", GameTime: "18:00", GameTimeMsk: "18:00"},
		}

		mockClient.EXPECT().ScheduledGames(compId).Return(schedule, nil)
		// Provide response with no teams to trigger transformation error
		mockClient.EXPECT().BoxScore("1").Return(infobasket.GameBoxScoreResponse{
			GameStatus:  1,
			GameDate:    "10.02.2026",
			GameTimeMsk: "18.00",
			GameTeams:   nil,
		}, nil)

		games, err := adapter.GetGamesStatsByPeriod(from, to)

		require.NoError(t, err)
		assert.Empty(t, games)
	})
}

func TestInfobasketStatsProviderAdapter_EnrichGameStats(t *testing.T) {
	adapter := InfobasketStatsProviderAdapter{}
	game := games.GameStatEntity{GameModel: games.GameModel{Title: "LAL - BOS"}}

	enriched, err := adapter.EnrichGameStats(game)

	require.NoError(t, err)
	assert.Equal(t, game, enriched)
}

func TestInfobasketStatsProviderAdapter_TeamIdScope(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mockClient := infobasket.NewMockClientInterface(ctrl)

	assert.Equal(t, "INFOBASKET:reg", NewInfobasketStatsProviderAdapter(mockClient, 1, "reg").TeamIdScope())

	var provider ports.StatsProvider = NewInfobasketStatsProviderAdapter(mockClient, 1, "reg")
	scoped, ok := provider.(ports.TeamIdScopeProvider)
	require.True(t, ok)
	assert.Equal(t, "INFOBASKET:reg", scoped.TeamIdScope())
}
