package service

import (
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/teams"
	"IMP/app/internal/core/tournament_poll_logs"
	"IMP/app/internal/service/providers"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/stretchr/testify/require"

	"IMP/app/internal/adapters/games_repo"
	"IMP/app/internal/adapters/players_repo"
	"IMP/app/internal/adapters/stats_provider"
	"IMP/app/internal/adapters/teams_repo"
	"IMP/app/internal/adapters/tournament_poll_logs_repo"
	"IMP/app/internal/adapters/tournaments_repo"
	"IMP/app/internal/core/tournaments"
	"IMP/app/internal/infra/config"
	"IMP/app/internal/ports"
	"errors"
	"testing"
	"time"

	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/assert"
)

func TestNewTournamentsOrchestrator(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	persistence := NewMockPersistenceServiceInterface(ctrl)
	tournamentsRepo := tournaments_repo.NewMockTournamentsRepo(ctrl)
	playersRepo := players_repo.NewMockPlayersRepo(ctrl)
	teamsRepo := teams_repo.NewMockTeamsRepo(ctrl)
	gamesRepo := games_repo.NewMockGamesRepo(ctrl)
	pollLogRepo := tournament_poll_logs_repo.NewMockTournamentPollLogsRepo(ctrl)
	mockAggregator := ports.NewMockAggregator(ctrl)
	factories := stats_provider.NewRegistry(pollTestConfig())

	result := NewTournamentsOrchestrator(persistence, tournamentsRepo, playersRepo, teamsRepo, gamesRepo, pollLogRepo, mockAggregator, factories)

	assert.NotNil(t, result)
	assert.Equal(t, persistence, result.persistenceService)
	assert.Equal(t, tournamentsRepo, result.tournamentsRepo)
	assert.Equal(t, playersRepo, result.playersRepo)
	assert.Equal(t, teamsRepo, result.teamsRepo)
	assert.Equal(t, gamesRepo, result.gamesRepo)
	assert.Equal(t, pollLogRepo, result.pollLogRepo)
	assert.Equal(t, mockAggregator, result.aggregator)
}

func TestTournamentsOrchestrator_ProcessAll(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	persistence := NewMockPersistenceServiceInterface(ctrl)
	tournamentsRepo := tournaments_repo.NewMockTournamentsRepo(ctrl)
	playersRepo := players_repo.NewMockPlayersRepo(ctrl)
	teamsRepo := teams_repo.NewMockTeamsRepo(ctrl)
	gamesRepo := games_repo.NewMockGamesRepo(ctrl)
	pollLogRepo := tournament_poll_logs_repo.NewMockTournamentPollLogsRepo(ctrl)
	mockAggregator := ports.NewMockAggregator(ctrl)
	factories := stats_provider.NewRegistry(pollTestConfig())

	orchestrator := NewTournamentsOrchestrator(persistence, tournamentsRepo, playersRepo, teamsRepo, gamesRepo, pollLogRepo, mockAggregator, factories)
	from := time.Date(2026, 2, 14, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 2, 14, 23, 59, 59, 0, time.UTC)

	t.Run("returns repo error", func(t *testing.T) {
		tournamentsRepo.EXPECT().ListActive().Return(nil, errors.New("repository error"))
		err := orchestrator.ProcessAll(from, to)
		assert.ErrorContains(t, err, "repository error")
	})

	t.Run("success with empty tournaments", func(t *testing.T) {
		tournamentsRepo.EXPECT().ListActive().Return([]tournaments.TournamentModel{}, nil)
		err := orchestrator.ProcessAll(from, to)
		assert.NoError(t, err)
	})

	t.Run("processes non-empty tournaments and enters goroutine loop branches", func(t *testing.T) {
		external := "12"
		tournamentsRepo.EXPECT().ListActive().Return([]tournaments.TournamentModel{
			{
				Id: 1,
				Provider: tournaments.TournamentProvider{
					ProviderName: "INFOBASKET",
					ExternalId:   &external,
					Params:       []byte("{invalid-json}"),
				},
			},
			{
				Id: 2,
				Provider: tournaments.TournamentProvider{
					ProviderName: "UNKNOWN_PROVIDER",
					Params:       nil,
				},
			},
		}, nil)

		err := orchestrator.ProcessAll(from, to)
		assert.NoError(t, err)
	})
}

