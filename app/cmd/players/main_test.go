package main

import (
	"IMP/app/internal/adapters/players_repo"
	"IMP/app/internal/adapters/stats_provider"
	"IMP/app/internal/core/players"
	"IMP/app/internal/ports"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestInvalidArguments проверяет отказ до подключения, включая повтор поддомена в другом регистре.
func TestInvalidArguments(t *testing.T) {
	const merge = "merge --keep 1 --from 2 --apply --confirm-source-date "
	for _, raw := range []string{
		"", "other", "report", "report --stdout=false", "report --stdout extra", "report --apply", "distinct 1", "distinct 0 1", "distinct -1 2", "distinct 1 1", "distinct 2 3 4",
		"merge --keep 1", "merge --keep 1 --from 1", "merge --keep 2147483648 --from 2", "merge --keep 0x10 --from 2", "merge --keep 1 --from 2 3",
		"merge --keep 1 --from 2 --confirm-source-date API_NBA/1=2000-01-01",
		"merge --keep 1 --from 2 --from 3 --apply", "link --player 1 --scope ESPN_NBA --external-id 0 --external-id 7",
		merge + "API_NBA/00123=2000-01-01", merge + "ESPN_NBA/00=2000-01-01", merge + "API_NBA/1=0001-01-01", merge + "API_NBA/1=0000-01-01",
		merge + "API_NBA/1=2000-02-30", merge + "API_NBA/1=", merge + "API_NBA/=2000-01-01", merge + "API_NBA/1",
		merge + "INFOBASKET:Reg/2=2000-01-01 --confirm-source-date INFOBASKET:reg/2=2000-01-02",
		"link --player 1 --scope API_NBA --external-id 00123", "link --scope ESPN_NBA --external-id 1",
		"link --player 1 --scope INFOBASKET:reg.test --external-id 1", "link --scope API_NBA --player 3 --external-id 0",
		"link --scope API_NBA --player 3 --external-id=3 extra", "link --player 1 --scope ESPN_NBA --external-id=",
		"link --player 1 --scope UNKNOWN --external-id 1", "link --player 1 --scope API_NBA:reg --external-id 1", merge + "UNKNOWN/1=2000-01-01",
	} {
		var out, stderr bytes.Buffer
		code := run(strings.Fields(raw), &out, &stderr, stats_provider.NewSources(), func() (repository, error) {
			t.Fatalf("unexpected connection for %q", raw)
			return nil, errors.New("unexpected connection")
		})
		assert.Equal(t, 2, code, raw)
		assert.Empty(t, out.String())
		assert.NotEmpty(t, stderr.String())
	}
}

// TestFailures проверяет, что ошибки подключения и запросов не попадут в вывод.
func TestFailures(t *testing.T) {
	repo := players_repo.NewMockPlayerReviewRepo(gomock.NewController(t))
	failure := errors.New("password=secret")
	repo.EXPECT().PreviewMerge(uint(2), uint(1)).Return(players.MergePlan{Stats: 7}, failure)
	for _, open := range []func() (repository, error){
		func() (repository, error) { return nil, failure },
		func() (repository, error) { return testRepo{PlayerReviewRepo: repo}, nil },
	} {
		var out, stderr bytes.Buffer
		code := run(strings.Fields("merge --from 1 --keep 2"), &out, &stderr, stats_provider.NewSources(), open)
		assert.Equal(t, 1, code)
		assert.Empty(t, out.String())
		assert.NotEmpty(t, stderr.String())
		assert.NotContains(t, stderr.String(), "secret")
	}
}

// TestCommands проверяет направления, неизменность строковых ID, подтверждения и коды операций.
func TestCommands(t *testing.T) {
	repo := players_repo.NewMockPlayerReviewRepo(gomock.NewController(t))
	day := time.Date(2000, 1, 2, 0, 0, 0, 0, time.UTC)
	dates := []players.SourceDateConfirmation{{Scope: "ESPN_NBA", ExternalId: "00123", Date: day}, {Scope: "INFOBASKET:reg", ExternalId: "123", Date: day}}
	repo.EXPECT().LinkExternalId("ESPN_NBA", "00123", uint(42))
	repo.EXPECT().LinkExternalId("INFOBASKET:reg", "123", uint(42))
	repo.EXPECT().SetDistinct(uint(17), uint(42), true)
	repo.EXPECT().SetDistinct(uint(17), uint(42), false)
	repo.EXPECT().Merge(uint(42), uint(17), dates).Return(players.MergeResult{KeepId: 42, Stats: 16, Links: 2, Marks: 1}, nil)
	repo.EXPECT().Merge(uint(42), uint(17), gomock.Nil()).Return(players.MergeResult{}, players.ErrPlayerNotFound)
	for _, raw := range []string{
		"link --player 42 --scope ESPN_NBA --external-id 00123", "link --player 42 --scope INFOBASKET:ReG --external-id 123",
		"distinct 42 17", "distinct --undo 17 42",
		"merge --keep 42 --from 17 --apply --confirm-source-date ESPN_NBA/00123=2000-01-02 --confirm-source-date INFOBASKET:Reg/123=2000-01-02",
	} {
		var out, stderr bytes.Buffer
		code := run(strings.Fields(raw), &out, &stderr, stats_provider.NewSources(), func() (repository, error) { return testRepo{PlayerReviewRepo: repo}, nil })
		require.Equal(t, 0, code, raw)
		assert.Empty(t, stderr.String())
		if strings.HasPrefix(raw, "merge") {
			assert.Contains(t, out.String(), "игрок 42")
			assert.Contains(t, out.String(), "статистики 16")
		}
	}
	var out, stderr bytes.Buffer
	code := run(strings.Fields("merge --keep 42 --from 17 --apply"), &out, &stderr, stats_provider.NewSources(), func() (repository, error) { return testRepo{PlayerReviewRepo: repo}, nil })
	assert.Equal(t, 1, code)
	assert.Empty(t, out.String())
	assert.Contains(t, stderr.String(), players.ErrPlayerNotFound.Error())
}

// TestPreview проверяет подробности просмотра без попытки применить слияние.
func TestPreview(t *testing.T) {
	repo := players_repo.NewMockPlayerReviewRepo(gomock.NewController(t))
	day := time.Date(2000, 1, 2, 0, 0, 0, 0, time.UTC)
	old := day.AddDate(0, 0, 1)
	keep := players.PlayerModel{Id: 42, FullName: "Keep", BirthDate: old}
	from := players.PlayerModel{Id: 17, FullName: "From", BirthDate: day}
	links := []players.PlayerExternalIdModel{{PlayerId: 42, Scope: "API_NBA", ExternalId: "2"}, {PlayerId: 17, Scope: "ESPN_NBA", ExternalId: "00123", ConfirmedSourceBirthDate: &old}}
	marks := []players.DistinctPlayerModel{{PlayerId1: 17, PlayerId2: 42}, {PlayerId1: 17, PlayerId2: 73}}
	plan := players.NewMergePlan(keep, from, links, marks)
	plan.Conflicts = []players.StatConflict{{GameId: 8, TeamId: 3}}
	plan.Stats = 7
	keep.BirthDate = time.Time{}
	repo.EXPECT().PreviewMerge(uint(42), uint(17)).Return(plan, nil)
	repo.EXPECT().PreviewMerge(uint(42), uint(17)).Return(players.NewMergePlan(keep, from, nil, nil), nil)
	for _, expected := range [][]string{
		{"Keep", "From", "статистики 7", "API_NBA/2", "2000-01-03 → 2000-01-02", "--confirm-source-date ESPN_NBA/00123=2000-01-02", "разные люди", "(17, 73) → (42, 73)", "игре 8 за команду 3"},
		{"неизвестна", "направление", "уточните дату у --keep"},
	} {
		var out, stderr bytes.Buffer
		code := run(strings.Fields("merge --keep 42 --from 17"), &out, &stderr, stats_provider.NewSources(), func() (repository, error) { return testRepo{PlayerReviewRepo: repo}, nil })
		require.Equal(t, 0, code)
		assert.Empty(t, stderr.String())
		for _, text := range expected {
			assert.Contains(t, out.String(), text)
		}
	}
}

// TestReport проверяет полный вывод всех 51 пар и остановку при первой ошибке записи.
func TestReport(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := players_repo.NewMockPlayerReportRepo(ctrl)
	reader := players_repo.NewMockReportReader(ctrl)
	open := func() (repository, error) { return testRepo{PlayerReportRepo: repo}, nil }
	var rows []players.PlayerModel
	var excluded []players.PlayerPair
	for i := uint(1); i <= 11; i++ {
		rows = append(rows, players.PlayerModel{Id: i, FullName: "Саша (А)"})
		if i >= 2 && i <= 5 {
			excluded = append(excluded, players.PlayerPair{PlayerId1: 1, PlayerId2: i})
		}
	}
	repo.EXPECT().WithSnapshot(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, read func(ports.ReportReader) error) error {
		return read(reader)
	}).Times(2)
	reader.EXPECT().ListPlayers().Return(rows, nil).Times(2)
	reader.EXPECT().ListDistinct().Return(excluded, nil).Times(2)
	reader.EXPECT().ListTeams().Return(nil, nil).Times(2)
	reader.EXPECT().ListLastGames(gomock.Any()).Return(map[uint]players.LastGame{1: {Scope: "API_NBA", ExternalId: "123"}}, nil).Times(2)
	var out, stderr bytes.Buffer
	args := []string{"report", "--stdout"}
	require.Equal(t, 0, run(args, &out, &stderr, stats_provider.NewSources(), open))
	require.Empty(t, stderr.String())
	require.Equal(t, 6, strings.Count(out.String(), "API key required\nhttps://v2.nba.api-sports.io/players/statistics?game=123"))
	var names []string
	for i := 1; i < 11; i++ {
		for j := i + 1; j <= 11; j++ {
			if i != 1 || j > 5 {
				names = append(names, fmt.Sprintf("#%d Саша (А) · unknown", i), fmt.Sprintf("#%d Саша (А) · unknown", j))
			}
		}
	}
	var actual []string
	for line := range strings.SplitSeq(out.String(), "\n") {
		if strings.HasPrefix(line, "#") {
			actual = append(actual, line)
		}
	}
	require.Equal(t, names, actual)
	require.Equal(t, 51, strings.Count(out.String(), "Matched — name"))
	require.NotContains(t, out.String(), "Possible duplicate players")
	r, w := io.Pipe()
	require.NoError(t, r.Close())
	require.Equal(t, 1, run(args, w, &stderr, stats_provider.NewSources(), open))
	require.NoError(t, w.Close())
	require.NotEmpty(t, stderr.String())
}

type testRepo struct {
	ports.PlayerReviewRepo
	ports.PlayerReportRepo
}
