package service_test

import (
	"IMP/app/internal/adapters/game_transaction"
	"IMP/app/internal/adapters/games_repo"
	"IMP/app/internal/adapters/players_repo"
	"IMP/app/internal/adapters/stats_provider"
	"IMP/app/internal/adapters/teams_repo"
	"IMP/app/internal/adapters/tournament_poll_logs_repo"
	"IMP/app/internal/adapters/tournaments_repo"
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/players"
	"IMP/app/internal/core/teams"
	"IMP/app/internal/core/tournament_poll_logs"
	"IMP/app/internal/core/tournaments"
	"IMP/app/internal/infra/config"
	"IMP/app/internal/ports"
	"IMP/app/internal/service"
	"IMP/app/internal/service/providers"
	"cmp"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	composite_logger "github.com/Consolushka/golang.composite_logger/pkg"
	"github.com/golang/mock/gomock"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// TestPlayerImportPostgres проверяет запись матчей и решения оператора в отдельных схемах тестовой базы.
func TestPlayerImportPostgres(t *testing.T) {
	if os.Getenv("ARGUS_TEST_POSTGRES_DSN") == "" {
		t.Skip("set ARGUS_TEST_POSTGRES_DSN to run PostgreSQL tests")
	}
	for _, key := range []string{"PGHOST", "PGHOSTADDR", "PGPORT", "PGDATABASE", "PGSERVICE", "PGOPTIONS", "PGUSER", "PGPASSWORD"} {
		t.Setenv(key, "")
	}
	t.Run("default overtime in CLI", testDefaultOvertimeCLI)
	t.Run("overtime duration", testOvertimeDuration)
	t.Run("concurrent imports", testConcurrentImports)
	t.Run("rollback and retry", testImportRollback)
	t.Run("manual links", testManualLinks)
	t.Run("concurrent merges", testConcurrentMerges)
	t.Run("report snapshot", testReportSnapshot)
	t.Run("calendar failure", testCalendarFailure)
}

// RoundTrip подставляет ответ календаря без обращения к сети.
func (body calendarResponse) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
}

// InitLogger направляет сообщения в память на время одного сценария.
func (w *gameWarnings) InitLogger() composite_logger.Logger { return w }

// Warn запоминает только причины пропуска матча.
func (w *gameWarnings) Warn(_ string, fields map[string]any) {
	if reason, ok := fields["reason"].(string); ok {
		w.mu.Lock()
		w.reasons = append(w.reasons, reason)
		w.mu.Unlock()
	}
}

// Info пропускает обычные сообщения.
func (*gameWarnings) Info(string, map[string]any) {}

// Error пропускает ошибки, проверяемые по результату опроса.
func (*gameWarnings) Error(string, map[string]any) {}

// Fatal не отправляет сообщения теста в рабочие каналы.
func (*gameWarnings) Fatal(string, map[string]any) {}

type calendarResponse string

type gameWarnings struct {
	mu      sync.Mutex
	reasons []string
}

type postgresImport struct {
	db         *gorm.DB
	repo       players_repo.Gorm
	tournament tournaments.TournamentModel
	ctrl       *gomock.Controller
	webhook    *ports.MockAggregator
	warnings   gameWarnings
}

func newPostgresSchema(t *testing.T) (*gorm.DB, *url.URL) {
	t.Helper()
	u, err := url.Parse(os.Getenv("ARGUS_TEST_POSTGRES_DSN"))
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") ||
		u.Hostname() != "127.0.0.1" || !strings.HasPrefix(u.Path, "/argus_test_") {
		t.Fatal("expected a PostgreSQL URL for a local argus_test_* database on 127.0.0.1")
	}
	// Передаём одну схему всем соединениям, включая Goose. Не допускаем переопределения адреса через параметры URL.
	schema := fmt.Sprintf("player_import_%d", time.Now().UnixNano())
	params := url.Values{
		"search_path": {schema}, "application_name": {schema}, "connect_timeout": {"5"},
		"lock_timeout": {"8s"}, "statement_timeout": {"12s"},
	}
	if mode := u.Query().Get("sslmode"); mode != "" {
		params.Set("sslmode", mode)
	}
	u.RawQuery = params.Encode()
	db, err := gorm.Open(postgres.Open(u.String()), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal("could not connect to test database")
	}
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	var isolated bool
	require.NoError(t, db.Raw("SELECT current_database() = ? AND current_setting('search_path') = ?", u.Path[1:], schema).Scan(&isolated).Error)
	require.True(t, isolated, "unexpected database or search path")
	require.NoError(t, db.Exec("CREATE SCHEMA "+schema).Error)
	t.Cleanup(func() { require.NoError(t, db.Exec("DROP SCHEMA "+schema+" CASCADE").Error) })
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "goose", "-env=none", "-dir", "../../database/migrations", "up")
	cmd.Env = []string{"GOOSE_DRIVER=postgres", "GOOSE_DBSTRING=" + u.String(), "GOOSE_TABLE=goose_db_version"}
	require.NoError(t, cmd.Run(), "goose up failed")
	return db, u
}

