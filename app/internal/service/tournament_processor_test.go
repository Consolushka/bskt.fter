package service

import (
	"IMP/app/internal/adapters/games_repo"
	"IMP/app/internal/adapters/players_repo"
	"IMP/app/internal/adapters/stats_provider"
	"IMP/app/internal/adapters/teams_repo"
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/players"
	"IMP/app/internal/core/teams"
	"IMP/app/internal/core/tournaments"
	"IMP/app/internal/ports"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	composite_logger "github.com/Consolushka/golang.composite_logger/pkg"
	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewTournamentProcessor(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockPersistence := NewMockPersistenceServiceInterface(ctrl)
	mockStatsProvider := newStatsMock(t, ctrl, "ESPN_NBA")
	mockPlayersRepo := players_repo.NewMockPlayersRepo(ctrl)
	mockTeamsRepo := teams_repo.NewMockTeamsRepo(ctrl)
	mockGamesRepo := games_repo.NewMockGamesRepo(ctrl)

	mockAggregator := ports.NewMockAggregator(ctrl)
	processor := NewTournamentProcessor(mockStatsProvider, mockPersistence, mockPlayersRepo, mockTeamsRepo, mockGamesRepo, mockAggregator, tournaments.TournamentModel{
		Id:       12,
		Provider: tournaments.TournamentProvider{ProviderName: "ESPN_NBA"},
	})

	assert.NotNil(t, processor)
	assert.Equal(t, uint(12), processor.tournament.Id)
	assert.Equal(t, mockPersistence, processor.persistenceService)
	assert.Equal(t, mockStatsProvider, processor.statsProvider)
	assert.Equal(t, mockPlayersRepo, processor.playersRepo)
	assert.Equal(t, mockTeamsRepo, processor.teamsRepo)
	assert.Equal(t, mockGamesRepo, processor.gamesRepo)
	assert.Equal(t, "ESPN_NBA", processor.source.Scope())
}

// TestTournamentProcessor_GameDuration проверяет длительность при дополнении статистики и сохранении матча.
func TestTournamentProcessor_GameDuration(t *testing.T) {
	three, five := 3, 5
	for _, tc := range []struct {
		name          string
		regulation    int
		overtime      *int
		periods, want int
	}{
		{"custom regulation and two overtimes", 32, &three, 6, 38},
		{"legacy NBA without regulation", 0, &five, 5, 53},
		{"untimed overtime skips only tied game", 40, nil, 4, 40},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			stats := newStatsMock(t, ctrl, "API_NBA")
			gamesRepo := games_repo.NewMockGamesRepo(ctrl)
			teamsRepo := teams_repo.NewMockTeamsRepo(ctrl)
			persistence := NewMockPersistenceServiceInterface(ctrl)
			aggregator := ports.NewMockAggregator(ctrl)
			tournament := tournaments.TournamentModel{
				Id: 7, RegulationDuration: tc.regulation, OvertimeDuration: tc.overtime,
				Provider: tournaments.TournamentProvider{ProviderName: "API_NBA"},
			}
			game := providerGame(0, 0)
			game.Periods = tc.periods
			input := []games.GameStatEntity{game}
			if tc.overtime == nil {
				skipped := providerGame(11, 12)
				skipped.ExternalGameId = "6"
				skipped.Periods = 5
				input = []games.GameStatEntity{skipped, game}
			}
			stats.EXPECT().GetGamesStatsByPeriod(gomock.Any(), gomock.Any()).Return(input, nil)
			expectTeamsFoundByName(teamsRepo, "LAL", "BOS", 1)
			gamesRepo.EXPECT().Exists(gomock.Any()).Return(false, nil)
			stats.EXPECT().EnrichGameStats(gomock.Any()).DoAndReturn(func(game games.GameStatEntity) (games.GameStatEntity, error) {
				assert.Equal(t, tc.want, game.GameModel.Duration)
				return game, nil
			})
			persistence.EXPECT().SaveGame(gomock.Any(), testSource(t, "API_NBA")).Do(func(game games.GameStatEntity, _ ports.StatsSource) {
				assert.Equal(t, "5", game.ExternalGameId)
				assert.Equal(t, tc.want, game.GameModel.Duration)
			}).Return(true, nil)
			aggregator.EXPECT().NotifyGameImported(tournament.Id).Return(nil)
			processor := NewTournamentProcessor(stats, persistence, players_repo.NewMockPlayersRepo(ctrl), teamsRepo, gamesRepo, aggregator, tournament)
			rec := recordWarnings(t)
			count, err := processor.ProcessByPeriod(time.Time{}, time.Time{})
			require.NoError(t, err)
			assert.Equal(t, 1, count)
			warnings := rec.entries("Game skipped")
			if tc.overtime == nil {
				require.Len(t, warnings, 1)
				assert.Equal(t, "6", warnings[0]["externalGameId"])
				assert.Equal(t, 5, warnings[0]["periods"])
				assert.Equal(t, "untimed overtime", warnings[0]["reason"])
			} else {
				assert.Empty(t, warnings)
			}
		})
	}
}

