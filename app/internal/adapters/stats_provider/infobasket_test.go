package stats_provider

import (
	"IMP/app/internal/core/games"
	"IMP/app/internal/infra/infobasket"
	"IMP/app/internal/ports"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/require"
)

// TestInfobasketSchedule проверяет срок и изоляцию кеша, свежий результат и ручной повтор.
func TestInfobasketSchedule(t *testing.T) {
	rows := providerFixture[[]infobasket.GameScheduleDto](t, "infobasket/testdata/schedule.json")
	box := providerFixture[infobasket.GameBoxScoreResponse](t, "infobasket/testdata/boxscore.json")
	t.Chdir(t.TempDir())
	rows[0].GameStatus, rows[0].ScoreA, rows[0].ScoreB = 0, 0, 0
	day := time.Date(2026, 9, 7, 0, 0, 0, 0, time.UTC)
	client := infobasket.NewMockClientInterface(gomock.NewController(t))
	for i, host := range []string{"reg", "org", "reg", "reg", "reg"} {
		adapter := NewInfobasketStatsProviderAdapter(client, 143843, host, ports.PollOptions{Manual: i == 3})
		require.Equal(t, "INFOBASKET:"+host, adapter.TeamIdScope())
		if i == 4 {
			old := time.Now().Add(-24 * time.Hour)
			require.NoError(t, os.Chtimes("tmp/cache/infobasket_schedule_games_reg_143843.json", old, old))
		}
		id := "1085057"
		data := slices.Clone(rows)
		if host == "org" {
			id = "1085058"
			data[0].GameID++
		}
		if i != 2 {
			client.EXPECT().ScheduledGames(143843).Return(data, nil)
		}
		protocol := box
		protocol.Online.GameID = nil
		if i == 0 {
			protocol.GameStatus = 0
		}
		client.EXPECT().BoxScore(id).Return(protocol, nil)
		result, err := adapter.GetGamesStatsByPeriod(day, day.Add(23*time.Hour))
		require.NoError(t, err)
		if i == 0 {
			require.Empty(t, result)
			continue
		}
		require.Len(t, result, 1)
		require.Equal(t, id, result[0].ExternalGameId)
		require.Equal(t, day, result[0].RetryDateUTC)
		require.Equal(t, 143, result[0].HomeTeamStat.GameTeamStatModel.Score)
	}
}

// TestInfobasketSimultaneousGames проверяет номера и число периодов у матчей с одинаковым временем начала.
func TestInfobasketSimultaneousGames(t *testing.T) {
	rows := providerFixture[[]infobasket.GameScheduleDto](t, "infobasket/testdata/schedule.json")
	box := providerFixture[infobasket.GameBoxScoreResponse](t, "infobasket/testdata/boxscore.json")
	rows = append(rows, rows[0])
	rows[1].GameID++
	box.Online.GameID = nil
	client := infobasket.NewMockClientInterface(gomock.NewController(t))
	client.EXPECT().ScheduledGames(1).Return(rows, nil)
	box.MaxPeriod = 5
	client.EXPECT().BoxScore("1085057").Return(box, nil)
	box.MaxPeriod = 6
	client.EXPECT().BoxScore("1085058").Return(box, nil)

	adapter := NewInfobasketStatsProviderAdapter(client, 1, "reg", ports.PollOptions{Manual: true})
	day := time.Date(2026, 9, 7, 0, 0, 0, 0, time.UTC)
	result, err := adapter.GetGamesStatsByPeriod(day, day.Add(23*time.Hour))
	require.NoError(t, err)
	require.Len(t, result, 2)
	require.Equal(t, result[0].GameModel.ScheduledAt, result[1].GameModel.ScheduledAt)
	require.Equal(t, "1085057", result[0].ExternalGameId)
	require.Equal(t, "1085058", result[1].ExternalGameId)
	require.Equal(t, 5, result[0].Periods)
	require.Equal(t, 6, result[1].Periods)
}

