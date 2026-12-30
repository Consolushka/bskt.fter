package stats_provider

import (
	"IMP/app/internal/infra/calendar"
	"IMP/app/internal/ports"

	"IMP/app/internal/core/games"
	"IMP/app/internal/infra/api_basketball"
	"errors"
	"testing"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestApiBasketballStatsProviderAdapter_GetGamesStatsByPeriod(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockClient := api_basketball.NewMockClientInterface(ctrl)
	adapter := NewApiBasketballStatsProviderAdapter(mockClient, 12, ports.PollOptions{})

	from := time.Date(2026, 4, 12, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 4, 12, 23, 59, 59, 0, time.UTC)

	mockClient.EXPECT().
		Games(0, "2026-04-12", "", "", "", "").
		Return(api_basketball.GamesResponse{
			Response: []api_basketball.GameEntity{
				{
					Id:   454569,
					Date: calendar.GameTime(from),
					Status: api_basketball.Status{
						Short: "FT",
					},
					League: api_basketball.League{
						Id: 12,
					},
					Teams: api_basketball.Teams{
						Home: api_basketball.Team{Id: 687, Name: "Maccabi"},
						Away: api_basketball.Team{Id: 682, Name: "Hapoel"},
					},
					Scores: api_basketball.Scores{
						Home: api_basketball.ScoreDetails{Total: 88},
						Away: api_basketball.ScoreDetails{Total: 99},
					},
				},
				{
					Id: 454570, Date: calendar.GameTime(from), League: api_basketball.League{Id: 12},
					Status: api_basketball.Status{Short: "AOT"},
					Teams: api_basketball.Teams{
						Home: api_basketball.Team{Id: 683},
						Away: api_basketball.Team{Id: 684},
					},
				},
				{
					Id: 111, // Wrong league
					League: api_basketball.League{
						Id: 999,
					},
				},
			},
		}, nil)

	result, err := adapter.GetGamesStatsByPeriod(from, to)

	require.NoError(t, err)
	require.Len(t, result, 2)
	assert.Equal(t, "454569", result[0].ExternalGameId)
	assert.Equal(t, 5, result[1].Periods)
}

func TestApiBasketballStatsProviderAdapter_EnrichGameStats(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockClient := api_basketball.NewMockClientInterface(ctrl)
	adapter := NewApiBasketballStatsProviderAdapter(mockClient, 12, ports.PollOptions{})

	game := games.GameStatEntity{
		ExternalGameId:     "454569",
		HomeTeamExternalId: 687,
		AwayTeamExternalId: 682,
	}

	mockClient.EXPECT().
		PlayersStatistics(454569, 0, 0).
		Return(api_basketball.PlayerStatsResponse{
			Response: []api_basketball.PlayerStatsEntity{
				{
					Game: api_basketball.GameRef{Id: 454569}, Player: api_basketball.PlayerRef{Id: 3534, Name: "Hoard Jaylen"},
					Team:    api_basketball.TeamRef{Id: 687},
					Points:  12,
					Minutes: "30:00",
				},
			},
		}, nil)

	result, err := adapter.EnrichGameStats(game)

	require.NoError(t, err)
	require.Len(t, result.HomeTeamStat.PlayerStats, 1)
	assert.Equal(t, "Hoard Jaylen", result.HomeTeamStat.PlayerStats[0].PlayerModel.FullName)
}

func TestApiBasketballStatsProviderAdapter_GetPlayerBio(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockClient := api_basketball.NewMockClientInterface(ctrl)
	adapter := NewApiBasketballStatsProviderAdapter(mockClient, 12, ports.PollOptions{})

	mockClient.EXPECT().
		PlayerInfo(3534).
		Return(api_basketball.PlayerInfoResponse{
			Response: []api_basketball.PlayerInfoEntity{
				{
					Id:   3534,
					Name: "Hoard Jaylen",
				},
			},
		}, nil)

	result, err := adapter.GetPlayerBio("3534")

	require.NoError(t, err)
	assert.Equal(t, "Hoard Jaylen", result.FullName)
}

func TestApiBasketballStatsProviderAdapter_GetTournamentPeriod(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockClient := api_basketball.NewMockClientInterface(ctrl)
	adapter := NewApiBasketballStatsProviderAdapter(mockClient, 120, ports.PollOptions{})

	t.Run("returns season period from leagues endpoint", func(t *testing.T) {
		mockClient.EXPECT().
			Leagues(120).
			Return(api_basketball.LeaguesResponse{
				Response: []api_basketball.LeagueInfoEntity{
					{
						Id:   120,
						Name: "Euroleague",
						Seasons: []api_basketball.SeasonEntity{
							{Season: "2025", Start: "2025-09-30", End: "2026-05-24"},
						},
					},
				},
			}, nil)

		start, end, err := adapter.GetTournamentPeriod("2025")

		require.NoError(t, err)
		assert.Equal(t, time.Date(2025, 9, 30, 0, 0, 0, 0, time.UTC), start)
		assert.Equal(t, time.Date(2026, 5, 24, 0, 0, 0, 0, time.UTC), end)
	})

	t.Run("propagates client error", func(t *testing.T) {
		mockClient.EXPECT().
			Leagues(120).
			Return(api_basketball.LeaguesResponse{}, errors.New("api error"))

		_, _, err := adapter.GetTournamentPeriod("2025")
		require.Error(t, err)
	})
}

// TestBasketballFinalCopy проверяет отбор завершённых игр и конфликт овертайма в обоих порядках.
func TestBasketballFinalCopy(t *testing.T) {
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	game := api_basketball.GameEntity{
		Id: 1, Date: calendar.GameTime(day), League: api_basketball.League{Id: 12},
		Teams: api_basketball.Teams{Home: api_basketball.Team{Id: 1}, Away: api_basketball.Team{Id: 2}},
	}
	for _, tc := range []struct {
		first, second string
		wantPeriods   int
	}{
		{"NS", "FT", 4}, {"FT", "NS", 4},
		{"NS", "AOT", 5}, {"AOT", "NS", 5},
		{"FT", "AOT", 0}, {"AOT", "FT", 0},
	} {
		t.Run(tc.first+"_"+tc.second, func(t *testing.T) {
			client := api_basketball.NewMockClientInterface(gomock.NewController(t))
			var warnings []string
			adapter := NewApiBasketballStatsProviderAdapter(client, 12, ports.PollOptions{
				OnSkippedGame: func(scope string, skipped games.GameStatEntity, reason string) {
					warnings = append(warnings, scope+" "+skipped.ExternalGameId+" "+reason)
				},
			})
			rows := []api_basketball.GameEntity{game, game}
			rows[0].Status.Short, rows[1].Status.Short = tc.first, tc.second
			client.EXPECT().Games(0, "2026-01-01", "", "", "", "").Return(api_basketball.GamesResponse{Response: rows}, nil)
			result, err := adapter.GetGamesStatsByPeriod(day, day)
			require.NoError(t, err)
			if tc.wantPeriods == 0 {
				assert.Empty(t, result)
				assert.Equal(t, []string{"API_BASKETBALL 1 conflicting calendar entries"}, warnings)
				return
			}
			assert.Empty(t, warnings)
			require.Len(t, result, 1)
			assert.Equal(t, tc.wantPeriods, result[0].Periods)
		})
	}
}