func TestTournamentProcessor_ProcessByPeriod(t *testing.T) {
	from := time.Date(2026, 2, 14, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 2, 14, 23, 59, 59, 0, time.UTC)

	t.Run("returns error when stats provider fails", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		mockPersistence := NewMockPersistenceServiceInterface(ctrl)
		mockStats := newStatsMock(t, ctrl, "API_NBA")
		mockPlayers := players_repo.NewMockPlayersRepo(ctrl)
		mockTeams := teams_repo.NewMockTeamsRepo(ctrl)
		mockGames := games_repo.NewMockGamesRepo(ctrl)

		mockStats.EXPECT().GetGamesStatsByPeriod(from, to).Return(nil, errors.New("stats provider error"))

		mockAggregator := ports.NewMockAggregator(ctrl)
		processor := NewTournamentProcessor(mockStats, mockPersistence, mockPlayers, mockTeams, mockGames, mockAggregator, tournaments.TournamentModel{Id: 1})
		count, err := processor.ProcessByPeriod(from, to)

		require.ErrorContains(t, err, "stats provider error")
		assert.Equal(t, 0, count)
	})

}

// TestProcessorSkipsOnlyInvalidGame проверяет отказ от одной игры и сохранение следующей.
func TestProcessorSkipsOnlyInvalidGame(t *testing.T) {
	for _, stage := range []string{"existing", "conflict", "enrich", "missing home", "missing away", "read players", "timeout", "wrong date", "empty name", "save", "raced", "ambiguous"} {
		t.Run(stage, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			stats := newStatsMock(t, ctrl, "ESPN_NBA")
			gr := games_repo.NewMockGamesRepo(ctrl)
			tr := teams_repo.NewMockTeamsRepo(ctrl)
			pr := players_repo.NewMockPlayersRepo(ctrl)
			persistence := NewMockPersistenceServiceInterface(ctrl)
			aggregator := ports.NewMockAggregator(ctrl)
			tournament := tournaments.TournamentModel{Id: 3, Name: "Final", Provider: tournaments.TournamentProvider{ProviderName: "ESPN_NBA"}}
			tournament.League.Name = "League"
			processor := NewTournamentProcessor(stats, persistence, pr, tr, gr, aggregator, tournament)
			first, second := saveInput(), saveInput()
			first.RetryDateUTC = first.GameModel.ScheduledAt.AddDate(0, 0, -1)
			setFirstPlayerData(&first, stage)
			second.ExternalGameId = "5"
			stats.EXPECT().GetGamesStatsByPeriod(gomock.Any(), gomock.Any()).Return([]games.GameStatEntity{first, second}, nil)
			expectTeamsFoundByName(tr, "A", "B", 2)
			enrich := func(g games.GameStatEntity) (games.GameStatEntity, error) { return g, nil }
			ids := []string{"2", "1"}
			existing := stage == "existing" || stage == "conflict"
			gr.EXPECT().Exists(gomock.Any()).Return(existing, nil)
			switch stage {
			case "existing", "conflict":
				var identity games.GameIdentity
				if stage == "conflict" {
					identity.AwayTeamId = 99
				}
				gr.EXPECT().GetIdentity(gomock.Any()).Return(identity, nil)
			case "enrich":
				stats.EXPECT().EnrichGameStats(gomock.Any()).Return(games.GameStatEntity{}, errors.New("secret body"))
			default:
				stats.EXPECT().EnrichGameStats(gomock.Any()).DoAndReturn(enrich)
				switch stage {
				case "missing home", "missing away":
				case "read players":
					pr.EXPECT().ListByExternalIds("ESPN_NBA", ids).Return(nil, errors.New("secret body"))
				case "timeout", "wrong date", "empty name":
					pr.EXPECT().ListByExternalIds("ESPN_NBA", ids)
					var bio players.PlayerBioEntity
					var err error
					if stage == "timeout" {
						err = context.DeadlineExceeded
					}
					if stage == "wrong date" {
						bio.BirthDate = first.RetryDateUTC
					}
					stats.EXPECT().GetPlayerBio("2").Return(bio, err)
				case "raced", "save", "ambiguous":
					pr.EXPECT().ListByExternalIds("ESPN_NBA", ids).Return(map[string]players.PlayerModel{"1": {}, "2": {}}, nil)
					var err error
					if stage == "save" {
						err = errors.New("storage failed")
					}
					if stage == "ambiguous" {
						err = &AmbiguousPlayerError{Reason: "namesakes", ExternalIDs: ids}
					}
					persistence.EXPECT().SaveGame(gomock.Any(), testSource(t, "ESPN_NBA")).Return(false, err)
				}
			}
			gr.EXPECT().Exists(gomock.Any()).Return(false, nil)
			stats.EXPECT().EnrichGameStats(gomock.Any()).DoAndReturn(enrich)
			pr.EXPECT().ListByExternalIds("ESPN_NBA", ids).Return(map[string]players.PlayerModel{"1": {}}, nil)
			stats.EXPECT().GetPlayerBio("2").Return(players.PlayerBioEntity{FullName: " ", BirthDate: first.GameModel.ScheduledAt}, nil)
			persistence.EXPECT().SaveGame(gomock.Any(), testSource(t, "ESPN_NBA")).DoAndReturn(func(game games.GameStatEntity, _ ports.StatsSource) (bool, error) {
				require.Equal(t, "5", game.ExternalGameId)
				require.Equal(t, "Zed", game.HomeTeamStat.PlayerStats[0].PlayerModel.FullName)
				require.Equal(t, first.GameModel.ScheduledAt, game.HomeTeamStat.PlayerStats[0].PlayerModel.BirthDate)
				return true, nil
			})
			aggregator.EXPECT().NotifyGameImported(uint(3)).Return(errors.New("webhook failed"))
			rec := recordWarnings(t)
			count, err := processor.ProcessByPeriod(time.Time{}, time.Time{})
			require.NoError(t, err)
			require.Equal(t, 1, count)
			skipped := append(rec.entries("Game skipped"), rec.entries("Game deferred: ambiguous player")...)
			if stage == "existing" || stage == "raced" {
				require.Empty(t, skipped)
				return
			}
			require.Len(t, skipped, 1)
			require.NotContains(t, fmt.Sprint(skipped), "secret body")
			for key, value := range map[string]any{"externalGameId": "4", "retryDateUTC": "2025-12-31", "league": "League", "tournamentName": "Final", "title": "A - B"} {
				require.Equal(t, value, skipped[0][key])
			}
			if stage == "missing home" {
				require.Len(t, rec.entries("Game skipped\nhttps://site.api.espn.com/apis/site/v2/sports/basketball/nba/summary?event=4"), 1)
				require.Equal(t, 0, skipped[0]["homePlayers"])
				require.Equal(t, 1, skipped[0]["awayPlayers"])
			}
		})
	}
}

