package service

import (
	"IMP/app/internal/adapters/leagues_repo"
	"IMP/app/internal/adapters/stats_provider"
	"IMP/app/internal/adapters/tournaments_repo"
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/leagues"
	"IMP/app/internal/core/players"
	"IMP/app/internal/core/tournaments"
	"IMP/app/internal/ports"
	"errors"
	"testing"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeStatsProvider реализует только ports.StatsProvider — даты сообщать не умеет.
type fakeStatsProvider struct{}

func (fakeStatsProvider) Source() ports.StatsSource         { return nil }
func (fakeStatsProvider) RegulationMinutes() int            { return 40 }
func (fakeStatsProvider) NeedsBio(players.PlayerModel) bool { return false }

func (fakeStatsProvider) GetGamesStatsByPeriod(_, _ time.Time) ([]games.GameStatEntity, error) {
	return nil, nil
}
func (fakeStatsProvider) EnrichGameStats(g games.GameStatEntity) (games.GameStatEntity, error) {
	return g, nil
}
func (fakeStatsProvider) GetPlayerBio(_ string) (players.PlayerBioEntity, error) {
	return players.PlayerBioEntity{}, nil
}

// fakePeriodProvider дополнительно реализует ports.TournamentPeriodProvider.
type fakePeriodProvider struct {
	fakeStatsProvider
	start time.Time
	end   time.Time
	err   error
}

func (f fakePeriodProvider) GetTournamentPeriod(_ string) (time.Time, time.Time, error) {
	return f.start, f.end, f.err
}

func newRegistrar(ctrl *gomock.Controller, provider ports.StatsProvider) (*TournamentRegistrar, *tournaments_repo.MockTournamentsRepo) {
	leaguesRepo := leagues_repo.NewMockLeaguesRepo(ctrl)
	leaguesRepo.EXPECT().FirstOrCreate(gomock.Any()).Return(leagues.LeagueModel{Id: 7}, nil).AnyTimes()

	tournamentsRepo := tournaments_repo.NewMockTournamentsRepo(ctrl)

	factory := stats_provider.NewMockStatsFactory(ctrl)
	factory.EXPECT().StatsProvider(gomock.Any(), ports.PollOptions{}).Return(provider, nil)
	factories := stats_provider.NewMockStatsFactories(ctrl)
	factories.EXPECT().ByName(gomock.Any()).Return(factory, nil)

	return NewTournamentRegistrar(leaguesRepo, tournamentsRepo, factories), tournamentsRepo
}

// captureCreate настраивает мок Create так, чтобы вернуть переданный турнир и
// сохранить его для проверок.
func captureCreate(repo *tournaments_repo.MockTournamentsRepo, captured *tournaments.TournamentModel) {
	repo.EXPECT().Create(gomock.Any(), gomock.Any()).DoAndReturn(
		func(t tournaments.TournamentModel, _ tournaments.TournamentProvider) (tournaments.TournamentModel, error) {
			*captured = t
			return t, nil
		},
	)
}

func TestTournamentRegistrar_Create(t *testing.T) {
	t.Run("rejects nonpositive overtime before provider lookup", func(t *testing.T) {
		for _, invalid := range []int{0, -1} {
			_, err := (&TournamentRegistrar{}).Create(CreateTournamentInput{OvertimeDuration: &invalid})
			require.ErrorContains(t, err, "overtime")
		}
	})

	t.Run("explicit dates take precedence over provider", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
		end := time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)

		// провайдер умеет отдавать даты, но они должны быть проигнорированы
		provider := fakePeriodProvider{
			start: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC),
			end:   time.Date(2099, 6, 1, 0, 0, 0, 0, time.UTC),
		}
		registrar, repo := newRegistrar(ctrl, provider)

		var captured tournaments.TournamentModel
		captureCreate(repo, &captured)

		overtime := 3
		_, err := registrar.Create(CreateTournamentInput{
			Name: "T", ProviderName: "API_BASKETBALL", Season: "2025",
			OvertimeDuration: &overtime,
			StartAt:          &start,
			EndAt:            &end,
		})

		require.NoError(t, err)
		assert.Equal(t, &overtime, captured.OvertimeDuration)
		assert.Equal(t, 40, captured.RegulationDuration)
		require.NotNil(t, captured.StartAt)
		require.NotNil(t, captured.EndAt)
		assert.Equal(t, start, *captured.StartAt)
		assert.Equal(t, end, *captured.EndAt)
	})

	t.Run("uses provider dates when no explicit dates given", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		pStart := time.Date(2025, 9, 30, 0, 0, 0, 0, time.UTC)
		pEnd := time.Date(2026, 5, 24, 0, 0, 0, 0, time.UTC)
		provider := fakePeriodProvider{start: pStart, end: pEnd}
		registrar, repo := newRegistrar(ctrl, provider)

		var captured tournaments.TournamentModel
		captureCreate(repo, &captured)

		_, err := registrar.Create(CreateTournamentInput{
			Name: "T", ProviderName: "API_BASKETBALL", Season: "2025",
		})

		require.NoError(t, err)
		require.NotNil(t, captured.StartAt)
		require.NotNil(t, captured.EndAt)
		assert.Equal(t, pStart, *captured.StartAt)
		assert.Equal(t, pEnd, *captured.EndAt)
	})

	t.Run("leaves dates empty when provider can't report period", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		registrar, repo := newRegistrar(ctrl, fakeStatsProvider{})

		var captured tournaments.TournamentModel
		captureCreate(repo, &captured)

		_, err := registrar.Create(CreateTournamentInput{
			Name: "T", ProviderName: "INFOBASKET", Season: "2025",
		})

		require.NoError(t, err)
		assert.Nil(t, captured.StartAt)
		assert.Nil(t, captured.EndAt)
		assert.Nil(t, captured.OvertimeDuration)
	})

	t.Run("leaves dates empty when provider returns an error", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		provider := fakePeriodProvider{err: errors.New("api down")}
		registrar, repo := newRegistrar(ctrl, provider)

		var captured tournaments.TournamentModel
		captureCreate(repo, &captured)

		_, err := registrar.Create(CreateTournamentInput{
			Name: "T", ProviderName: "API_BASKETBALL", Season: "2025",
		})

		require.NoError(t, err)
		assert.Nil(t, captured.StartAt)
		assert.Nil(t, captured.EndAt)
	})

	t.Run("returns error and skips persistence when provider config is invalid", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		// репозитории без ожиданий: любой их вызов провалит тест
		leaguesRepo := leagues_repo.NewMockLeaguesRepo(ctrl)
		tournamentsRepo := tournaments_repo.NewMockTournamentsRepo(ctrl)
		factory := stats_provider.NewMockStatsFactory(ctrl)
		factory.EXPECT().StatsProvider(gomock.Any(), gomock.Any()).Return(nil, errors.New("external id must be set"))
		factories := stats_provider.NewMockStatsFactories(ctrl)
		factories.EXPECT().ByName("API_BASKETBALL").Return(factory, nil)
		registrar := NewTournamentRegistrar(leaguesRepo, tournamentsRepo, factories)

		_, err := registrar.Create(CreateTournamentInput{Name: "T", ProviderName: "API_BASKETBALL"})

		require.Error(t, err)
	})

	t.Run("returns error and skips persistence when provider is unknown", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		// репозитории без ожиданий: любой их вызов провалит тест
		factories := stats_provider.NewMockStatsFactories(ctrl)
		factories.EXPECT().ByName("UNKNOWN").Return(nil, errors.New("unknown provider: UNKNOWN"))
		registrar := NewTournamentRegistrar(leagues_repo.NewMockLeaguesRepo(ctrl), tournaments_repo.NewMockTournamentsRepo(ctrl), factories)

		_, err := registrar.Create(CreateTournamentInput{Name: "T", ProviderName: "UNKNOWN"})

		require.EqualError(t, err, `create provider "UNKNOWN" returned error: unknown provider: UNKNOWN`)
	})

	t.Run("keeps explicit regulation duration", func(t *testing.T) {
		registrar, repo := newRegistrar(gomock.NewController(t), fakeStatsProvider{})
		var captured tournaments.TournamentModel
		captureCreate(repo, &captured)

		_, err := registrar.Create(CreateTournamentInput{Name: "T", ProviderName: "INFOBASKET", RegulationDuration: 32})

		require.NoError(t, err)
		assert.Equal(t, 32, captured.RegulationDuration)
	})

	t.Run("passes the same provider settings to factory and repository", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		external := "vbl"
		settings := tournaments.TournamentProvider{ProviderName: "SPORTOTEKA", ExternalId: &external, Params: []byte(`{"year":2025}`)}
		factory := stats_provider.NewMockStatsFactory(ctrl)
		factory.EXPECT().StatsProvider(settings, ports.PollOptions{}).Return(fakeStatsProvider{}, nil)
		factories := stats_provider.NewMockStatsFactories(ctrl)
		factories.EXPECT().ByName("SPORTOTEKA").Return(factory, nil)
		leaguesRepo := leagues_repo.NewMockLeaguesRepo(ctrl)
		leaguesRepo.EXPECT().FirstOrCreate(gomock.Any())
		tournamentsRepo := tournaments_repo.NewMockTournamentsRepo(ctrl)
		tournamentsRepo.EXPECT().Create(gomock.Any(), settings)

		_, err := NewTournamentRegistrar(leaguesRepo, tournamentsRepo, factories).Create(CreateTournamentInput{
			Name: "T", ProviderName: "SPORTOTEKA", ExternalId: &external, Params: &map[string]any{"year": 2025},
		})

		require.NoError(t, err)
	})
}