// TestPollLog проверяет статус, исходный интервал и число уже сохранённых игр после сбоя.
func TestPollLog(t *testing.T) {
	for _, test := range []string{"home", "away", "exists", "identity", "race read", "race conflict", "incomplete", "malformed", "empty", "manual", "planned"} {
		t.Run(test, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			logs := tournament_poll_logs_repo.NewMockTournamentPollLogsRepo(ctrl)
			teamsRepo := teams_repo.NewMockTeamsRepo(ctrl)
			gamesRepo := games_repo.NewMockGamesRepo(ctrl)
			pr := players_repo.NewMockPlayersRepo(ctrl)
			persistence := NewMockPersistenceServiceInterface(ctrl)
			aggregator := ports.NewMockAggregator(ctrl)
			orchestrator := NewTournamentsOrchestrator(persistence, nil, pr, teamsRepo, gamesRepo, logs, aggregator, stats_provider.NewRegistry(pollTestConfig()))
			external := "12"
			tournament := tournaments.TournamentModel{Id: 42, Provider: tournaments.TournamentProvider{ProviderName: providers.ApiBasketball, ExternalId: &external}}
			day := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
			end := day.Add(23 * time.Hour)
			status, count := tournament_poll_logs.StatusError, 0
			failure := errors.New("read error")
			var expected error
			var body string
			switch test {
			case "manual", "planned", "incomplete":
				tournament.Provider.ProviderName = providers.Sportoteka
				tournament.Provider.Params = []byte(`{"year":2026}`)
				body = `{"status":"Ok","items":[],"totalCount":0}`
				if test == "incomplete" {
					body = `{"status":"Ok","items":[],"totalCount":1}`
				} else {
					status = tournament_poll_logs.StatusSuccess
				}
			case "empty":
				body = `{"response":[]}`
				status = tournament_poll_logs.StatusSuccess
			case "malformed":
				body = `{"response":null,"errors":["secret body"]}`
			default:
				count = 1
				expected = failure
				game := `{"id":391053,"date":"2026-12-24T11:00:00Z","status":{"short":"FT"},"league":{"id":12},"teams":{"home":{"id":813},"away":{"id":814}}}`
				second := strings.NewReplacer("391053", "391054", "11:00", "15:00").Replace(game)
				body = `{"response":[` + game + "," + second + "]}"
				expectGameReads(teamsRepo, gamesRepo, test, failure)
				pr.EXPECT().ListByExternalIds(providers.ApiBasketball, []string{"1", "2"})
				persistence.EXPECT().SaveGame(gomock.Any(), testSource(t, providers.ApiBasketball)).Return(true, nil)
				aggregator.EXPECT().NotifyGameImported(uint(42))
				if test == "race read" || test == "race conflict" {
					if test == "race conflict" {
						status, expected = tournament_poll_logs.StatusSuccess, nil
					}
					m := newSaveMocks(t, 1, false)
					pr.EXPECT().ListByExternalIds(providers.ApiBasketball, []string{"1", "2"})
					persistence.EXPECT().SaveGame(gomock.Any(), testSource(t, providers.ApiBasketball)).DoAndReturn(m.service.SaveGame)
					m.games.EXPECT().CreateIfAbsent(gomock.Any()).Return(games.GameModel{}, false, nil)
					m.games.EXPECT().GetIdentity(gomock.Any()).Return(games.GameIdentity{HomeTeamId: 99}, expected)
				}
			}
			stats := readProviderData(t, "api_basketball/testdata/players_statistics.json")
			var dates []string
			usePollTransport(t, func(r *http.Request) string {
				if r.URL.Path == "/games/statistics/players" {
					return strings.ReplaceAll(stats, "391053", r.URL.Query().Get("id"))
				}
				if tournament.Provider.ProviderName == providers.Sportoteka {
					start := "2026-12-24"
					if test == "planned" {
						start = "2026-12-23"
					}
					require.Equal(t, start, r.URL.Query().Get("from"))
					require.Equal(t, "2026-12-24", r.URL.Query().Get("to"))
				} else {
					dates = append(dates, r.URL.Query().Get("date"))
					if len(dates) == 1 {
						return `{"response":[]}`
					}
				}
				return body
			})
			logs.EXPECT().Create(gomock.Any()).DoAndReturn(func(log tournament_poll_logs.TournamentPollLogModel) (tournament_poll_logs.TournamentPollLogModel, error) {
				require.Equal(t, status, log.Status)
				require.Equal(t, count, log.SavedGamesCount)
				require.Equal(t, day, log.IntervalStart)
				require.Equal(t, end, log.IntervalEnd)
				if log.ErrorMessage != nil {
					require.NotContains(t, *log.ErrorMessage, "secret")
				}
				return log, nil
			})
			err := orchestrator.ProcessTournament(tournament, day, end, nil, test != "planned")
			if expected != nil {
				require.ErrorIs(t, err, expected)
			}
			require.Equal(t, status == tournament_poll_logs.StatusSuccess, err == nil)
			if tournament.Provider.ProviderName == providers.ApiBasketball {
				require.Equal(t, []string{"2026-12-23", "2026-12-24"}, dates)
			}
		})
	}
}