// TestProcessorInvalidInput проверяет отказ до создания команды и поиска игры.
func TestProcessorInvalidInput(t *testing.T) {
	ctrl := gomock.NewController(t)
	stats := newStatsMock(t, ctrl, teamsScope)
	tr := teams_repo.NewMockTeamsRepo(ctrl)
	gamesList := []games.GameStatEntity{saveInput(), saveInput(), saveInput(), saveInput()}
	gamesList[0].GameModel.ScheduledAt = time.Time{}
	gamesList[1].ExternalGameId = ""
	gamesList[2].HomeTeamStat.TeamModel.Name = " "
	gamesList[3].AwayTeamStat.TeamModel.Name = ""
	gamesList[3].AwayTeamExternalId = 99
	tr.EXPECT().FindByExternalId(teamsScope, 99)
	stats.EXPECT().GetGamesStatsByPeriod(gomock.Any(), gomock.Any()).Return(gamesList, nil)
	processor := NewTournamentProcessor(stats, nil, nil, tr, nil, nil, teamsTournament)
	rec := recordWarnings(t)
	n, err := processor.ProcessByPeriod(time.Time{}, time.Time{})
	require.NoError(t, err)
	require.Zero(t, n)
	require.Len(t, rec.entries("Game skipped"), 4)
}

// TestProcessorRepeatedID проверяет повтор номера независимо от стороны и источника.
func TestProcessorRepeatedID(t *testing.T) {
	for _, scope := range []string{"API_NBA", "API_BASKETBALL", "ESPN_NBA", "SPORTOTEKA", "INFOBASKET:reg"} {
		for _, side := range []string{"home", "away", "both"} {
			game := saveInput()
			home, away := &game.HomeTeamStat, &game.AwayTeamStat
			switch side {
			case "home":
				home.PlayerStats = append(home.PlayerStats, home.PlayerStats[0])
			case "away":
				away.PlayerStats = append(away.PlayerStats, away.PlayerStats[0])
			default:
				away.PlayerStats[0].PlayerExternalId = "2"
			}
			processor := TournamentProcessor{source: testSource(t, scope)}
			require.ErrorContains(t, processor.discoverAndIngestPlayers(&game), "duplicate player ID")
		}
	}
}

// TestProcessorSkipsUnneededBio проверяет, что решение о карточке принимает провайдер, даже когда даты рождения нет.
func TestProcessorSkipsUnneededBio(t *testing.T) {
	ctrl := gomock.NewController(t)
	stats := stats_provider.NewMockStatsProvider(ctrl)
	stats.EXPECT().NeedsBio(gomock.Any()).Return(false).Times(2)
	pr := players_repo.NewMockPlayersRepo(ctrl)
	pr.EXPECT().ListByExternalIds("ESPN_NBA", []string{"2", "1"})
	processor := TournamentProcessor{source: testSource(t, "ESPN_NBA"), statsProvider: stats, playersRepo: pr}
	game := saveInput()

	// Для GetPlayerBio нет ожидания, поэтому его вызов уронит тест.
	require.NoError(t, processor.discoverAndIngestPlayers(&game))
}

// testSource возвращает настоящие правила источника: сеть и ключи для них не нужны.
func testSource(t *testing.T, scope string) ports.StatsSource {
	t.Helper()
	source, err := stats_provider.NewSources().ByScope(scope)
	require.NoError(t, err)
	return source
}

// newStatsMock подменяет запросы, а правила берёт у настоящего провайдера этого источника.
func newStatsMock(t *testing.T, ctrl *gomock.Controller, scope string) *stats_provider.MockStatsProvider {
	t.Helper()
	name, host, _ := strings.Cut(scope, ":")
	factory, err := stats_provider.NewRegistry(pollTestConfig()).ByName(name)
	require.NoError(t, err)
	external := "12"
	provider, err := factory.StatsProvider(tournaments.TournamentProvider{
		ExternalId: &external, Params: fmt.Appendf(nil, `{"leadHost":%q,"year":2026}`, host),
	}, ports.PollOptions{})
	require.NoError(t, err)

	stats := stats_provider.NewMockStatsProvider(ctrl)
	stats.EXPECT().Source().Return(testSource(t, scope)).AnyTimes()
	stats.EXPECT().RegulationMinutes().DoAndReturn(provider.RegulationMinutes).AnyTimes()
	stats.EXPECT().NeedsBio(gomock.Any()).DoAndReturn(provider.NeedsBio).AnyTimes()
	return stats
}

