package api_nba

import (
	"IMP/app/internal/adapters/stats_provider/calendar"
	"IMP/app/internal/ports"
	"encoding/json"
	"os"

	"IMP/app/internal/core/games"
	"IMP/app/internal/core/players"
	"errors"
	"testing"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestApiNbaStatsProviderAdapter_GetPlayerBio(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockClient := NewMockClientInterface(ctrl)
	adapter := NewAdapter(mockClient, NewEndpoints(), NewEntityTransformer(), ports.PollOptions{})

	t.Run("successfully fetches player bio", func(t *testing.T) {
		playerId := "123"
		mockClient.EXPECT().
			PlayerInfo(123, "", 0, 0, "", "").
			Return(PlayersResponse{
				Response: []PlayerEntity{
					{
						Id: 123, Firstname: "John",
						Lastname: "Doe",
						Birth:    PlayerBirthEntity{Date: "1990-01-01"},
					},
				},
			}, nil)

		expectedBio := players.PlayerBioEntity{
			FullName:  "John Doe",
			BirthDate: time.Date(1990, 1, 1, 0, 0, 0, 0, time.UTC),
		}

		bio, err := adapter.GetPlayerBio(playerId)

		require.NoError(t, err)
		assert.Equal(t, expectedBio, bio)
	})

	t.Run("returns error when id is not a number", func(t *testing.T) {
		_, err := adapter.GetPlayerBio("invalid")
		assert.ErrorContains(t, err, "invalid numeric ID")
	})

	t.Run("returns error when PlayerInfo API call fails", func(t *testing.T) {
		mockClient.EXPECT().
			PlayerInfo(123, "", 0, 0, "", "").
			Return(PlayersResponse{}, errors.New("network error"))

		_, err := adapter.GetPlayerBio("123")
		require.ErrorContains(t, err, "playerInfo")
		assert.ErrorContains(t, err, "network error")
	})

	t.Run("returns error when API response is empty", func(t *testing.T) {
		mockClient.EXPECT().
			PlayerInfo(456, "", 0, 0, "", "").
			Return(PlayersResponse{Response: []PlayerEntity{}}, nil)

		_, err := adapter.GetPlayerBio("456")
		assert.EqualError(t, err, "missing requested player biography")
	})

	t.Run("returns error when birth date format is invalid", func(t *testing.T) {
		mockClient.EXPECT().
			PlayerInfo(789, "", 0, 0, "", "").
			Return(PlayersResponse{
				Response: []PlayerEntity{
					{
						Id: 789, Birth: PlayerBirthEntity{Date: "invalid-date"},
					},
				},
			}, nil)

		_, err := adapter.GetPlayerBio("789")
		assert.ErrorContains(t, err, "invalid birth date")
	})
}

func TestApiNbaStatsProviderAdapter_GetGamesStatsByPeriod(t *testing.T) {
	t.Run("successfully fetches games for a single day", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mockClient := NewMockClientInterface(ctrl)
		adapter := NewAdapter(mockClient, NewEndpoints(), NewEntityTransformer(), ports.PollOptions{})

		date := time.Date(2024, 2, 14, 0, 0, 0, 0, time.UTC)
		dateStr := "2024-02-14"

		mockClient.EXPECT().
			Games(0, dateStr, "", "", "", "").
			Return(GamesResponse{Results: 1,
				Response: []GameEntity{
					{
						Id:     1001,
						Status: GameStatusEntity{Short: 3},
						Teams: GameTeamsEntity{
							Home:     TeamEntity{Id: 1, Code: "LAL"},
							Visitors: TeamEntity{Id: 2, Code: "BOS"},
						},
						Date: GameDateEntity{Start: calendar.GameTime(date)},
					},
				},
			}, nil)

		games, err := adapter.GetGamesStatsByPeriod(date, date)

		require.NoError(t, err)
		assert.Len(t, games, 1)
		assert.Equal(t, "1001", games[0].ExternalGameId)
	})

	t.Run("successfully fetches games for a date range", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mockClient := NewMockClientInterface(ctrl)
		adapter := NewAdapter(mockClient, NewEndpoints(), NewEntityTransformer(), ports.PollOptions{})

		from := time.Date(2024, 2, 14, 0, 0, 0, 0, time.UTC)
		to := time.Date(2024, 2, 15, 0, 0, 0, 0, time.UTC)

		// Expected dates: 2024-02-14, 2024-02-15
		dates := []string{"2024-02-14", "2024-02-15"}
		for i, d := range dates {
			mockClient.EXPECT().
				Games(0, d, "", "", "", "").
				Return(GamesResponse{Results: 1,
					Response: []GameEntity{
						{Id: calendar.GameID(1000 + i), Date: GameDateEntity{Start: calendar.GameTime(from)}, Teams: GameTeamsEntity{Home: TeamEntity{Id: 1}, Visitors: TeamEntity{Id: 2}}, Status: GameStatusEntity{Short: 3}},
					},
				}, nil)
		}

		games, err := adapter.GetGamesStatsByPeriod(from, to)

		require.NoError(t, err)
		assert.Len(t, games, 2)
	})

	t.Run("deduplicates games by ID", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mockClient := NewMockClientInterface(ctrl)
		adapter := NewAdapter(mockClient, NewEndpoints(), NewEntityTransformer(), ports.PollOptions{})

		from := time.Date(2024, 2, 14, 0, 0, 0, 0, time.UTC)
		to := time.Date(2024, 2, 15, 0, 0, 0, 0, time.UTC)

		// Return same game for both dates
		game := GameEntity{Date: GameDateEntity{Start: calendar.GameTime(from)},
			Id:     1001,
			Status: GameStatusEntity{Short: 3},
			Teams: GameTeamsEntity{
				Home:     TeamEntity{Id: 1},
				Visitors: TeamEntity{Id: 2},
			},
		}

		mockClient.EXPECT().
			Games(0, "2024-02-14", "", "", "", "").
			Return(GamesResponse{Results: 1, Response: []GameEntity{game}}, nil)

		mockClient.EXPECT().
			Games(0, "2024-02-15", "", "", "", "").
			Return(GamesResponse{Results: 1, Response: []GameEntity{game}}, nil)

		games, err := adapter.GetGamesStatsByPeriod(from, to)

		require.NoError(t, err)
		assert.Len(t, games, 1, "Should deduplicate game with ID 1001")
	})

	t.Run("fails when one day is unavailable", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()
		mockClient := NewMockClientInterface(ctrl)
		adapter := NewAdapter(mockClient, NewEndpoints(), NewEntityTransformer(), ports.PollOptions{})

		date := time.Date(2024, 2, 14, 0, 0, 0, 0, time.UTC)
		unavailable := errors.New("api error")
		gomock.InOrder(
			mockClient.EXPECT().Games(0, "2024-02-14", "", "", "", "").Return(GamesResponse{Response: []GameEntity{}}, nil),
			mockClient.EXPECT().Games(0, "2024-02-15", "", "", "", "").Return(GamesResponse{}, unavailable),
		)
		games, err := adapter.GetGamesStatsByPeriod(date, date.AddDate(0, 0, 2))
		require.ErrorIs(t, err, unavailable)
		require.ErrorContains(t, err, "games for 2024-02-15")
		assert.Nil(t, games)
	})
}

