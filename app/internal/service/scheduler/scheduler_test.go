package scheduler

import (
	"IMP/app/internal/adapters/tournament_poll_logs_repo"
	"IMP/app/internal/adapters/tournaments_repo"
	"IMP/app/internal/core/tournament_poll_logs"
	"IMP/app/internal/core/tournaments"
	"IMP/app/internal/infra/config"
	"errors"
	"testing"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNextPollAt(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	interval := 30 * time.Minute
	future := now.AddDate(0, 0, 1)
	past := now.AddDate(0, 0, -1)

	t.Run("running tournament gets next poll time", func(t *testing.T) {
		next := nextPollAt(tournaments.TournamentModel{EndAt: &future}, now, interval)

		require.NotNil(t, next)
		assert.Equal(t, now.Add(interval), *next)
	})

	t.Run("tournament without end date gets next poll time", func(t *testing.T) {
		next := nextPollAt(tournaments.TournamentModel{}, now, interval)

		require.NotNil(t, next)
		assert.Equal(t, now.Add(interval), *next)
	})

	t.Run("ended tournament gets no next poll time", func(t *testing.T) {
		assert.Nil(t, nextPollAt(tournaments.TournamentModel{EndAt: &past}, now, interval))
	})
}

// TestNewSchedulerReportSources проверяет, что отчёт об игроках получает правила источников при сборке планировщика.
func TestNewSchedulerReportSources(t *testing.T) {
	sources := NewScheduler(nil, &config.Config{}).report.sources
	require.NotNil(t, sources)
	source, err := sources.ByScope("ESPN_NBA")
	require.NoError(t, err)
	assert.Equal(t, "ESPN_NBA", source.Scope())
}

// TestProcessTournamentReload проверяет, что после сбоя опрос возобновляется с прежней границы и свежим регламентом.
func TestProcessTournamentReload(t *testing.T) {
	three := 3
	for _, tc := range []struct {
		name     string
		overtime *int
	}{
		{"untimed overtime", nil},
		{"short overtime", &three},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			repo := tournaments_repo.NewMockTournamentsRepo(ctrl)
			logs := tournament_poll_logs_repo.NewMockTournamentPollLogsRepo(ctrl)
			end := time.Date(2026, 7, 30, 0, 0, 0, 0, time.UTC)
			fresh := tournaments.TournamentModel{Id: 4, EndAt: &end, RegulationDuration: 40, OvertimeDuration: tc.overtime}
			last := tournament_poll_logs.TournamentPollLogModel{IntervalEnd: end.Add(-time.Hour)}
			gomock.InOrder(
				repo.EXPECT().Get(fresh.Id).Return(tournaments.TournamentModel{}, errors.New("db error")),
				repo.EXPECT().Get(fresh.Id).Return(fresh, nil),
				logs.EXPECT().GetLatestSuccess(fresh.Id).Return(last, nil),
			)
			calls := 0
			s := Scheduler{
				tournamentsRepo: repo,
				pollLogRepo:     logs,
				poll: func(got tournaments.TournamentModel, from, _ time.Time, _ *time.Time, manual bool) error {
					calls++
					assert.False(t, manual)
					assert.Equal(t, fresh, got)
					assert.Equal(t, last.IntervalEnd, from)
					return nil
				},
			}

			s.processTournament(fresh.Id)
			require.Zero(t, calls)
			s.processTournament(fresh.Id)
			assert.Equal(t, 1, calls)
		})
	}
}