type warningsRecorder struct {
	mu        sync.Mutex
	warnings  []map[string]interface{}
	byMessage map[string][]map[string]interface{}
}

func (r *warningsRecorder) InitLogger() composite_logger.Logger         { return r }
func (r *warningsRecorder) Info(msg string, ctx map[string]interface{}) { r.record(msg, ctx) }

// Считаем только предупреждение о датах: чужой warning не должен выдавать себя за него.
func (r *warningsRecorder) Warn(msg string, ctx map[string]interface{}) {
	r.record(msg, ctx)
	if strings.Contains(msg, "Imported game is scheduled outside tournament dates") {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.warnings = append(r.warnings, ctx)
	}
}
func (r *warningsRecorder) Error(msg string, ctx map[string]interface{}) { r.record(msg, ctx) }
func (r *warningsRecorder) Fatal(string, map[string]interface{})         {}

// Логгер дописывает перед сообщением уровень («[INFO] …»), а тесты ищут записи по самому тексту.
func (r *warningsRecorder) record(msg string, ctx map[string]interface{}) {
	if _, text, ok := strings.Cut(msg, "] "); ok {
		msg = text
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.byMessage[msg] = append(r.byMessage[msg], ctx)
	if title, _, ok := strings.Cut(msg, "\n"); ok {
		r.byMessage[title] = append(r.byMessage[title], ctx)
	}
}

func (r *warningsRecorder) entries(msg string) []map[string]interface{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	if msg == "dates" {
		return r.warnings
	}
	return r.byMessage[msg]
}

func recordWarnings(t *testing.T) *warningsRecorder {
	recorder := &warningsRecorder{byMessage: map[string][]map[string]interface{}{}}
	composite_logger.Init(recorder)
	t.Cleanup(func() { composite_logger.Init() })
	return recorder
}

func TestTournamentProcessor_ProcessByPeriod_WarnsAboutGamesOutsideTournamentDates(t *testing.T) {
	startAt := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	endAt := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	insideDates := time.Date(2026, 3, 1, 19, 0, 0, 0, time.UTC)
	afterEnd := endAt.AddDate(0, 1, 15)
	beforeStart := startAt.AddDate(0, 0, -3)

	cases := []struct {
		name             string
		scheduledAt      []time.Time
		exists           bool
		saveErr          error
		expectedWarnings int
	}{
		{name: "game inside dates gives no warning", scheduledAt: []time.Time{insideDates}, expectedWarnings: 0},
		{name: "game after end gives warning", scheduledAt: []time.Time{afterEnd}, expectedWarnings: 1},
		{name: "game before start gives warning", scheduledAt: []time.Time{beforeStart}, expectedWarnings: 1},
		{name: "several games outside dates give one warning per poll", scheduledAt: []time.Time{beforeStart, insideDates, afterEnd, afterEnd}, expectedWarnings: 1},
		{name: "already imported game gives no warning", scheduledAt: []time.Time{afterEnd}, exists: true, expectedWarnings: 0},
		{name: "game that failed to save gives no warning", scheduledAt: []time.Time{afterEnd}, saveErr: errors.New("save error"), expectedWarnings: 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			gameEntities := make([]games.GameStatEntity, 0, len(tc.scheduledAt))
			for _, scheduledAt := range tc.scheduledAt {
				game := providerGame(0, 0)
				game.GameModel.ScheduledAt = scheduledAt
				gameEntities = append(gameEntities, game)
			}

			mockStats := newStatsMock(t, ctrl, teamsScope)
			mockStats.EXPECT().GetGamesStatsByPeriod(gomock.Any(), gomock.Any()).Return(gameEntities, nil)
			mockTeams := teams_repo.NewMockTeamsRepo(ctrl)
			expectTeamsFoundByName(mockTeams, "LAL", "BOS", len(gameEntities))
			mockStats.EXPECT().EnrichGameStats(gomock.Any()).DoAndReturn(func(game games.GameStatEntity) (games.GameStatEntity, error) {
				return game, nil
			}).AnyTimes()
			mockGames := games_repo.NewMockGamesRepo(ctrl)
			mockGames.EXPECT().Exists(gomock.Any()).Return(tc.exists, nil).AnyTimes()
			mockPersistence := NewMockPersistenceServiceInterface(ctrl)
			if tc.exists {
				mockGames.EXPECT().GetIdentity(gomock.Any()).Times(len(gameEntities))
			} else {
				mockPersistence.EXPECT().SaveGame(gomock.Any(), testSource(t, teamsScope)).Return(tc.saveErr == nil, tc.saveErr).Times(len(gameEntities))
			}
			mockAggregator := ports.NewMockAggregator(ctrl)
			mockAggregator.EXPECT().NotifyGameImported(uint(5)).Return(nil).AnyTimes()

			recorder := recordWarnings(t)
			tournament := tournaments.TournamentModel{Id: 5, Provider: teamsTournament.Provider, Name: "NBA 2025-2026", StartAt: &startAt, EndAt: &endAt}
			processor := NewTournamentProcessor(mockStats, mockPersistence, players_repo.NewMockPlayersRepo(ctrl), mockTeams, mockGames, mockAggregator, tournament)

			_, err := processor.ProcessByPeriod(startAt, endAt)

			require.NoError(t, err)
			assert.Len(t, recorder.entries("dates"), tc.expectedWarnings)
			assert.Equal(t, time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC), *tournament.StartAt)
			assert.Equal(t, time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), *tournament.EndAt)
		})
	}

	t.Run("warning names tournament, its dates and game date", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		defer ctrl.Finish()

		game := providerGame(0, 0)
		game.GameModel.ScheduledAt = afterEnd

		mockStats := newStatsMock(t, ctrl, teamsScope)
		mockStats.EXPECT().GetGamesStatsByPeriod(gomock.Any(), gomock.Any()).Return([]games.GameStatEntity{game}, nil)
		mockTeams := teams_repo.NewMockTeamsRepo(ctrl)
		expectTeamsFoundByName(mockTeams, "LAL", "BOS", 1)
		mockStats.EXPECT().EnrichGameStats(gomock.Any()).DoAndReturn(func(g games.GameStatEntity) (games.GameStatEntity, error) { return g, nil })
		mockGames := games_repo.NewMockGamesRepo(ctrl)
		mockGames.EXPECT().Exists(gomock.Any()).Return(false, nil)
		mockPersistence := NewMockPersistenceServiceInterface(ctrl)
		mockPersistence.EXPECT().SaveGame(gomock.Any(), testSource(t, teamsScope)).Return(true, nil)
		mockAggregator := ports.NewMockAggregator(ctrl)
		mockAggregator.EXPECT().NotifyGameImported(uint(5)).Return(nil)

		recorder := recordWarnings(t)
		tournament := tournaments.TournamentModel{Id: 5, Provider: teamsTournament.Provider, Name: "NBA 2025-2026", StartAt: &startAt, EndAt: &endAt}
		processor := NewTournamentProcessor(mockStats, mockPersistence, players_repo.NewMockPlayersRepo(ctrl), mockTeams, mockGames, mockAggregator, tournament)

		_, err := processor.ProcessByPeriod(startAt, endAt)

		require.NoError(t, err)
		require.Len(t, recorder.entries("dates"), 1)
		assert.Equal(t, uint(5), recorder.entries("dates")[0]["tournamentId"])
		assert.Equal(t, "NBA 2025-2026", recorder.entries("dates")[0]["tournamentName"])
		assert.Equal(t, &startAt, recorder.entries("dates")[0]["startAt"])
		assert.Equal(t, &endAt, recorder.entries("dates")[0]["endAt"])
		assert.Equal(t, "LAL - BOS", recorder.entries("dates")[0]["title"])
		assert.Equal(t, afterEnd, recorder.entries("dates")[0]["scheduledAt"])
	})
}

