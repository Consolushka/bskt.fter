package service

import (
	"IMP/app/internal/adapters/players_repo"
	"IMP/app/internal/core/players"
	"IMP/app/internal/ports"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/require"
)

// TestDailyPlayerReport проверяет границу в 50 пар после вычета отмеченных и пропуск ненужных запросов.
func TestDailyPlayerReport(t *testing.T) {
	rows, ids := namesakes(11)
	var distinct []players.PlayerPair
	for i := uint(2); i <= 6; i++ {
		distinct = append(distinct, players.PlayerPair{PlayerId1: 1, PlayerId2: i})
	}
	for _, tc := range []struct {
		name       string
		n, exclude int
		want       int64
	}{
		{"empty", 0, 0, 0}, {"all distinct", 2, 1, 0}, {"one", 2, 0, 1},
		{"at limit", 11, 5, 50}, {"over limit", 11, 4, 51}, {"keep counting", 11, 0, 55},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, reader, _ := reportMocks(t, nil)
			reader.EXPECT().ListPlayers().Return(rows[:tc.n], nil)
			reader.EXPECT().ListDistinct().Return(distinct[:tc.exclude], nil)
			reader.EXPECT().ListTeams().Return(nil, nil)
			wantDetails := tc.want > 0 && tc.want <= 50
			if wantDetails {
				reader.EXPECT().ListLastGames(ids[:tc.n]).Return(map[uint]players.LastGame{1: {Team: "Север"}}, nil)
			}
			count, pairs, err := report.Daily(t.Context())
			require.NoError(t, err)
			require.Equal(t, tc.want, count)
			if !wantDetails {
				require.Nil(t, pairs)
				return
			}
			require.Len(t, pairs, int(tc.want))
			require.Equal(t, &players.LastGame{Team: "Север"}, pairs[0].FirstGame)
			require.Nil(t, pairs[0].SecondGame)
		})
	}
}

// TestPlayerReportReasons проверяет объединение оснований до подсчёта и запрос только участников отчёта.
func TestPlayerReportReasons(t *testing.T) {
	report, reader, _ := reportMocks(t, nil)
	day := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	reader.EXPECT().ListPlayers().Return([]players.PlayerModel{
		{Id: 42, FullName: "Я Ли", BirthDate: day}, {Id: 17, FullName: "Ян Ли", BirthDate: day}, {Id: 73, FullName: "Другой"},
	}, nil)
	reader.EXPECT().ListDistinct().Return(nil, nil)
	reader.EXPECT().ListTeams().Return([]players.PlayerTeam{
		{PlayerId: 42, TeamId: 3, Name: "Юг"}, {PlayerId: 17, TeamId: 3, Name: "Юг"},
	}, nil)
	reader.EXPECT().ListLastGames([]uint{17, 42}).Return(nil, nil)
	count, pairs, err := report.Daily(t.Context())
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	require.Len(t, pairs, 1)
	require.True(t, pairs[0].ByName && pairs[0].ByTypo && pairs[0].ByTeam)
}