func newPostgresImport(t *testing.T, notifications int) *postgresImport {
	t.Helper()
	db, _ := newPostgresSchema(t)
	f := &postgresImport{db: db, repo: players_repo.NewGormRepo(db), ctrl: gomock.NewController(t)}
	require.NoError(t, db.Preload("Provider").First(&f.tournament, "name = ?", "Euroleague 2025-2026").Error)
	f.webhook = ports.NewMockAggregator(f.ctrl)
	f.webhook.EXPECT().NotifyGameImported(f.tournament.Id).Return(nil).Times(notifications)
	composite_logger.Init(&f.warnings)
	t.Cleanup(func() { composite_logger.Init() })
	return f
}

func match(day int) games.GameStatEntity {
	side := func(team, id, name string, points uint8) teams.TeamStatEntity {
		return teams.TeamStatEntity{
			TeamModel: teams.TeamModel{Name: team},
			PlayerStats: []players.PlayerStatisticEntity{{
				PlayerExternalId: id, PlayerModel: players.PlayerModel{FullName: name},
				GameTeamPlayerStatModel: players.GameTeamPlayerStatModel{Points: points},
			}},
		}
	}
	return games.GameStatEntity{
		Periods:        4,
		GameModel:      games.GameModel{ScheduledAt: time.Date(2026, 1, day, 18, 0, 0, 0, time.UTC)},
		ExternalGameId: strconv.Itoa(day), HomeTeamExternalId: 10, AwayTeamExternalId: 20,
		HomeTeamStat: side("Home", "1", "Alice", 7), AwayTeamStat: side("Away", "2", "Bob", 11),
	}
}

func (f *postgresImport) process(game games.GameStatEntity, want int) func() error {
	// Правила берём у провайдера из настроек турнира: сценарии меняют его имя.
	limits := config.ProvidersConfig{ApiNbaRateLimit: 1, ApiBasketballRateLimit: 1}
	factory, err := stats_provider.NewRegistry(limits).ByName(f.tournament.Provider.ProviderName)
	if err != nil {
		f.ctrl.T.Fatalf("find provider: %v", err)
	}
	rules, err := factory.StatsProvider(f.tournament.Provider, ports.PollOptions{})
	if err != nil {
		f.ctrl.T.Fatalf("create provider: %v", err)
	}
	provider := stats_provider.NewMockStatsProvider(f.ctrl)
	provider.EXPECT().Source().Return(rules.Source()).AnyTimes()
	provider.EXPECT().RegulationMinutes().DoAndReturn(rules.RegulationMinutes).AnyTimes()
	provider.EXPECT().NeedsBio(gomock.Any()).DoAndReturn(rules.NeedsBio).AnyTimes()
	provider.EXPECT().GetGamesStatsByPeriod(gomock.Any(), gomock.Any()).Return([]games.GameStatEntity{game}, nil)
	provider.EXPECT().EnrichGameStats(gomock.Any()).DoAndReturn(func(g games.GameStatEntity) (games.GameStatEntity, error) {
		return g, nil
	}).MaxTimes(1)
	processor := service.NewTournamentProcessor(provider, service.NewPersistenceService(game_transaction.NewGorm(f.db)),
		f.repo, teams_repo.NewGormRepo(f.db), games_repo.NewGormRepo(f.db), f.webhook, f.tournament)
	return func() error {
		at := game.GameModel.ScheduledAt
		got, err := processor.ProcessByPeriod(at, at.Add(time.Hour))
		if err != nil {
			return fmt.Errorf("process game %s: %w", game.ExternalGameId, err)
		}
		if got != want {
			return fmt.Errorf("game %s: saved %d, want %d", game.ExternalGameId, got, want)
		}
		return nil
	}
}