// TestCalendarDecoder проверяет штатный клиент без сети, включая ошибочные значения в одной записи.
func TestCalendarDecoder(t *testing.T) {
	for _, provider := range []string{providers.ApiNba, providers.ApiBasketball, providers.EspnNba, providers.Infobasket, providers.Sportoteka} {
		t.Run(provider, func(t *testing.T) {
			tc := decoderFixture(t, provider)
			for _, raw := range []string{"null", "-1", "0", `"bad"`, "9223372036854775808", "missing"} {
				field := tc.gameID
				replacement := strings.SplitN(field, ":", 2)[0] + ":" + raw
				if raw == "missing" {
					field += ","
					replacement = ""
				}
				broken := strings.Replace(tc.row, field, replacement, 1)
				require.NotEqual(t, broken, tc.row)
				tc.check(t, broken)
			}
			if tc.time != "" {
				for _, raw := range []string{"null", `""`, `"invalid"`, "missing"} {
					field := tc.time
					replacement := strings.SplitN(field, ":", 2)[0] + ":" + raw
					if raw == "missing" {
						field += ","
						replacement = ""
					}
					broken := strings.Replace(tc.row, field, replacement, 1)
					broken = strings.Replace(broken, tc.gameID, strings.SplitN(tc.gameID, ":", 2)[0]+":7", 1)
					tc.check(t, broken)
				}
			}
			for _, raw := range []string{"null", "{}", "{", tc.empty} {
				usePollTransport(t, func(*http.Request) string { return raw })
				_, err := tc.provider.GetGamesStatsByPeriod(tc.day, tc.day.Add(time.Hour))
				require.Equal(t, raw == tc.empty, err == nil)
			}
		})
	}
}

// TestPlayerIDDecoder проверяет тип номера игрока в протоколе каждого источника штатным клиентом.
func TestPlayerIDDecoder(t *testing.T) {
	for provider, field := range map[string]string{
		providers.ApiNba: `"player":{"id":1`, providers.ApiBasketball: `"player":{"id":1`,
		providers.EspnNba: `"athlete":{"id":"6589"`, providers.Infobasket: `"PersonID":1`, providers.Sportoteka: `"personId":1`,
	} {
		t.Run(provider, func(t *testing.T) {
			tc := decoderFixture(t, provider)
			for _, raw := range []string{"missing", "null", "0", `""`, `"000"`, `"00123"`, "123"} {
				find := field
				replacement := field[:strings.LastIndex(field, ":")+1] + raw
				if raw == "missing" {
					find += ","
					replacement = field[:strings.LastIndex(field, "{")+1]
				}
				changed := strings.Replace(tc.box, find, replacement, 1)
				require.NotEqual(t, changed, tc.box)
				calls := 0
				tc.warnings = 0
				usePollTransport(t, func(_ *http.Request) string {
					calls++
					if calls == 1 {
						return tc.pack(tc.row + "," + tc.row)
					}
					return changed
				})
				list, err := tc.provider.GetGamesStatsByPeriod(tc.day, tc.day.Add(time.Hour))
				require.NoError(t, err)
				wrongType := raw != "missing" && raw != "null" && (strings.HasPrefix(raw, `"`) != (provider == providers.EspnNba))
				if len(list) == 0 {
					require.True(t, wrongType)
					require.Equal(t, 1, tc.warnings)
					continue
				}
				require.Len(t, list, 1)
				game, err := tc.provider.EnrichGameStats(tc.withDuration(t, list[0]))
				if wrongType {
					require.Error(t, err)
					continue
				}
				require.NoError(t, err)
				ids, err := rosterIDs(game, tc.provider.Source())
				require.NoError(t, err)
				if raw == "123" || raw == `"00123"` {
					require.Contains(t, ids, strings.Trim(raw, `"`))
				} else {
					require.Len(t, ids, len(game.HomeTeamStat.PlayerStats)+len(game.AwayTeamStat.PlayerStats)-1)
				}
			}
		})
	}
}

