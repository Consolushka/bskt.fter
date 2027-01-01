package scheduler

import (
	"IMP/app/internal/adapters/aggregator"
	"IMP/app/internal/adapters/game_transaction"
	"IMP/app/internal/adapters/games_repo"
	"IMP/app/internal/adapters/players_repo"
	"IMP/app/internal/adapters/stats_provider"
	"IMP/app/internal/adapters/teams_repo"
	"IMP/app/internal/adapters/tournament_poll_logs_repo"
	"IMP/app/internal/adapters/tournaments_repo"
	"IMP/app/internal/core/tournaments"
	"IMP/app/internal/infra/config"
	"IMP/app/internal/ports"
	"IMP/app/internal/service"
	"context"
	"sync"
	"time"

	composite_logger "github.com/Consolushka/golang.composite_logger/pkg"
	"gorm.io/gorm"
)

// Scheduler запускает опрос турниров и отдельную суточную проверку игроков.
type Scheduler struct {
	report          playerReportWorker
	pollInterval    time.Duration
	staggerInterval time.Duration
	refreshInterval time.Duration

	workers map[uint]context.CancelFunc
	mu      sync.Mutex

	poll            func(tournaments.TournamentModel, time.Time, time.Time, *time.Time, bool) error
	pollLogRepo     ports.TournamentPollLogsRepo
	tournamentsRepo ports.TournamentsRepo
}

// NewScheduler подключает опрос турниров и проверку игроков к общей базе.
func NewScheduler(db *gorm.DB, cfg *config.Config) *Scheduler {
	tournamentsRepo := tournaments_repo.NewGormRepo(db)
	gamesRepo := games_repo.NewGormRepo(db)
	teamsRepo := teams_repo.NewGormRepo(db)
	playersRepo := players_repo.NewGormRepo(db)
	pollLogRepo := tournament_poll_logs_repo.NewGormRepo(db)

	registry := stats_provider.NewRegistry(cfg.Providers)
	persistenceService := service.NewPersistenceService(game_transaction.NewGorm(db))
	orchestrator := service.NewTournamentsOrchestrator(
		persistenceService,
		tournamentsRepo,
		playersRepo,
		teamsRepo,
		gamesRepo,
		pollLogRepo,
		aggregator.NewApiClient(cfg.Aggregator.Host, cfg.Aggregator.Token),
		registry,
	)

	return &Scheduler{
		report: playerReportWorker{
			sources: registry,
			read:    service.NewPlayerReport(playersRepo).Daily,
			warn:    composite_logger.Warn,
		},
		pollInterval:    time.Duration(cfg.Scheduler.PollInterval) * time.Minute,
		staggerInterval: time.Duration(cfg.Scheduler.StaggerInterval) * time.Minute,
		refreshInterval: time.Duration(cfg.Scheduler.RefreshInterval) * time.Minute,
		workers:         make(map[uint]context.CancelFunc),
		poll:            orchestrator.ProcessTournament,
		pollLogRepo:     pollLogRepo,
		tournamentsRepo: tournamentsRepo,
	}
}

// Handle создаёт планировщик и запускает его до завершения процесса.
func Handle(db *gorm.DB, cfg *config.Config) {
	s := NewScheduler(db, cfg)
	s.Run()
}

// Run запускает проверку игроков даже при отсутствии активных турниров.
func (s *Scheduler) Run() {
	s.run(context.Background())
}

func (s *Scheduler) run(ctx context.Context) {
	composite_logger.Info("Scheduler starting", map[string]interface{}{
		"pollInterval":    s.pollInterval.String(),
		"staggerInterval": s.staggerInterval.String(),
		"refreshInterval": s.refreshInterval.String(),
	})

	go s.report.run(ctx)
	s.refreshTournaments(ctx)

	// Periodic refresh
	ticker := time.NewTicker(s.refreshInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.refreshTournaments(ctx)
		}
	}
}