func (f *postgresImport) checkRows(t *testing.T, matches, people, links int64) {
	t.Helper()
	for table, want := range map[string]int64{
		"games": matches, "game_sources": matches, "game_team_stats": 2 * matches,
		"game_team_player_stats": 2 * matches, "players": people, "player_external_ids": links,
		"teams": 2, "team_external_ids": 2,
	} {
		var got int64
		require.NoError(t, f.db.Table(table).Count(&got).Error)
		require.Equal(t, want, got, table)
	}
}

// Останавливаем первую запись внутри транзакции. Вторую запускаем, когда PostgreSQL уже видит ожидание.
func (f *postgresImport) race(t *testing.T, lock string, first, second func() error, independent bool) {
	t.Helper()
	var workers sync.WaitGroup
	defer workers.Wait()
	tx := f.db.Begin()
	require.NoError(t, tx.Error)
	defer tx.Rollback()
	require.NoError(t, tx.Exec(lock).Error)
	done := make(chan error, 2)
	start := func(run func() error, waiting int) {
		t.Helper()
		workers.Go(func() { done <- run() })
		require.Eventually(t, func() bool {
			var n int
			err := f.db.Raw(`SELECT count(*) FROM pg_stat_activity
				WHERE application_name = current_setting('application_name')
				AND cardinality(pg_blocking_pids(pid)) > 0`).Scan(&n).Error
			return err == nil && n == waiting
		}, 3*time.Second, 5*time.Millisecond, "waiting for %d blocked transactions", waiting)
	}
	start(first, 1)
	if independent {
		require.NoError(t, second())
	} else {
		start(second, 2)
	}
	require.NoError(t, tx.Commit().Error)
	workers.Wait()
	close(done)
	for err := range done {
		require.NoError(t, err)
	}
}

const holdStats = "LOCK TABLE game_team_player_stats IN SHARE MODE"

func testDefaultOvertimeCLI(t *testing.T) {
	db, u := newPostgresSchema(t)
	dir := t.TempDir()
	binary := filepath.Join(dir, "create-tournament")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", binary, "../../cmd/create-tournament")
	output, err := build.CombinedOutput()
	require.NoError(t, err, "%s", output)

	// Передаём только настройки тестовой схемы. Временный каталог исключает загрузку настроек проекта.
	cmd := exec.CommandContext(t.Context(), binary, "-name", "CLI default", "-league-name", "CLI",
		"-league-alias", "cli", "-provider", providers.EspnNba, "-start", "2026-01-01", "-end", "2026-01-31")
	cmd.Dir = dir
	var user string
	require.NoError(t, db.Raw("SELECT current_user").Scan(&user).Error)
	password, _ := u.User.Password()
	cmd.Env = []string{
		"DB_HOST=" + u.Hostname(), "DB_PORT=" + cmp.Or(u.Port(), "5432"), "DB_NAME=" + u.Path[1:],
		"DB_USER=" + user, "DB_PASSWORD=" + cmp.Or(password, "unused"),
		"PGOPTIONS=-c search_path=" + u.Query().Get("search_path"), "API_SPORT_API_KEY=unused",
	}
	require.NoError(t, cmd.Run(), "create-tournament failed")

	var tournament tournaments.TournamentModel
	require.NoError(t, db.First(&tournament, "name = ?", "CLI default").Error)
	require.NotNil(t, tournament.OvertimeDuration)
	require.Equal(t, 5, *tournament.OvertimeDuration)
}

