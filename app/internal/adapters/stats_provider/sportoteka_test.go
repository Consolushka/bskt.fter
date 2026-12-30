package stats_provider

import (
	"IMP/app/internal/core/games"
	"IMP/app/internal/infra/sportoteka"
	"IMP/app/internal/ports"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/require"
)

// TestSportotekaCalendar проверяет полноту ответа до обращения к протоколам.
func TestSportotekaCalendar(t *testing.T) {
	for _, tc := range []struct {
		n, total int
		valid    bool
	}{{0, 0, true}, {1000, 1000, true}, {1000, 1001, false}, {15, 10, false}, {0, -1, false}, {0, -2, false}} {
		client := sportoteka.NewMockClientInterface(gomock.NewController(t))
		response := sportoteka.CalendarResponse{Status: "Ok", Items: make([]sportoteka.CalendarGameEntity, tc.n), TotalCount: &tc.total}
		if tc.total == -2 {
			response.TotalCount = nil
		}
		day := time.Date(2026, 6, 4, 0, 0, 0, 0, time.UTC)
		client.EXPECT().Calendar("tag", 2026, day, day).Return(response, nil)
		adapter := NewSportotekaStatsProvider(client, "tag", 2026, ports.PollOptions{})
		result, err := adapter.GetGamesStatsByPeriod(day, day)
		require.Empty(t, result)
		require.Equal(t, tc.valid, err == nil)
		if err != nil {
			require.ErrorContains(t, err, "cannot split a single day")
		}
	}
}

// TestSportotekaProtocol проверяет протокол и объединение завершённых копий при обоих порядках.
func TestSportotekaProtocol(t *testing.T) {
	for _, test := range []string{"valid", "live", "missing periods", "different periods", "conflicting copies", "incomplete copies", "different scores", "swapped scores", "swapped teams", "bad block", "missing stats", "mixed errors", "missing points", "unknown time", "coach", "unfinished", "request error", "status error", "missing ID", "wrong side", "missing birthday", "nil ID", "zero stats"} {
		t.Run(test, func(t *testing.T) {
			for _, reverse := range []bool{false, true} {
				client := sportoteka.NewMockClientInterface(gomock.NewController(t))
				response := providerFixture[sportoteka.CalendarResponse](t, "sportoteka/testdata/calendar.json")
				box := providerFixture[sportoteka.GameBoxScoreResponse](t, "sportoteka/testdata/boxscore.json")
				item := &response.Items[0]
				item.Team1.Name, item.Team2.Name = "Home", "Away"
				second := *item
				expected, requests, warnings := 0, 1, 1
				var requestErr error
				switch test {
				case "valid":
					expected, warnings = 1, 0
				case "live":
					item.Game.GameStatus = "Live"
					second.Game.GameStatus = "Live"
					requests, warnings = 0, 0
				case "missing periods":
					item.Game.Periods = nil
					second.Game.Periods = nil
					expected, warnings = 1, 0
				case "different periods":
					*box.Result.Game.Periods = 5
				case "conflicting copies":
					v := 5
					second.Game.Periods = &v
					requests = 0
				case "incomplete copies":
					item.Game.Periods = nil
					v := 5
					second.Game.Periods = &v
				case "different scores":
					v := 0
					second.Game.Score1 = &v
					requests = 0
				case "request error":
					requestErr = errors.New("secret body")
				case "missing ID":
					item.Game.Id = 0
					second.Game.GameStatus = "Live"
					requests = 0
				default:
					if changeSportProtocol(test, &box) {
						expected, warnings = 1, 0
					}
				}
				response.Items = append(response.Items, second)
				*response.TotalCount = 2
				if reverse {
					slices.Reverse(response.Items)
					slices.Reverse(box.Result.Teams)
				}
				day := time.Date(2026, 6, 4, 0, 0, 0, 0, time.UTC)
				client.EXPECT().Calendar("tag", 2026, day, day).Return(response, nil)
				client.EXPECT().BoxScore("1071200").Return(box, requestErr).Times(requests)
				var reasons []string
				adapter := NewSportotekaStatsProvider(client, "tag", 2026, ports.PollOptions{OnSkippedGame: func(scope string, g games.GameStatEntity, reason string) {
					require.Equal(t, "SPORTOTEKA", scope)
					require.NotContains(t, reason, "secret")
					if test == "missing stats" {

						require.Empty(t, g.HomeTeamStat.PlayerStats)
						require.Len(t, g.AwayTeamStat.PlayerStats, 1)
					}
					if test == "mixed errors" {

						require.NotNil(t, g.HomeTeamStat.PlayerStats)
						require.Empty(t, g.HomeTeamStat.PlayerStats)
						require.Nil(t, g.AwayTeamStat.PlayerStats)
					}
					reasons = append(reasons, reason)
				}})
				result, err := adapter.GetGamesStatsByPeriod(day, day)
				require.NoError(t, err)
				require.Len(t, reasons, warnings)
				require.Len(t, result, expected)
				if expected > 0 {
					game, enrichErr := adapter.EnrichGameStats(result[0])
					require.NoError(t, enrichErr)
					require.Equal(t, "1071200", game.ExternalGameId)
					require.Equal(t, 38116, game.HomeTeamExternalId)
					require.Equal(t, "Home", game.HomeTeamStat.TeamModel.Name)
					require.Len(t, game.HomeTeamStat.PlayerStats, 1)
					require.Len(t, game.AwayTeamStat.PlayerStats, 1)
					require.Equal(t, 47, game.HomeTeamStat.GameTeamStatModel.Score)
					if test == "nil ID" {
						require.Empty(t, game.HomeTeamStat.PlayerStats[0].PlayerExternalId)
					}
				}
			}
		})
	}
}