// TestInfobasketProtocol проверяет совпадение сторон и сопоставимость московского времени.
func TestInfobasketProtocol(t *testing.T) {
	for _, test := range []string{"valid", "no ID", "wrong ID", "wrong side", "missing side", "duplicate side", "bad date", "conflicting copies", "one Moscow date", "different Moscow dates", "unknown start", "fresh start", "not finished", "different local day", "midnight", "box score error", "wrong player side"} {
		t.Run(test, func(t *testing.T) {
			for _, reverse := range []bool{false, true} {
				rows := providerFixture[[]infobasket.GameScheduleDto](t, "infobasket/testdata/schedule.json")
				box := providerFixture[infobasket.GameBoxScoreResponse](t, "infobasket/testdata/boxscore.json")
				box.GameTeams[0].TeamName.CompTeamNameEn = "Home"
				box.GameTeams[1].TeamName.CompTeamNameEn = "Away"
				client := infobasket.NewMockClientInterface(gomock.NewController(t))
				rows = append(rows, rows[0])
				rows[1].GameStatus = 0
				expected, warnings, requests, requestErr := changeInfoProtocol(test, rows, &box)
				if reverse {
					slices.Reverse(rows)
					slices.Reverse(box.GameTeams)
				}
				client.EXPECT().ScheduledGames(1).Return(rows, nil)
				client.EXPECT().BoxScore("1085057").Return(box, requestErr).Times(requests)
				var reasons []string
				adapter := NewInfobasketStatsProviderAdapter(client, 1, "reg", ports.PollOptions{Manual: true, OnSkippedGame: func(_ string, _ games.GameStatEntity, reason string) {
					require.NotContains(t, reason, "secret")
					reasons = append(reasons, reason)
				}})
				day := time.Date(2026, 9, 7, 0, 0, 0, 0, time.UTC)
				result, err := adapter.GetGamesStatsByPeriod(day.Add(time.Hour), day.Add(23*time.Hour))
				require.NoError(t, err)
				require.Len(t, reasons, warnings)
				require.Len(t, result, expected)
				if expected > 0 {
					game, enrichErr := adapter.EnrichGameStats(result[0])
					require.NoError(t, enrichErr)
					require.Equal(t, 31855, game.HomeTeamExternalId)
					require.Equal(t, "Home", game.HomeTeamStat.TeamModel.Name)
					require.Equal(t, day, game.RetryDateUTC)
				}
			}
		})
	}
}

// TestInfobasketMidnight отличает условную полночь в расписании от назначенной.
func TestInfobasketMidnight(t *testing.T) {
	day := time.Date(2026, 9, 7, 0, 0, 0, 0, time.UTC)
	box := providerFixture[infobasket.GameBoxScoreResponse](t, "infobasket/testdata/boxscore.json")
	for _, tc := range []struct {
		name, start string
		hasTime     bool
		conflict    bool
	}{
		{"unknown", "00:00", false, false},
		{"placeholder", "--:--", true, false},
		{"scheduled", "00:00", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := providerFixture[[]infobasket.GameScheduleDto](t, "infobasket/testdata/schedule.json")
			rows[0].HasTime, rows[0].GameTime = &tc.hasTime, tc.start
			rows[0].GameDateTimeMoscow = "/Date(1788728400000)/"
			client := infobasket.NewMockClientInterface(gomock.NewController(t))
			client.EXPECT().ScheduledGames(1).Return(rows, nil)
			client.EXPECT().BoxScore("1085057").Return(box, nil)
			var reasons []string
			adapter := NewInfobasketStatsProviderAdapter(client, 1, "reg", ports.PollOptions{Manual: true, OnSkippedGame: func(_ string, _ games.GameStatEntity, reason string) {
				reasons = append(reasons, reason)
			}})
			result, err := adapter.GetGamesStatsByPeriod(day, day.Add(23*time.Hour))
			require.NoError(t, err)
			if tc.conflict {
				require.Equal(t, []string{"schedule time mismatch"}, reasons)
				require.Empty(t, result)
				return
			}
			require.Empty(t, reasons)
			require.Len(t, result, 1)
			require.Equal(t, day.Add(20*time.Hour+30*time.Minute), result[0].GameModel.ScheduledAt)
		})
	}
}

// TestInfobasketReschedule проверяет одно уточнение расписания для двух переносов.
func TestInfobasketReschedule(t *testing.T) {
	rows := providerFixture[[]infobasket.GameScheduleDto](t, "infobasket/testdata/schedule.json")
	box := providerFixture[infobasket.GameBoxScoreResponse](t, "infobasket/testdata/boxscore.json")
	t.Chdir(t.TempDir())
	client := infobasket.NewMockClientInterface(gomock.NewController(t))
	rows = append(rows, rows[0])
	rows[1].GameID++
	moved := slices.Clone(rows)
	for i := range moved {
		moved[i].GameDate = "08.09.2026"
		moved[i].GameDateTimeMoscow = "/Date(1788888600000)/"
	}
	client.EXPECT().ScheduledGames(1).Return(rows, nil)
	day := time.Date(2026, 9, 7, 0, 0, 0, 0, time.UTC)
	var reasons []string
	adapter := NewInfobasketStatsProviderAdapter(client, 1, "reg", ports.PollOptions{OnSkippedGame: func(_ string, game games.GameStatEntity, reason string) {
		if len(reasons) < 2 {
			require.Equal(t, day.AddDate(0, 0, 1), game.RetryDateUTC)
		} else {
			require.Zero(t, game.RetryDateUTC)
			require.Zero(t, game.GameModel.ScheduledAt)
		}
		reasons = append(reasons, reason)
	}})
	_, err := adapter.GetGamesStatsByPeriod(day.Add(-24*time.Hour), day.Add(-time.Hour))
	require.NoError(t, err)
	client.EXPECT().ScheduledGames(1).Return(moved, nil)
	box.Online.GameID = nil
	box.GameDate = "08.09.2026"
	client.EXPECT().BoxScore("1085057").Return(box, nil)
	client.EXPECT().BoxScore("1085058").Return(box, nil)
	result, err := adapter.GetGamesStatsByPeriod(day, day.Add(23*time.Hour))
	require.NoError(t, err)
	require.Empty(t, result)
	require.Len(t, reasons, 2)
	for _, reason := range reasons {
		require.Contains(t, reason, "2026-09-07 to 2026-09-08")
	}
	client.EXPECT().ScheduledGames(1).Return(nil, errors.New("source unavailable"))
	client.EXPECT().BoxScore("1085057").Return(box, nil)
	client.EXPECT().BoxScore("1085058").Return(box, nil)
	result, err = adapter.GetGamesStatsByPeriod(day, day.Add(23*time.Hour))
	require.NoError(t, err)
	require.Empty(t, result)
	require.Len(t, reasons, 4)
	require.Contains(t, reasons[2], "verify current schedule manually")
}