func testOvertimeDuration(t *testing.T) {
	f := newPostgresImport(t, 1)
	game := match(1)
	game.Periods = 6
	f.tournament.OvertimeDuration = nil
	require.NoError(t, f.process(game, 0)())
	require.Equal(t, []string{"untimed overtime"}, f.warnings.reasons)

	three := 3
	f.tournament.OvertimeDuration = &three
	require.NoError(t, f.process(game, 1)())
	f.checkRows(t, 1, 2, 2)
	var saved games.GameModel
	require.NoError(t, f.db.First(&saved).Error)
	require.Equal(t, 46, saved.Duration)
}

func testConcurrentImports(t *testing.T) {
	original, moved := match(1), match(2)
	moved.ExternalGameId = original.ExternalGameId
	namesake := match(2)
	namesake.HomeTeamStat.PlayerStats[0].PlayerExternalId = "3"
	shared := match(2)
	shared.AwayTeamStat.PlayerStats[0].PlayerExternalId = "3"
	shared.AwayTeamStat.PlayerStats[0].PlayerModel.FullName = "Chris"
	reversed := match(2)
	reversed.HomeTeamStat.PlayerStats[0].PlayerModel.FullName = "Zoe"
	reversed.AwayTeamStat.PlayerStats[0].PlayerModel.FullName = "Ann"

	for _, tc := range []struct {
		name          string
		first, second games.GameStatEntity
		saved, people int
		warning       string
	}{
		{"same game", original, match(1), 1, 2, ""},
		{"shared player", original, shared, 2, 3, ""},
		{"unknown birthdays", original, namesake, 1, 2, "name already taken"},
		{"opposite name order", original, reversed, 2, 2, ""},
		{"moved game", original, moved, 1, 2, ports.ErrSourceConflict.Error()},
		{"original arrives later", moved, original, 1, 2, ports.ErrSourceConflict.Error()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPostgresImport(t, tc.saved)
			lock := holdStats
			if tc.name == "opposite name order" {
				// Оба импорта уже создали игроков с разными именами, но ещё не записали общие номера.
				lock = "LOCK TABLE player_external_ids IN SHARE MODE"
			}
			f.race(t, lock, f.process(tc.first, 1), f.process(tc.second, tc.saved-1), false)
			f.checkRows(t, int64(tc.saved), int64(tc.people), int64(tc.people))
			var linked int
			require.NoError(t, f.db.Raw(`SELECT count(*) FROM game_team_player_stats s
				JOIN player_external_ids e ON e.player_id = s.player_id
				WHERE e.external_id = '1' AND s.points = 7`).Scan(&linked).Error)
			require.Equal(t, tc.saved, linked)
			if tc.warning == "" {
				require.Empty(t, f.warnings.reasons)
			} else {
				require.Len(t, f.warnings.reasons, 1)
				require.Contains(t, f.warnings.reasons[0], tc.warning)
			}
			if tc.warning == ports.ErrSourceConflict.Error() {
				require.NoError(t, f.process(tc.second, 0)())
				var saved games.GameModel
				require.NoError(t, f.db.First(&saved).Error)
				require.True(t, saved.ScheduledAt.Equal(tc.first.GameModel.ScheduledAt))
				f.checkRows(t, 1, 2, 2)
			}
		})
	}
}

func testImportRollback(t *testing.T) {
	f := newPostgresImport(t, 1)
	require.NoError(t, f.db.Exec(`CREATE FUNCTION fail_last_stat() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF EXISTS (SELECT FROM game_team_player_stats WHERE game_id = NEW.game_id) THEN
				RAISE EXCEPTION 'last stat rejected';
			END IF;
			RETURN NEW;
		END $$`).Error)
	require.NoError(t, f.db.Exec(`CREATE TRIGGER reject_stat BEFORE INSERT ON game_team_player_stats
		FOR EACH ROW EXECUTE FUNCTION fail_last_stat()`).Error)
	require.NoError(t, f.process(match(1), 0)())
	require.Len(t, f.warnings.reasons, 1)
	require.Contains(t, f.warnings.reasons[0], "last stat rejected")
	f.checkRows(t, 0, 0, 0)
	require.NoError(t, f.db.Exec("DROP TRIGGER reject_stat ON game_team_player_stats").Error)
	require.NoError(t, f.process(match(1), 1)())
	require.NoError(t, f.process(match(1), 0)())
	f.checkRows(t, 1, 2, 2)
}