// expectTeamsFoundByName ожидает поиск команд по имени для каждой игры: первой ищется команда хозяев, второй — гостей.
func expectTeamsFoundByName(mockTeams *teams_repo.MockTeamsRepo, homeAlias, awayAlias string, gamesCount int) {
	calls := 0
	mockTeams.EXPECT().FirstOrCreate(gomock.Any()).DoAndReturn(func(teams.TeamModel) (teams.TeamModel, bool, error) {
		calls++
		if calls%2 == 1 {
			return teams.TeamModel{Id: 1, Alias: homeAlias}, false, nil
		}
		return teams.TeamModel{Id: 2, Alias: awayAlias}, false, nil
	}).Times(2 * gamesCount)
}

const (
	homeExternalId = 31856
	awayExternalId = 3277
	teamsScope     = "INFOBASKET:reg"
)

var teamsTournament = tournaments.TournamentModel{Id: 7, Provider: tournaments.TournamentProvider{ProviderName: teamsScope}}

// providerGame — игра в том виде, в каком её отдаёт провайдер: с обрезанным сокращением гостей в названии.
func providerGame(homeId, awayId int) games.GameStatEntity {
	return games.GameStatEntity{
		Periods:            4,
		ExternalGameId:     "5",
		GameModel:          games.GameModel{Title: "UNIT - BK \"Ta", ScheduledAt: time.Date(2026, 2, 14, 19, 0, 0, 0, time.UTC)},
		HomeTeamExternalId: homeId,
		AwayTeamExternalId: awayId,
		HomeTeamStat:       teams.TeamStatEntity{PlayerStats: []players.PlayerStatisticEntity{{PlayerModel: players.PlayerModel{FullName: "A", BirthDate: time.Unix(100, 0)}}}, TeamModel: teams.TeamModel{Name: "UNICS", HomeTown: "Kazan", Alias: "UNIT"}},
		AwayTeamStat:       teams.TeamStatEntity{PlayerStats: []players.PlayerStatisticEntity{{PlayerModel: players.PlayerModel{FullName: "B", BirthDate: time.Unix(200, 0)}}}, TeamModel: teams.TeamModel{Name: "BK \"Tambov\"", HomeTown: "Tambov", Alias: "BK \"Ta"}},
	}
}

// savingRun — опрос одной новой игры, которая доходит до сохранения; запоминает, с каким названием
// проверялось существование игры и что ушло на сохранение.
type savingRun struct {
	processor    *TournamentProcessor
	teams        *teams_repo.MockTeamsRepo
	checkedTitle string
	saved        games.GameStatEntity
}