// TestSportotekaFullScore проверяет, что ошибка разбивки счёта не мешает загрузить другие матчи с тем же временем начала.
func TestSportotekaFullScore(t *testing.T) {
	client := sportoteka.NewMockClientInterface(gomock.NewController(t))
	response := providerFixture[sportoteka.CalendarResponse](t, "sportoteka/testdata/calendar.json")
	box := providerFixture[sportoteka.GameBoxScoreResponse](t, "sportoteka/testdata/boxscore.json")
	day := time.Date(2026, 6, 4, 0, 0, 0, 0, time.UTC)
	response.Items[0].Game.Periods = nil
	response.Items = append(response.Items, response.Items[0], response.Items[0])
	response.Items[1].Game.Id++
	response.Items[2].Game.Id += 2
	*response.TotalCount = len(response.Items)
	client.EXPECT().Calendar("tag", 2026, day, day).Return(response, nil)

	five, six := 5, 6
	box.Result.Game.FullScore = "10:10,10:10,10:10,10:10,7:30"
	client.EXPECT().BoxScore("1071200").Return(box, nil)
	box.Result.Game.Id++
	box.Result.Game.Periods = &five
	client.EXPECT().BoxScore("1071201").Return(box, nil)
	box.Result.Game.Id++
	box.Result.Game.Periods = &six
	box.Result.Game.FullScore = "10:10,10:10,10:10,10:10,3:3,4:27"
	client.EXPECT().BoxScore("1071202").Return(box, nil)

	var rejected []string
	adapter := NewSportotekaStatsProvider(client, "tag", 2026, ports.PollOptions{
		OnSkippedGame: func(scope string, game games.GameStatEntity, reason string) {
			rejected = append(rejected, scope+" "+game.ExternalGameId+" "+reason)
		},
	})
	result, err := adapter.GetGamesStatsByPeriod(day, day)
	require.NoError(t, err)
	require.Equal(t, []string{"SPORTOTEKA 1071200 periods disagree with fullScore"}, rejected)
	require.Len(t, result, 2)
	require.Equal(t, result[0].GameModel.ScheduledAt, result[1].GameModel.ScheduledAt)
	require.Equal(t, "1071201", result[0].ExternalGameId)
	require.Equal(t, "1071202", result[1].ExternalGameId)
	require.Equal(t, 5, result[0].Periods)
	require.Equal(t, 6, result[1].Periods)
	require.Equal(t, 38116, result[0].HomeTeamExternalId)
	require.Equal(t, 20675, result[0].AwayTeamExternalId)
}

