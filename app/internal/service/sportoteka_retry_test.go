package service

import (
	"IMP/app/internal/adapters/stats_provider"
	"IMP/app/internal/adapters/tournament_poll_logs_repo"
	"IMP/app/internal/core/tournaments"
	"IMP/app/internal/service/providers"
	"net/http"
	"testing"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/require"
)

// TestSportotekaRetryPeriod проверяет период ручного повтора при неизвестном времени игры.
func TestSportotekaRetryPeriod(t *testing.T) {
	from := time.Date(2026, 6, 4, 0, 0, 0, 0, time.UTC)
	to := from.Add(24*time.Hour - time.Second)
	tag := "12"
	tournament := tournaments.TournamentModel{Provider: tournaments.TournamentProvider{
		ProviderName: providers.Sportoteka, ExternalId: &tag, Params: []byte(`{"year":2026}`),
	}}
	usePollTransport(t, func(r *http.Request) string {
		require.Equal(t, "2026-06-04", r.URL.Query().Get("from"))
		require.Equal(t, "2026-06-04", r.URL.Query().Get("to"))
		return `{"status":"Ok","totalCount":1,"items":[{
			"game":{"id":1071200,"gameStatus":"ResultConfirmed","hasTime":false,"scheduledTime":"2026-06-04T00:00:00+03:00"},
			"team1":{"teamId":38116},"team2":{"teamId":20675}
		}]}`
	})
	rec := recordWarnings(t)
	logs := tournament_poll_logs_repo.NewMockTournamentPollLogsRepo(gomock.NewController(t))
	logs.EXPECT().Create(gomock.Any())
	orchestrator := TournamentsOrchestrator{pollLogRepo: logs, factories: stats_provider.NewRegistry(pollTestConfig())}
	require.NoError(t, orchestrator.ProcessTournament(tournament, from, to, nil, true))
	warnings := rec.entries("Game skipped")
	require.Len(t, warnings, 1)
	require.Equal(t, "invalid game time", warnings[0]["reason"])
	require.NotContains(t, warnings[0], "retryDateUTC")
	require.Equal(t, from, warnings[0]["fromUTC"])
	require.Equal(t, to, warnings[0]["toUTC"])
}