func newSavingRun(t *testing.T, game games.GameStatEntity) *savingRun {
	ctrl := gomock.NewController(t)
	run := &savingRun{teams: teams_repo.NewMockTeamsRepo(ctrl)}

	mockStats := newStatsMock(t, ctrl, teamsScope)
	mockStats.EXPECT().GetGamesStatsByPeriod(gomock.Any(), gomock.Any()).Return([]games.GameStatEntity{game}, nil)
	mockStats.EXPECT().EnrichGameStats(gomock.Any()).DoAndReturn(func(g games.GameStatEntity) (games.GameStatEntity, error) {
		return g, nil
	})
	mockGames := games_repo.NewMockGamesRepo(ctrl)
	mockGames.EXPECT().Exists(gomock.Any()).DoAndReturn(func(m games.GameModel) (bool, error) {
		run.checkedTitle = m.Title
		return false, nil
	})
	mockPersistence := NewMockPersistenceServiceInterface(ctrl)
	mockPersistence.EXPECT().SaveGame(gomock.Any(), testSource(t, teamsScope)).DoAndReturn(func(g games.GameStatEntity, _ ports.StatsSource) (bool, error) {
		run.saved = g
		return true, nil
	})
	mockAggregator := ports.NewMockAggregator(ctrl)
	mockAggregator.EXPECT().NotifyGameImported(teamsTournament.Id).Return(nil)

	run.processor = NewTournamentProcessor(mockStats, mockPersistence, players_repo.NewMockPlayersRepo(ctrl), run.teams, mockGames, mockAggregator, teamsTournament)
	return run
}

func (r *savingRun) process(t *testing.T) {
	count, err := r.processor.ProcessByPeriod(time.Time{}, time.Time{})
	require.NoError(t, err)
	require.Equal(t, 1, count)
}

func TestTournamentProcessor_ProcessByPeriod_BuildsTitleFromStoredAliases(t *testing.T) {
	run := newSavingRun(t, providerGame(homeExternalId, awayExternalId))
	run.teams.EXPECT().FindByExternalId(teamsScope, homeExternalId).Return(teams.TeamModel{Id: 1, Alias: "UNIT"}, true, nil)
	run.teams.EXPECT().FindByExternalId(teamsScope, awayExternalId).Return(teams.TeamModel{Id: 2, Alias: "TAMBOV"}, true, nil)

	run.process(t)

	assert.Equal(t, "UNIT - TAMBOV", run.checkedTitle)
	assert.Equal(t, "UNIT - TAMBOV", run.saved.GameModel.Title)
}

func TestTournamentProcessor_ProcessByPeriod_ResolvesTeamByExternalId(t *testing.T) {
	storedHome := teams.TeamModel{Id: 11, Name: "UNICS Kazan", HomeTown: "Kazan", Alias: "UNIT"}
	storedAway := teams.TeamModel{Id: 12, Name: "Tambov", HomeTown: "Tambov", Alias: "TAMBOV"}
	run := newSavingRun(t, providerGame(homeExternalId, awayExternalId))
	run.teams.EXPECT().FindByExternalId(teamsScope, homeExternalId).Return(storedHome, true, nil)
	run.teams.EXPECT().FindByExternalId(teamsScope, awayExternalId).Return(storedAway, true, nil)

	run.process(t)

	assert.Equal(t, storedHome, run.saved.HomeTeamStat.TeamModel)
	assert.Equal(t, storedAway, run.saved.AwayTeamStat.TeamModel)
}

// expectLinkByName ожидает, что команду не нашли по id провайдера, нашли или создали по имени
// и связали с id; повторное чтение связи возвращает linked.
func expectLinkByName(mockTeams *teams_repo.MockTeamsRepo, externalId int, candidate, byName teams.TeamModel, created bool, linked teams.TeamModel) {
	gomock.InOrder(
		mockTeams.EXPECT().FindByExternalId(teamsScope, externalId).Return(teams.TeamModel{}, false, nil),
		mockTeams.EXPECT().FirstOrCreate(candidate).Return(byName, created, nil),
		mockTeams.EXPECT().LinkExternalId(teamsScope, externalId, byName.Id).Return(nil),
		mockTeams.EXPECT().FindByExternalId(teamsScope, externalId).Return(linked, true, nil),
	)
}

func TestTournamentProcessor_ProcessByPeriod_LinksExistingTeamFoundByName(t *testing.T) {
	game := providerGame(homeExternalId, awayExternalId)
	home := teams.TeamModel{Id: 1, Name: "UNICS", Alias: "UNIT"}
	away := teams.TeamModel{Id: 2, Name: "BK \"Tambov\"", Alias: "TAMBOV"}
	run := newSavingRun(t, game)
	expectLinkByName(run.teams, homeExternalId, game.HomeTeamStat.TeamModel, home, false, home)
	expectLinkByName(run.teams, awayExternalId, game.AwayTeamStat.TeamModel, away, false, away)
	recorder := recordWarnings(t)

	run.process(t)

	assert.Equal(t, "UNIT - TAMBOV", run.saved.GameModel.Title)
	assert.Empty(t, recorder.entries("New team created"))
	linkedLogs := recorder.entries("Team linked to provider id")
	require.Len(t, linkedLogs, 2)
	assert.Equal(t, map[string]interface{}{"teamId": uint(1), "scope": teamsScope, "externalId": homeExternalId}, linkedLogs[0])
	assert.Equal(t, map[string]interface{}{"teamId": uint(2), "scope": teamsScope, "externalId": awayExternalId}, linkedLogs[1])
}