func testManualLinks(t *testing.T) {
	for scope, id := range map[string]string{providers.ApiNba: "123", providers.EspnNba: "00123"} {
		t.Run(scope, func(t *testing.T) {
			f := newPostgresImport(t, 1)
			f.tournament.Provider.ProviderName = scope
			people := []players.PlayerModel{{FullName: "First"}, {FullName: "Second"}}
			require.NoError(t, f.db.Create(&people).Error)
			require.NoError(t, f.repo.LinkExternalId(scope, id, people[0].Id))
			require.Error(t, f.repo.LinkExternalId(scope, id, people[1].Id))
			require.NoError(t, f.repo.LinkExternalId(scope, "2", people[1].Id))
			g := match(1)
			g.HomeTeamStat.PlayerStats[0].PlayerExternalId = id
			require.NoError(t, f.process(g, 1)())
			f.checkRows(t, 1, 2, 2)
			var stat players.GameTeamPlayerStatModel
			require.NoError(t, f.db.First(&stat, "points = 7").Error)
			require.Equal(t, people[0].Id, stat.PlayerId)
		})
	}
}

func (f *postgresImport) seedMerge(t *testing.T) {
	t.Helper()
	people := []players.PlayerModel{
		{Id: 1, FullName: "Alice"}, {Id: 2, FullName: "Alice Smith"},
		{Id: 3, FullName: "Bob"}, {Id: 4, FullName: "Bob Jones"}, {Id: 5, FullName: "Chris"},
	}
	require.NoError(t, f.db.Create(&people).Error)
	require.NoError(t, f.repo.LinkExternalId(f.tournament.Provider.ProviderName, "1", 1))
	require.NoError(t, f.repo.LinkExternalId(f.tournament.Provider.ProviderName, "2", 3))
	require.NoError(t, f.process(match(1), 1)())
}

func (f *postgresImport) merge(from, keep uint) func() error {
	return func() error {
		if _, err := f.repo.Merge(keep, from, nil); err != nil {
			return fmt.Errorf("merge %d into %d: %w", from, keep, err)
		}
		return nil
	}
}

func (f *postgresImport) checkMerge(t *testing.T, away uint, count int64, marks ...players.PlayerPair) {
	t.Helper()
	var people []uint
	require.NoError(t, f.db.Model(&players.PlayerModel{}).Order("id").Pluck("id", &people).Error)
	if away == 4 {
		require.Equal(t, []uint{2, 4, 5}, people)
	} else {
		require.Equal(t, []uint{2, 3, 4, 5}, people)
	}
	f.checkRows(t, count, int64(len(people)), 2)
	var pairs []players.PlayerPair
	require.NoError(t, f.db.Table("distinct_players").Find(&pairs).Error)
	require.ElementsMatch(t, marks, pairs)
	links, err := f.repo.ListByExternalIds(f.tournament.Provider.ProviderName, []string{"1", "2"})
	require.NoError(t, err)
	require.Equal(t, uint(2), links["1"].Id)
	require.Equal(t, away, links["2"].Id)
	for id, points := range map[uint]int{2: 7, away: 11} {
		var rows int64
		require.NoError(t, f.db.Model(&players.GameTeamPlayerStatModel{}).
			Where("player_id = ? AND points = ?", id, points).Count(&rows).Error)
		require.Equal(t, count, rows)
	}
}