// RoundTrip передаёт подготовленный ответ штатному клиенту без сетевого запроса.
func (f pollTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(f(req)))}, nil
}

type decoderCase struct {
	provider                      ports.StatsProvider
	tournament                    tournaments.TournamentModel
	day                           time.Time
	row, gameID, time, empty, box string
	pack                          func(string) string
	warnings                      int
}

func decoderFixture(t *testing.T, provider string) *decoderCase {
	t.Helper()
	tc := &decoderCase{day: time.Date(2026, 9, 7, 20, 0, 0, 0, time.UTC), gameID: `"id":391053`, empty: `{"results":0,"response":[]}`}
	tc.pack = func(rows string) string { return `{"results":2,"response":[` + rows + "]}" }
	switch provider {
	case providers.ApiNba:
		tc.row = `{"id":391053,"date":{"start":"2026-09-07T20:30:00Z","duration":"2:00"},"periods":{"total":4},"status":{"short":3},"teams":{"home":{"id":813},"visitors":{"id":814}},"scores":{"home":{"points":80},"visitors":{"points":75}}}`
		tc.time = `"start":"2026-09-07T20:30:00Z"`
		tc.box = readProviderData(t, "api_nba/testdata/players_statistics.json")
	case providers.ApiBasketball:
		tc.row = `{"id":391053,"date":"2026-09-07T20:30:00Z","league":{"id":12},"status":{"short":"AOT"},"teams":{"home":{"id":813},"away":{"id":814}}}`
		tc.time = `"date":"2026-09-07T20:30:00Z"`
		tc.box = readProviderData(t, "api_basketball/testdata/players_statistics.json")
	case providers.EspnNba:
		tc.row = `{"id":"401909888","date":"2026-10-29T00:00Z","season":{"type":2},"competitions":[{"status":{"type":{"completed":true},"period":4},"competitors":[{"team":{"id":"16"},"homeAway":"home","score":"114"},{"team":{"id":"9"},"homeAway":"away","score":"119"}]}]}`
		tc.gameID = `"id":"401909888"`
		tc.empty = `{"events":[]}`
		tc.pack = func(rows string) string { return `{"events":[` + rows + "]}" }
		tc.box = readProviderData(t, "espn/testdata/summary_401909888.json")
	case providers.Infobasket:
		tc.row = strings.TrimSuffix(strings.TrimPrefix(readProviderData(t, "infobasket/testdata/schedule.json"), "["), "]")
		tc.gameID = `"GameID":1085057`
		tc.empty = "[]"
		tc.pack = func(rows string) string { return "[" + rows + "]" }
		tc.box = readProviderData(t, "infobasket/testdata/boxscore.json")
	case providers.Sportoteka:
		tc.row = strings.TrimSuffix(strings.SplitN(readProviderData(t, "sportoteka/testdata/calendar.json"), `"items":[`, 2)[1], "]}")
		tc.gameID = `"id":1071200`
		tc.time = `"scheduledTime":"2026-06-04T20:40:00+03:00"`
		tc.empty = `{"status":"Ok","items":[],"totalCount":0}`
		tc.pack = func(rows string) string { return `{"status":"Ok","totalCount":2,"items":[` + rows + "]}" }
		tc.box = readProviderData(t, "sportoteka/testdata/boxscore.json")
	}
	factory, err := stats_provider.NewRegistry(pollTestConfig()).ByName(provider)
	require.NoError(t, err)
	external, five := "12", 5
	tc.provider, err = factory.StatsProvider(
		tournaments.TournamentProvider{ExternalId: &external, Params: []byte(`{"leadHost":"Reg","year":2026}`)},
		ports.PollOptions{Manual: true, OnSkippedGame: func(_ ports.StatsSource, _ games.GameStatEntity, _ string) { tc.warnings++ }})
	require.NoError(t, err)
	tc.tournament = tournaments.TournamentModel{RegulationDuration: regulationDuration(0, tc.provider), OvertimeDuration: &five}
	return tc
}