func TestTournamentProcessor_ProcessByPeriod_CreatesAndLinksNewTeam(t *testing.T) {
	game := providerGame(homeExternalId, awayExternalId)
	home := teams.TeamModel{Id: 41, Name: "UNICS", HomeTown: "Kazan", Alias: "UNI"}
	away := teams.TeamModel{Id: 42, Name: "BK \"Tambov\"", HomeTown: "Tambov", Alias: "TAM"}
	run := newSavingRun(t, game)
	expectLinkByName(run.teams, homeExternalId, game.HomeTeamStat.TeamModel, home, true, home)
	expectLinkByName(run.teams, awayExternalId, game.AwayTeamStat.TeamModel, away, true, away)
	recorder := recordWarnings(t)

	run.process(t)

	assert.Equal(t, "UNI - TAM", run.saved.GameModel.Title)
	assert.Empty(t, recorder.entries("Team linked to provider id"))
	createdLogs := recorder.entries("New team created")
	require.Len(t, createdLogs, 2)
	assert.Equal(t, map[string]interface{}{
		"teamId": uint(41), "name": "UNICS", "homeTown": "Kazan", "alias": "UNI",
		"scope": teamsScope, "externalId": homeExternalId, "tournamentId": teamsTournament.Id,
	}, createdLogs[0])
	assert.Equal(t, map[string]interface{}{
		"teamId": uint(42), "name": "BK \"Tambov\"", "homeTown": "Tambov", "alias": "TAM",
		"scope": teamsScope, "externalId": awayExternalId, "tournamentId": teamsTournament.Id,
	}, createdLogs[1])
}

func TestTournamentProcessor_ProcessByPeriod_UsesTeamStoredInLinkAfterRace(t *testing.T) {
	game := providerGame(homeExternalId, awayExternalId)
	byName := teams.TeamModel{Id: 50, Name: "UNICS", Alias: "UNICS"}
	linkedByOtherWorker := teams.TeamModel{Id: 1, Name: "UNICS Kazan", Alias: "UNIT"}
	run := newSavingRun(t, game)
	expectLinkByName(run.teams, homeExternalId, game.HomeTeamStat.TeamModel, byName, false, linkedByOtherWorker)
	run.teams.EXPECT().FindByExternalId(teamsScope, awayExternalId).Return(teams.TeamModel{Id: 2, Alias: "TAMBOV"}, true, nil)

	run.process(t)

	assert.Equal(t, "UNIT - TAMBOV", run.checkedTitle)
	assert.Equal(t, linkedByOtherWorker, run.saved.HomeTeamStat.TeamModel)
}

func TestTournamentProcessor_ProcessByPeriod_SkipsLinkWithoutExternalId(t *testing.T) {
	game := providerGame(0, 0)
	run := newSavingRun(t, game)
	gomock.InOrder(
		run.teams.EXPECT().FirstOrCreate(game.HomeTeamStat.TeamModel).Return(teams.TeamModel{Id: 1, Alias: "UNIT"}, false, nil),
		run.teams.EXPECT().FirstOrCreate(game.AwayTeamStat.TeamModel).Return(teams.TeamModel{Id: 2, Alias: "TAMBOV"}, false, nil),
	)

	run.process(t)

	assert.Equal(t, "UNIT - TAMBOV", run.saved.GameModel.Title)
}