func testConcurrentMerges(t *testing.T) {
	for _, name := range []string{"merge first", "import first"} {
		t.Run(name, func(t *testing.T) {
			f := newPostgresImport(t, 2)
			f.seedMerge(t)
			require.NoError(t, f.repo.SetDistinct(1, 5, true))
			first, second := f.merge(1, 2), f.process(match(2), 1)
			if name == "import first" {
				first, second = second, first
			}
			f.race(t, holdStats, first, second, false)
			f.checkMerge(t, 3, 2, players.PlayerPair{PlayerId1: 2, PlayerId2: 5})
		})
	}
	for _, name := range []string{"left pair first", "right pair first"} {
		t.Run(name, func(t *testing.T) {
			f := newPostgresImport(t, 1)
			f.seedMerge(t)
			require.NoError(t, f.repo.SetDistinct(1, 3, true))
			first, second := f.merge(1, 2), f.merge(3, 4)
			if name == "right pair first" {
				first, second = second, first
			}
			f.race(t, holdStats, first, second, false)
			f.checkMerge(t, 4, 1, players.PlayerPair{PlayerId1: 2, PlayerId2: 4})
		})
	}
	t.Run("new neighbor while waiting", func(t *testing.T) {
		f := newPostgresImport(t, 1)
		f.seedMerge(t)
		mark := func() error { return f.repo.SetDistinct(1, 5, true) }
		f.race(t, "LOCK TABLE distinct_players IN SHARE MODE", mark, f.merge(1, 2), false)
		f.checkMerge(t, 3, 1, players.PlayerPair{PlayerId1: 2, PlayerId2: 5})
	})
	t.Run("independent pairs", func(t *testing.T) {
		f := newPostgresImport(t, 1)
		f.seedMerge(t)
		f.race(t, "SELECT FROM game_team_player_stats WHERE player_id = 1 FOR UPDATE", f.merge(1, 2), f.merge(3, 4), true)
		f.checkMerge(t, 4, 1)
	})
}

func testReportSnapshot(t *testing.T) {
	f := newPostgresImport(t, 1)
	f.seedMerge(t)
	require.NoError(t, f.repo.SetDistinct(1, 5, true))
	require.NoError(t, f.repo.WithSnapshot(t.Context(), func(r ports.ReportReader) error {
		pairs, err := r.ListDistinct()
		require.NoError(t, err)
		require.Equal(t, []players.PlayerPair{{PlayerId1: 1, PlayerId2: 5}}, pairs)
		require.NoError(t, f.merge(1, 2)())
		for _, ids := range [][]uint{{1}, {1, 3}, {1, 3, 1}} {
			last, readErr := r.ListLastGames(ids)
			require.NoError(t, readErr)
			require.Len(t, last, min(len(ids), 2))
			require.Equal(t, "Home", last[1].Team)
			require.Equal(t, "1", last[1].ExternalId)
			if len(ids) > 1 {
				require.Equal(t, "Away", last[3].Team)
			}
		}
		return nil
	}))
	f.checkMerge(t, 3, 1, players.PlayerPair{PlayerId1: 2, PlayerId2: 5})
}

func testCalendarFailure(t *testing.T) {
	f := newPostgresImport(t, 0)
	f.tournament.Provider.ProviderName = providers.EspnNba
	logs := tournament_poll_logs_repo.NewGormRepo(f.db)
	orchestrator := service.NewTournamentsOrchestrator(service.NewPersistenceService(game_transaction.NewGorm(f.db)),
		tournaments_repo.NewGormRepo(f.db), f.repo, teams_repo.NewGormRepo(f.db), games_repo.NewGormRepo(f.db),
		logs, f.webhook, stats_provider.NewRegistry(config.ProvidersConfig{}))
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = calendarResponse(`{"events":[]}`)
	at := match(1).GameModel.ScheduledAt
	require.NoError(t, orchestrator.ProcessTournament(f.tournament, at.Add(-time.Hour), at, nil, false))
	before, err := logs.GetLatestSuccess(f.tournament.Id)
	require.NoError(t, err)
	require.True(t, before.IntervalEnd.Equal(at))

	http.DefaultTransport = calendarResponse(`{}`)
	later := at.Add(time.Hour)
	require.ErrorContains(t, orchestrator.ProcessTournament(f.tournament, at, later, nil, false), "missing scoreboard events")
	var failed tournament_poll_logs.TournamentPollLogModel
	require.NoError(t, f.db.Last(&failed, "tournament_id = ?", f.tournament.Id).Error)
	require.Greater(t, failed.Id, before.Id)
	require.Equal(t, tournament_poll_logs.StatusError, failed.Status)
	require.True(t, failed.IntervalEnd.Equal(later))
	after, err := logs.GetLatestSuccess(f.tournament.Id)
	require.NoError(t, err)
	require.Equal(t, before.Id, after.Id)
	require.Equal(t, before.IntervalEnd, after.IntervalEnd)
}