func (tc *decoderCase) withDuration(t *testing.T, game games.GameStatEntity) games.GameStatEntity {
	t.Helper()
	// Тесты вызывают провайдера напрямую, без процессора, который обычно задаёт длительность.
	duration, err := tc.tournament.GameDuration(game.Periods)
	require.NoError(t, err)
	game.GameModel.Duration = duration
	return game
}

func (tc *decoderCase) check(t *testing.T, broken string) {
	t.Helper()
	tc.warnings = 0
	calls := 0
	usePollTransport(t, func(_ *http.Request) string {
		calls++
		if calls == 1 {
			return tc.pack(broken + "," + tc.row)
		}
		return tc.box
	})
	gamesList, err := tc.provider.GetGamesStatsByPeriod(tc.day, tc.day.Add(time.Hour))
	require.NoError(t, err)
	require.Len(t, gamesList, 1)
	input := tc.withDuration(t, gamesList[0])
	game, err := tc.provider.EnrichGameStats(input)
	require.NoError(t, err)
	require.Equal(t, input.GameModel.Duration, game.GameModel.Duration)
	require.NotEmpty(t, game.HomeTeamStat.PlayerStats)
	require.NotEmpty(t, game.AwayTeamStat.PlayerStats)
	require.Equal(t, 1, tc.warnings)
	require.Equal(t, 2, calls)
}

func expectGameReads(tr *teams_repo.MockTeamsRepo, gr *games_repo.MockGamesRepo, stage string, failure error) {
	home, away := teams.TeamModel{Id: 1, Name: "Home", Alias: "A"}, teams.TeamModel{Id: 2, Name: "Away", Alias: "B"}
	tr.EXPECT().FindByExternalId(providers.ApiBasketball, 813).Return(home, true, nil)
	tr.EXPECT().FindByExternalId(providers.ApiBasketball, 814).Return(away, true, nil)
	gr.EXPECT().Exists(gomock.Any()).Return(false, nil)
	if stage == "home" {
		tr.EXPECT().FindByExternalId(providers.ApiBasketball, 813).Return(teams.TeamModel{}, false, failure)
		return
	}
	// Обе стороны без названия проверяются до возможной записи новых команд.
	tr.EXPECT().FindByExternalId(providers.ApiBasketball, 813).Return(home, true, nil)
	if stage == "away" {
		tr.EXPECT().FindByExternalId(providers.ApiBasketball, 814).Return(teams.TeamModel{}, false, failure)
		return
	}
	tr.EXPECT().FindByExternalId(providers.ApiBasketball, 814).Return(away, true, nil)
	if stage == "exists" {
		gr.EXPECT().Exists(gomock.Any()).Return(false, failure)
		return
	}
	gr.EXPECT().Exists(gomock.Any()).Return(stage == "identity", nil)
	if stage == "identity" {
		gr.EXPECT().GetIdentity(gomock.Any()).Return(games.GameIdentity{}, failure)
	}
}

func pollTestConfig() config.ProvidersConfig {
	const limit = 60000000
	return config.ProvidersConfig{ApiSportApiKey: "secret key", ApiNbaRateLimit: limit, ApiBasketballRateLimit: limit, EspnRateLimit: limit, InfobasketRateLimit: limit, SportotekaRateLimit: limit}
}

func readProviderData(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile("../adapters/stats_provider/" + path)
	require.NoError(t, err)
	var buf bytes.Buffer
	require.NoError(t, json.Compact(&buf, data))
	return buf.String()
}

type pollTransport func(*http.Request) string

func usePollTransport(t *testing.T, f pollTransport) {
	t.Helper()
	original := http.DefaultClient
	http.DefaultClient = &http.Client{Transport: f}
	t.Cleanup(func() { http.DefaultClient = original })
}