func TestTournamentProcessor_ProcessByPeriod_ReturnsErrorWhenTeamLookupFails(t *testing.T) {
	repoErr := errors.New("teams repo error")
	game := providerGame(homeExternalId, awayExternalId)
	home := teams.TeamModel{Id: 1, Name: "UNICS", Alias: "UNIT"}

	cases := []struct {
		name        string
		setup       func(*teams_repo.MockTeamsRepo)
		checkLogged bool
	}{
		{
			name: "home team lookup by external id fails",
			setup: func(m *teams_repo.MockTeamsRepo) {
				m.EXPECT().FindByExternalId(teamsScope, homeExternalId).Return(teams.TeamModel{}, false, repoErr)
			},
			checkLogged: true,
		},
		{
			name: "away team lookup by external id fails",
			setup: func(m *teams_repo.MockTeamsRepo) {
				m.EXPECT().FindByExternalId(teamsScope, homeExternalId).Return(home, true, nil)
				m.EXPECT().FindByExternalId(teamsScope, awayExternalId).Return(teams.TeamModel{}, false, repoErr)
			},
		},
		{
			name: "lookup by name fails",
			setup: func(m *teams_repo.MockTeamsRepo) {
				m.EXPECT().FindByExternalId(teamsScope, homeExternalId).Return(teams.TeamModel{}, false, nil)
				m.EXPECT().FirstOrCreate(gomock.Any()).Return(teams.TeamModel{}, false, repoErr)
			},
		},
		{
			name: "link fails",
			setup: func(m *teams_repo.MockTeamsRepo) {
				m.EXPECT().FindByExternalId(teamsScope, homeExternalId).Return(teams.TeamModel{}, false, nil)
				m.EXPECT().FirstOrCreate(gomock.Any()).Return(home, false, nil)
				m.EXPECT().LinkExternalId(teamsScope, homeExternalId, home.Id).Return(repoErr)
			},
		},
		{
			name: "reading link after insert fails",
			setup: func(m *teams_repo.MockTeamsRepo) {
				gomock.InOrder(
					m.EXPECT().FindByExternalId(teamsScope, homeExternalId).Return(teams.TeamModel{}, false, nil),
					m.EXPECT().FirstOrCreate(gomock.Any()).Return(home, false, nil),
					m.EXPECT().LinkExternalId(teamsScope, homeExternalId, home.Id).Return(nil),
					m.EXPECT().FindByExternalId(teamsScope, homeExternalId).Return(teams.TeamModel{}, false, repoErr),
				)
			},
		},
		{
			name: "link is not found after insert",
			setup: func(m *teams_repo.MockTeamsRepo) {
				gomock.InOrder(
					m.EXPECT().FindByExternalId(teamsScope, homeExternalId).Return(teams.TeamModel{}, false, nil),
					m.EXPECT().FirstOrCreate(gomock.Any()).Return(home, false, nil),
					m.EXPECT().LinkExternalId(teamsScope, homeExternalId, home.Id).Return(nil),
					m.EXPECT().FindByExternalId(teamsScope, homeExternalId).Return(teams.TeamModel{}, false, nil),
				)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockStats := newStatsMock(t, ctrl, teamsScope)
			mockStats.EXPECT().GetGamesStatsByPeriod(gomock.Any(), gomock.Any()).Return([]games.GameStatEntity{game}, nil)
			mockTeams := teams_repo.NewMockTeamsRepo(ctrl)
			tc.setup(mockTeams)
			recorder := recordWarnings(t)

			// Репозиторий игр, сохранение и уведомление без ожиданий: любой их вызов уронит тест.
			processor := NewTournamentProcessor(mockStats, NewMockPersistenceServiceInterface(ctrl), players_repo.NewMockPlayersRepo(ctrl), mockTeams, games_repo.NewMockGamesRepo(ctrl), ports.NewMockAggregator(ctrl), teamsTournament)
			count, err := processor.ProcessByPeriod(time.Time{}, time.Time{})

			require.ErrorContains(t, err, "resolve team")
			assert.Equal(t, 0, count)
			assert.Empty(t, recorder.entries("Failed to resolve team"))
			if !tc.checkLogged {
				return
			}
			require.ErrorIs(t, err, repoErr)
			require.ErrorContains(t, err, fmt.Sprintf("resolve team %q (scope %s, external id %d)", "UNICS", teamsScope, homeExternalId))
		})
	}
}

func TestNewTournamentProcessor_TakesScopeFromSource(t *testing.T) {
	const scope = "INFOBASKET:org"
	ctrl := gomock.NewController(t)
	mockStats := newStatsMock(t, ctrl, scope)
	mockStats.EXPECT().GetGamesStatsByPeriod(gomock.Any(), gomock.Any()).Return([]games.GameStatEntity{providerGame(homeExternalId, awayExternalId)}, nil)
	mockTeams := teams_repo.NewMockTeamsRepo(ctrl)
	// Опрос обрывается на первой команде: здесь важно только, с какой базой id ушёл поиск.
	mockTeams.EXPECT().FindByExternalId(scope, homeExternalId).Return(teams.TeamModel{}, false, errors.New("stop"))
	recordWarnings(t)

	processor := NewTournamentProcessor(mockStats, NewMockPersistenceServiceInterface(ctrl), players_repo.NewMockPlayersRepo(ctrl), mockTeams, games_repo.NewMockGamesRepo(ctrl), ports.NewMockAggregator(ctrl), teamsTournament)
	_, err := processor.ProcessByPeriod(time.Time{}, time.Time{})

	require.Error(t, err)
	assert.Equal(t, scope, processor.source.Scope())
}

func setFirstPlayerData(first *games.GameStatEntity, stage string) {
	if stage == "missing home" {
		first.HomeTeamStat.PlayerStats = nil
	}
	if stage == "missing away" {
		first.AwayTeamStat.PlayerStats = nil
	}
	if stage == "wrong date" || stage == "empty name" {
		p := &first.HomeTeamStat.PlayerStats[0].PlayerModel
		p.FullName = "  "
		if stage == "wrong date" {
			p.BirthDate = first.GameModel.ScheduledAt
		}
	}
}

// TestPartialCounts различает отсутствие игроков и невозможность посчитать строки после ошибки.
func TestPartialCounts(t *testing.T) {
	rec := recordWarnings(t)
	game := saveInput()
	game.HomeTeamStat.PlayerStats = []players.PlayerStatisticEntity{}
	game.AwayTeamStat.PlayerStats = nil
	warnSkippedGame(teamsTournament, time.Time{}, time.Time{}, testSource(t, "SPORTOTEKA"), game, "missing stats", false, nil)
	warnings := rec.entries("Game skipped\nhttps://basket.sportoteka.org/api/abc/games/game?id=4&lang=en")
	warnSkippedGame(teamsTournament, time.Time{}, time.Time{}, testSource(t, "API_BASKETBALL"), game, "missing stats", true, nil)
	require.Len(t, rec.entries("Game skipped\nAPI key required\nhttps://v1.basketball.api-sports.io/games/statistics/players?id=4"), 1)
	require.Len(t, warnings, 1)
	require.Equal(t, 0, warnings[0]["homePlayers"])
	require.Equal(t, "unknown", warnings[0]["awayPlayers"])
}