// TestSportotekaUniqueGames проверяет порядок первых появлений и единственное предупреждение на конфликт.
func TestSportotekaUniqueGames(t *testing.T) {
	entry := providerFixture[sportoteka.CalendarResponse](t, "sportoteka/testdata/calendar.json").Items[0]
	partial, next, conflict := entry, entry, entry
	partial.Game.Score1 = nil
	next.Game.Id++
	conflict.Team1.TeamId++
	var reasons []string
	adapter := NewSportotekaStatsProvider(nil, "tag", 2026, ports.PollOptions{OnSkippedGame: func(_ string, _ games.GameStatEntity, reason string) {
		reasons = append(reasons, reason)
	}})
	for _, copies := range [][]sportoteka.CalendarGameEntity{{partial, next, entry}, {entry, next, partial}} {
		require.Equal(t, []sportoteka.CalendarGameEntity{entry, next}, adapter.uniqueGames(copies))
		require.Empty(t, reasons)
		require.Equal(t, []sportoteka.CalendarGameEntity{next}, adapter.uniqueGames(append(copies, conflict, conflict)))
		require.Equal(t, []string{"conflicting calendar entries"}, reasons)
		reasons = nil
	}
}

// TestReconcileSportGame проверяет, что счёт из календаря дополняет только согласованный протокол.
func TestReconcileSportGame(t *testing.T) {
	entry := providerFixture[sportoteka.CalendarResponse](t, "sportoteka/testdata/calendar.json").Items[0]
	box := providerFixture[sportoteka.GameBoxScoreResponse](t, "sportoteka/testdata/boxscore.json").Result
	box.Game.Score1 = nil
	box.Game.Score2 = new(int)
	require.ErrorContains(t, reconcileSportGame(entry, &box), "scores disagree")
	require.Nil(t, box.Game.Score1)
	box.Game.Score2 = nil
	require.NoError(t, reconcileSportGame(entry, &box))
	require.Equal(t, entry.Game.Score1, box.Game.Score1)
	require.Equal(t, entry.Game.Score2, box.Game.Score2)
}

func providerFixture[T any](t *testing.T, name string) T {
	t.Helper()
	data, err := os.ReadFile("../../infra/" + name)
	require.NoError(t, err)
	var result T
	require.NoError(t, json.Unmarshal(data, &result))
	return result
}

func changeSportProtocol(test string, box *sportoteka.GameBoxScoreResponse) bool {
	side := &box.Result.Teams[1]
	row := &side.Starts[1]
	switch test {
	case "swapped scores":
		box.Result.Teams[1].Total.Points, box.Result.Teams[2].Total.Points = box.Result.Teams[2].Total.Points, box.Result.Teams[1].Total.Points
	case "swapped teams":
		box.Result.Team1, box.Result.Team2 = box.Result.Team2, box.Result.Team1
	case "bad block":
		side.TeamId = box.Result.Team1.Id
	case "mixed errors":
		row.Stats = nil
		box.Result.Teams[2].Starts[1].Birthday = "invalid"
	case "missing stats":
		row.Stats = nil
	case "missing points":
		side.Total.Points = nil
	case "unknown time":
		*box.Result.Game.HasTime = false
	case "coach":
		side.Starts[2].Stats = nil
		side.Starts[2].TeamNumber = 2
		return true
	case "unfinished":
		box.Result.Game.GameStatus = "Live"
	case "status error":
		box.Status = "Error"
	case "wrong side":
		row.TeamNumber = 2
	case "missing birthday":
		row.Birthday = ""
		return true
	case "nil ID":
		row.PersonId = nil
		return true
	case "zero stats":
		row.Stats = &sportoteka.PlayerBoxScoreStatsEntity{}
		return true
	}
	return false
}