func (s *Scheduler) refreshTournaments(parent context.Context) {
	activeTournaments, err := s.tournamentsRepo.ListActive()
	if err != nil {
		composite_logger.Error("Couldn't fetch active tournaments", map[string]interface{}{
			"error": err,
		})
		return
	}

	activeIds := make(map[uint]struct{})
	for _, t := range activeTournaments {
		activeIds[t.Id] = struct{}{}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// 1. Stop workers for tournaments that are no longer active
	for id, cancel := range s.workers {
		if _, ok := activeIds[id]; !ok {
			composite_logger.Info("Stopping worker for inactive tournament", map[string]interface{}{
				"tournamentId": id,
			})
			cancel()
			delete(s.workers, id)
		}
	}

	// 2. Start workers for new tournaments
	newWorkersCount := 0
	for _, t := range activeTournaments {
		if _, ok := s.workers[t.Id]; !ok {
			ctx, cancel := context.WithCancel(parent)
			s.workers[t.Id] = cancel

			delay := time.Duration(newWorkersCount) * s.staggerInterval
			go s.runTournamentWorker(ctx, t.Id, delay)
			newWorkersCount++
		}
	}

	if newWorkersCount > 0 {
		composite_logger.Info("Queued new workers", map[string]interface{}{
			"count":           newWorkersCount,
			"staggerInterval": s.staggerInterval.String(),
		})
	}
}

func (s *Scheduler) runTournamentWorker(ctx context.Context, tournamentID uint, initialDelay time.Duration) {
	defer composite_logger.Recover(map[string]interface{}{
		"tournamentId": tournamentID,
	})

	if initialDelay > 0 {
		select {
		case <-time.After(initialDelay):
		case <-ctx.Done():
			return
		}
	}

	composite_logger.Info("Worker started", map[string]interface{}{
		"tournamentId": tournamentID,
		"interval":     s.pollInterval.String(),
	})

	// Immediate first run
	s.processTournament(tournamentID)

	// Periodic runs
	ticker := time.NewTicker(s.pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			s.processTournament(tournamentID)
		case <-ctx.Done():
			return
		}
	}
}

func (s *Scheduler) processTournament(tournamentID uint) {
	now := time.Now().UTC()

	tournament, err := s.tournamentsRepo.Get(tournamentID)
	if err != nil {
		composite_logger.Warn("Skipping poll because tournament settings could not be loaded", map[string]interface{}{
			"tournamentId": tournamentID,
			"error":        err,
		})
		return
	}

	// 1. DISCOVERY: Get latest successful poll interval end
	latestLog, err := s.pollLogRepo.GetLatestSuccess(tournament.Id)
	var intervalStart time.Time
	if err != nil {
		// If no logs found, start from today
		intervalStart = toStartOfUTCDay(now)
	} else {
		intervalStart = latestLog.IntervalEnd
	}

	// 2. INGESTION: Run orchestration (it will handle internal poll logging)
	if err := s.poll(tournament, intervalStart, now, nextPollAt(tournament, now, s.pollInterval), false); err != nil {
		composite_logger.Error("Error while processing tournament games", map[string]interface{}{
			"tournamentId": tournament.Id,
			"error":        err,
		})
		return
	}

	composite_logger.Info("Tournament worker cycle finished", map[string]interface{}{
		"tournamentId": tournament.Id,
		"from":         intervalStart,
		"to":           now,
	})
}

// nextPollAt — время следующего обновления, которое увидят читатели лога опроса.
// После окончания турнира опрос идёт только ради опоздавших игр, поэтому
// следующее обновление никому не обещаем.
func nextPollAt(tournament tournaments.TournamentModel, now time.Time, pollInterval time.Duration) *time.Time {
	if tournament.HasEnded(now) {
		return nil
	}

	next := now.Add(pollInterval)
	return &next
}

func toStartOfUTCDay(value time.Time) time.Time {
	value = value.UTC()
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
}
