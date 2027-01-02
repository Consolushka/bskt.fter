package scheduler

import (
	"IMP/app/internal/adapters/stats_provider"
	"IMP/app/internal/adapters/tournaments_repo"
	"IMP/app/internal/core/players"
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDailyReport проверяет запуск без турниров, пропуск пустого результата и продолжение проверок после сбоев.
func TestDailyReport(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		repo := tournaments_repo.NewMockTournamentsRepo(gomock.NewController(t))
		repo.EXPECT().ListActive().Return(nil, nil).Times(5)
		var checks atomic.Int32
		messages := make(chan string, 5)
		s := Scheduler{refreshInterval: 24 * time.Hour, tournamentsRepo: repo}
		s.report = playerReportWorker{
			sources: stats_provider.NewSources(),
			read: func(context.Context) (int64, []players.Duplicate, error) {
				switch checks.Add(1) {
				case 1:
					return 0, nil, nil
				case 2:
					return 0, nil, errors.New("read error")
				case 3:
					panic("read panic")
				case 4:
					return 51, nil, nil
				default:
					return 1247, nil, nil
				}
			},
			warn: func(message string, fields map[string]any) {
				messages <- message
				assert.Len(t, fields, 1)
			},
		}
		go s.run(ctx)
		synctest.Wait()
		require.EqualValues(t, 1, checks.Load())
		time.Sleep(72*time.Hour - time.Second)
		synctest.Wait()
		require.EqualValues(t, 3, checks.Load())
		require.Empty(t, messages)
		time.Sleep(24*time.Hour + time.Second)
		synctest.Wait()
		require.EqualValues(t, 5, checks.Load())
		require.Len(t, messages, 2)
		require.Contains(t, <-messages, "Found — 51 pairs")
		require.Equal(t, "Duplicate players report is too large\nFound — 1247 pairs\nTelegram limit — 50 pairs\nFull report — players report --stdout", <-messages)
	})
}

// TestReportDelivery проверяет ссылку на матч, порядок, ожидание только между частями и прерывание ожидания.
func TestReportDelivery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		pairs := make([]players.Duplicate, 50)
		for i := range pairs {
			pairs[i].First = players.PlayerModel{Id: uint(i + 1), FullName: strings.Repeat("Ф", 255)}
			pairs[i].Second.Id = 99
			pairs[i].ByName = true
		}
		pairs[0].FirstGame = &players.LastGame{Scope: "ESPN_NBA", ExternalId: "00123", ScheduledAt: time.Now()}
		start := time.Now()
		sent := make(chan string, len(pairs))
		finished := make(chan struct{})
		worker := playerReportWorker{
			sources: stats_provider.NewSources(),
			read:    func(context.Context) (int64, []players.Duplicate, error) { return 50, pairs, nil },
			warn: func(message string, fields map[string]any) {
				sent <- message
				assert.Equal(t, map[string]any{"pairs": int64(50)}, fields)
			},
		}
		go func() {
			worker.check(ctx)
			close(finished)
		}()
		synctest.Wait()
		require.Len(t, sent, 1)
		first := <-sent
		require.Contains(t, first, " · 1/")
		require.Contains(t, first, "https://site.api.espn.com/apis/site/v2/sports/basketball/nba/summary?event=00123")
		time.Sleep(4*time.Second - time.Millisecond)
		synctest.Wait()
		require.Empty(t, sent)
		time.Sleep(time.Millisecond)
		synctest.Wait()
		require.Len(t, sent, 1)
		require.Contains(t, <-sent, " · 2/")
		cancel()
		<-finished
		require.Empty(t, sent)
		require.Equal(t, 4*time.Second, time.Since(start))

		start = time.Now()
		worker.check(t.Context())
		require.Greater(t, len(sent), 2)
		require.Equal(t, time.Duration(len(sent)-1)*4*time.Second, time.Since(start))
	})
}