func TestApiNbaStatsProviderAdapter_EnrichGameStats(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockClient := NewMockClientInterface(ctrl)
	adapter := NewAdapter(mockClient, NewEndpoints(), NewEntityTransformer(), ports.PollOptions{})

	t.Run("rejects missing game ID", func(t *testing.T) {
		inputGame := games.GameStatEntity{ExternalGameId: ""}
		_, err := adapter.EnrichGameStats(inputGame)
		require.Error(t, err)
	})

	t.Run("returns error when ExternalGameId is not a number", func(t *testing.T) {
		inputGame := games.GameStatEntity{ExternalGameId: "not-a-number"}
		_, err := adapter.EnrichGameStats(inputGame)
		assert.ErrorContains(t, err, "invalid numeric ID")
	})

	t.Run("successfully enriches game stats", func(t *testing.T) {
		game := games.GameStatEntity{
			ExternalGameId:     "1001",
			HomeTeamExternalId: 1,
			AwayTeamExternalId: 2,
		}

		mockClient.EXPECT().
			PlayersStatistics(0, 1001, 0, "").
			Return(PlayerStatisticResponse{
				Response: []PlayerStatisticEntity{
					{
						Game: struct {
							Id int `json:"id"`
						}{Id: 1001}, Player: PlayerStatisticsPlayerGeneralDataEntity{Id: 101, Firstname: "LeBron", Lastname: "James"},
						Team:      TeamEntity{Id: 1},
						Points:    30,
						Min:       "30:00",
						Fgp:       "50.0",
						PlusMinus: "10",
					},
				},
			}, nil)

		enriched, err := adapter.EnrichGameStats(game)

		require.NoError(t, err)
		assert.Len(t, enriched.HomeTeamStat.PlayerStats, 1)
		assert.Equal(t, "LeBron James", enriched.HomeTeamStat.PlayerStats[0].PlayerModel.FullName)
	})

	t.Run("returns error when MapPlayerStatistics fails", func(t *testing.T) {
		game := games.GameStatEntity{ExternalGameId: "1001"}

		mockClient.EXPECT().
			PlayersStatistics(0, 1001, 0, "").
			Return(PlayerStatisticResponse{
				Response: []PlayerStatisticEntity{
					{Min: "invalid-format"}, // Causes error in mapPlayerStatistic
				},
			}, nil)

		_, err := adapter.EnrichGameStats(game)
		assert.ErrorContains(t, err, "MapPlayerStatistics returned error")
	})

	t.Run("returns error when PlayersStatistics API call fails", func(t *testing.T) {
		game := games.GameStatEntity{ExternalGameId: "1001"}
		mockClient.EXPECT().
			PlayersStatistics(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			Return(PlayerStatisticResponse{}, errors.New("api error"))

		_, err := adapter.EnrichGameStats(game)
		assert.ErrorContains(t, err, "api error")
	})
}

// TestNBAResults проверяет счётчик до отбора завершённых игр и границу ограничения 48 часов.
func TestNBAResults(t *testing.T) {
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct{ n, total int }{{0, 0}, {1, 0}, {0, 2}, {2, 1}, {2, 2}} {
		client := NewMockClientInterface(gomock.NewController(t))
		adapter := NewAdapter(client, NewEndpoints(), NewEntityTransformer(), ports.PollOptions{})
		adapter.now = func() time.Time { return day.Add(48 * time.Hour) }
		client.EXPECT().Games(0, "2026-01-01", "", "", "", "").Return(GamesResponse{Results: tc.total, Response: make([]GameEntity, tc.n)}, nil)
		_, err := adapter.GetGamesStatsByPeriod(day, day.Add(time.Hour))
		require.Equal(t, tc.n == tc.total, err == nil)
	}
	for _, tc := range []struct {
		name     string
		response GamesResponse
	}{
		{name: "missing response"},
		{name: "provider errors", response: GamesResponse{Errors: []any{"secret"}, Response: []GameEntity{}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := NewMockClientInterface(gomock.NewController(t))
			adapter := NewAdapter(client, NewEndpoints(), NewEntityTransformer(), ports.PollOptions{})
			client.EXPECT().Games(0, "2026-01-01", "", "", "", "").Return(tc.response, nil)
			games, err := adapter.GetGamesStatsByPeriod(day, day)
			require.EqualError(t, err, "invalid games response for 2026-01-01")
			assert.Nil(t, games)
		})
	}
	var skipped []time.Time
	adapter := NewAdapter(NewMockClientInterface(gomock.NewController(t)), NewEndpoints(), NewEntityTransformer(), ports.PollOptions{OnSkippedDate: func(source ports.StatsSource, d time.Time, reason string) {
		require.Equal(t, "API_NBA", source.Scope())
		require.Equal(t, "48-hour limit", reason)
		skipped = append(skipped, d)
	}})
	adapter.now = func() time.Time { return day.Add(48*time.Hour + time.Second) }
	_, err := adapter.GetGamesStatsByPeriod(day, day.Add(time.Hour))
	require.NoError(t, err)
	require.Equal(t, []time.Time{day}, skipped)
	require.False(t, skipNBADate(day, day.Add(time.Hour), day.Add(49*time.Hour)))
}

// TestNBAProtocol проверяет исходные очки до сужения типа и полноту обеих сторон.
func TestNBAProtocol(t *testing.T) {
	for _, test := range []string{"valid", "zero", "max", "overflow", "negative", "missing", "wrong team", "wrong game", "API error", "short score"} {
		t.Run(test, func(t *testing.T) {
			response := loadFixture[PlayerStatisticResponse](t, "players_statistics.json")
			client := NewMockClientInterface(gomock.NewController(t))
			game := games.GameStatEntity{ExternalGameId: "391053", HomeTeamExternalId: 813, AwayTeamExternalId: 814}
			game.HomeTeamStat.GameTeamStatModel.Score = 80
			game.AwayTeamStat.GameTeamStatModel.Score = 75
			home := &response.Response[0]
			valid := false
			switch test {
			case "valid":
				valid = true
			case "zero":
				home.Points = 0
				game.HomeTeamStat.GameTeamStatModel.Score = 0
				valid = true
			case "max":
				home.Points = 255
				game.HomeTeamStat.GameTeamStatModel.Score = 255
				valid = true
			case "overflow":
				home.Points = 256
			case "negative":
				home.Points = -1
				extra := *home
				extra.Points = 81
				response.Response = append(response.Response, extra)
			case "missing":
				response.Response = response.Response[1:]
				valid = true
			case "wrong team":
				home.Team.Id = 99
			case "wrong game":
				home.Game.Id = 99
			case "API error":
				response.Errors = []any{"secret"}
			case "short score":
				home.Points = 54
			}
			client.EXPECT().PlayersStatistics(0, 391053, 0, "").Return(response, nil)
			adapter := NewAdapter(client, NewEndpoints(), NewEntityTransformer(), ports.PollOptions{})
			_, err := adapter.EnrichGameStats(game)
			require.Equal(t, valid, err == nil)
			if test == "short score" {
				require.ErrorContains(t, err, "home points: team 80, players 54")
			}
			if err != nil {
				require.NotContains(t, err.Error(), "secret")
			}
		})
	}
}

func loadFixture[T any](t *testing.T, name string) T {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	require.NoError(t, err)
	var result T
	require.NoError(t, json.Unmarshal(data, &result))
	return result
}