// TestInfobasketPeriod проверяет обе границы периода для точного времени и целого дня.
func TestInfobasketPeriod(t *testing.T) {
	day := time.Date(2026, 9, 7, 0, 0, 0, 0, time.UTC)
	tomorrow := day.AddDate(0, 0, 1)
	entry := scheduledGame{at: day}
	require.True(t, entry.inPeriod(day, day))
	require.False(t, entry.inPeriod(day.Add(time.Second), tomorrow))
	require.False(t, entry.inPeriod(day.Add(-time.Hour), day.Add(-time.Second)))
	entry.dayOnly = true
	require.True(t, entry.inPeriod(day.Add(-time.Hour), day))
	require.True(t, entry.inPeriod(tomorrow.Add(-time.Second), tomorrow))
	require.False(t, entry.inPeriod(tomorrow, tomorrow.Add(time.Hour)))
}

// TestInfobasketMerge проверяет сохранение московской отметки и всех дат при конфликте.
func TestInfobasketMerge(t *testing.T) {
	day := time.Date(2026, 9, 7, 0, 0, 0, 0, time.UTC)
	first := scheduledGame{at: day, game: games.GameStatEntity{HomeTeamExternalId: 1, AwayTeamExternalId: 2}}
	stamped := first
	stamped.moscow = day.Add(time.Hour)
	for _, copies := range [][]scheduledGame{{first, stamped}, {stamped, first}} {
		merged, reason := mergeSchedule(copies)
		require.Empty(t, reason)
		require.Equal(t, stamped.moscow, merged.moscow)
	}
	copies := []scheduledGame{first, first, first, first}
	copies[1].at = day.AddDate(0, 0, 1)
	copies[2].at = day.AddDate(0, 0, 2)
	for range 2 {
		_, reason := mergeSchedule(copies)
		require.Equal(t, "conflicting schedules: 2026-09-07 00:00, 2026-09-08 00:00, 2026-09-09 00:00", reason)
		slices.Reverse(copies)
	}
}

func changeInfoProtocol(test string, rows []infobasket.GameScheduleDto, box *infobasket.GameBoxScoreResponse) (int, int, int, error) {
	expected, warnings, requests := 0, 1, 1
	var requestErr error
	switch test {
	case "valid":
		expected, warnings = 1, 0
	case "no ID":
		box.Online.GameID = nil
		expected, warnings = 1, 0
	case "wrong ID":
		*box.Online.GameID = 8
	case "wrong side":
		box.GameTeams[0].TeamID = 9
	case "missing side":
		box.GameTeams = box.GameTeams[:1]
	case "duplicate side":
		box.GameTeams = append(box.GameTeams, box.GameTeams[0])
	case "bad date":
		box.GameTeams[1].Players[0].PersonBirth = "secret body"
	case "conflicting copies":
		rows[1].GameTime = "16:00"
		requests = 0
	case "one Moscow date":
		rows[1].GameDateTimeMoscow = ""
		expected, warnings = 1, 0
	case "different Moscow dates":
		rows[1].GameDateTimeMoscow = "/Date(1788802260000)/"
		requests = 0
	case "unknown start":
		*box.HasTime = false
	case "fresh start":
		*rows[0].HasTime = false
		expected, warnings = 1, 0
	case "not finished":
		rows[0].GameTime = "--:--"
		rows[1].GameTime = "--:--"
		box.GameStatus = 0
		warnings = 0
	case "different local day":
		box.GameTime = "00.30"
		box.GameTimeMsk = "22.30"
		box.GameDate = "08.09.2026"
		expected, warnings = 1, 0
	case "midnight":
		box.GameTime = "00.00"
		box.GameTimeMsk = "00.00"
		box.HasTime = nil
		rows[0].GameDateTimeMoscow = ""
		rows[1].GameDateTimeMoscow = ""
		expected, warnings = 1, 0
	case "box score error":
		requestErr = errors.New("secret body")
	case "wrong player side":
		box.GameTeams[1].Players[0].TeamNumber = 1
	}
	return expected, warnings, requests, requestErr
}