// TestFullPlayerReport проверяет оба режима на большой группе и последовательную выдачу после завершения чтения.
func TestFullPlayerReport(t *testing.T) {
	rows, ids := namesakes(600)
	report, reader, _ := reportMocks(t, nil)
	reader.EXPECT().ListPlayers().Return(rows, nil)
	reader.EXPECT().ListDistinct().Return(nil, nil)
	reader.EXPECT().ListTeams().Return(nil, nil)
	count, pairs, err := report.Daily(t.Context())
	require.NoError(t, err)
	require.EqualValues(t, 179700, count)
	require.Nil(t, pairs)

	report, reader, closed := reportMocks(t, nil)
	reader.EXPECT().ListPlayers().Return(rows, nil)
	reader.EXPECT().ListDistinct().Return(nil, nil)
	reader.EXPECT().ListTeams().Return(nil, nil)
	reader.EXPECT().ListLastGames(ids).Return(map[uint]players.LastGame{600: {Team: "Клуб"}}, nil)
	var n int64
	first, second := uint(1), uint(2)
	err = report.Full(t.Context(), func(p players.Duplicate) error {
		if !*closed || p.First.Id != first || p.Second.Id != second {
			t.Fatalf("unexpected pair %v, closed=%t", p.PlayerPair, *closed)
		}
		n++
		if second == 600 {
			require.Equal(t, &players.LastGame{Team: "Клуб"}, p.SecondGame)
			first++
			second = first
		}
		second++
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, count, n)
}

// TestFullPlayerReportEmpty проверяет пропуск запроса игр и выдачи при отсутствии совпадений.
func TestFullPlayerReportEmpty(t *testing.T) {
	report, reader, _ := reportMocks(t, nil)
	reader.EXPECT().ListPlayers().Return(nil, nil)
	reader.EXPECT().ListDistinct().Return(nil, nil)
	reader.EXPECT().ListTeams().Return(nil, nil)
	require.NoError(t, report.Full(t.Context(), func(players.Duplicate) error {
		return errors.New("unexpected pair")
	}))
}

// TestPlayerReportFailure проверяет отказ на каждом этапе и отсутствие частичного вывода.
func TestPlayerReportFailure(t *testing.T) {
	rows, ids := namesakes(2)
	fail := errors.New("read error")
	for _, stage := range []string{"players", "distinct", "teams", "games", "close"} {
		t.Run(stage, func(t *testing.T) {
			failure := map[string]error{stage: fail}
			for _, full := range []bool{false, true} {
				report, reader, _ := reportMocks(t, failure["close"])
				reader.EXPECT().ListPlayers().Return(rows, failure["players"])
				if stage != "players" {
					reader.EXPECT().ListDistinct().Return(nil, failure["distinct"])
				}
				if stage == "teams" || stage == "games" || stage == "close" {
					reader.EXPECT().ListTeams().Return(nil, failure["teams"])
				}
				if stage == "games" || stage == "close" {
					reader.EXPECT().ListLastGames(ids).Return(nil, failure["games"])
				}
				if full {
					err := report.Full(t.Context(), func(players.Duplicate) error {
						t.Fatal("partial report")
						return nil
					})
					require.ErrorIs(t, err, fail)
				} else {
					count, pairs, err := report.Daily(t.Context())
					require.ErrorIs(t, err, fail)
					require.Zero(t, count)
					require.Nil(t, pairs)
				}
			}
		})
	}
}

// TestFullPlayerReportStops проверяет остановку на первой ошибке записи и при отмене контекста.
func TestFullPlayerReportStops(t *testing.T) {
	rows, ids := namesakes(11)
	fail := errors.New("write error")
	for _, cause := range []error{fail, context.Canceled} {
		report, reader, _ := reportMocks(t, nil)
		reader.EXPECT().ListPlayers().Return(rows, nil)
		reader.EXPECT().ListDistinct().Return(nil, nil)
		reader.EXPECT().ListTeams().Return(nil, nil)
		reader.EXPECT().ListLastGames(ids).Return(nil, nil)
		ctx, cancel := context.WithCancel(t.Context())
		calls := 0
		err := report.Full(ctx, func(players.Duplicate) error {
			calls++
			if errors.Is(cause, context.Canceled) {
				cancel()
				return nil
			}
			return fail
		})
		cancel()
		require.ErrorIs(t, err, cause)
		require.Equal(t, 1, calls)
	}
}

func reportMocks(t *testing.T, closeErr error) (*PlayerReport, *players_repo.MockReportReader, *bool) {
	t.Helper()
	ctrl := gomock.NewController(t)
	repo := players_repo.NewMockPlayerReportRepo(ctrl)
	reader := players_repo.NewMockReportReader(ctrl)
	closed := false
	repo.EXPECT().WithSnapshot(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, read func(ports.ReportReader) error) error {
		require.NoError(t, ctx.Err())
		err := read(reader)
		closed = true
		if err != nil {
			return err
		}
		return closeErr
	})
	return NewPlayerReport(repo), reader, &closed
}

func namesakes(n int) ([]players.PlayerModel, []uint) {
	rows := make([]players.PlayerModel, n)
	ids := make([]uint, n)
	for i := range rows {
		ids[i] = uint(i + 1)
		rows[i] = players.PlayerModel{Id: ids[i], FullName: "Иван Петров", BirthDate: time.Date(1990, 1, i+1, 0, 0, 0, 0, time.UTC)}
	}
	return rows, ids
}
