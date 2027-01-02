package service

import (
	"IMP/app/internal/core/tournament_poll_logs"
	"IMP/app/internal/core/tournaments"
	"IMP/app/internal/ports"
	"fmt"
	"reflect"
	"sort"
	"sync"
	"time"

	compositelogger "github.com/Consolushka/golang.composite_logger/pkg"
)

type TournamentsOrchestrator struct {
	persistenceService PersistenceServiceInterface
	tournamentsRepo    ports.TournamentsRepo
	playersRepo        ports.PlayersRepo
	teamsRepo          ports.TeamsRepo
	gamesRepo          ports.GamesRepo
	pollLogRepo        ports.TournamentPollLogsRepo
	aggregator         ports.Aggregator
	factories          ports.StatsFactories
}

func NewTournamentsOrchestrator(
	persistenceService PersistenceServiceInterface,
	tournamentsRepo ports.TournamentsRepo,
	playersRepo ports.PlayersRepo,
	teamsRepo ports.TeamsRepo,
	gamesRepo ports.GamesRepo,
	pollLogRepo ports.TournamentPollLogsRepo,
	aggregator ports.Aggregator,
	factories ports.StatsFactories,
) *TournamentsOrchestrator {
	return &TournamentsOrchestrator{
		persistenceService: persistenceService,
		tournamentsRepo:    tournamentsRepo,
		playersRepo:        playersRepo,
		teamsRepo:          teamsRepo,
		gamesRepo:          gamesRepo,
		pollLogRepo:        pollLogRepo,
		aggregator:         aggregator,
		factories:          factories,
	}
}

// ProcessAll
// Fetches all active tournaments from repository and processes games for the given period
func (t TournamentsOrchestrator) ProcessAll(from, to time.Time) error {
	activeTournaments, err := t.tournamentsRepo.ListActive()

	if err != nil {
		return fmt.Errorf("ListActive from %s returned error: %w", reflect.TypeOf(t.tournamentsRepo), err)
	}

	t.processTournamentsByPeriod(activeTournaments, from, to)

	return nil
}

// ProcessTournament записывает результат опроса. Для ручного запуска передайте manual=true,
// даже если время следующего опроса не задано и у плановой проверки.
func (t TournamentsOrchestrator) ProcessTournament(tournament tournaments.TournamentModel, from, to time.Time, nextPollAt *time.Time, manual bool) error {
	pollStartAt := time.Now()

	factory, err := t.factories.ByName(tournament.Provider.ProviderName)
	if err != nil {
		return fmt.Errorf("error while creating stats provider for tournament %d: %w", tournament.Id, err)
	}
	searchFrom, options := pollSettings(factory, tournament, from, to, manual)
	statsProvider, err := factory.StatsProvider(tournament.Provider, options)
	if err != nil {
		return fmt.Errorf("error while creating stats provider for tournament %d: %w", tournament.Id, err)
	}

	processor := NewTournamentProcessor(statsProvider, t.persistenceService, t.playersRepo, t.teamsRepo, t.gamesRepo, t.aggregator, tournament)

	savedGamesCount, processErr := processor.ProcessByPeriod(searchFrom, to)

	// LOGGING: Record results to database
	pollEndAt := time.Now()
	status := tournament_poll_logs.StatusSuccess
	var errMsg *string
	if processErr != nil {
		compositelogger.Error("Error while processing tournament by Period", map[string]interface{}{
			"tournamentId": tournament.Id,
			"from":         from,
			"to":           to,
			"error":        processErr,
		})

		status = tournament_poll_logs.StatusError
		s := processErr.Error()
		errMsg = &s
	}

	_, logErr := t.pollLogRepo.Create(tournament_poll_logs.TournamentPollLogModel{
		TournamentId:    tournament.Id,
		PollStartAt:     pollStartAt,
		PollEndAt:       &pollEndAt,
		IntervalStart:   from,
		IntervalEnd:     to,
		SavedGamesCount: savedGamesCount,
		Status:          status,
		ErrorMessage:    errMsg,
		NextPollAt:      nextPollAt,
	})

	if logErr != nil {
		compositelogger.Error("Couldn't create tournament poll log", map[string]interface{}{
			"tournamentId": tournament.Id,
			"error":        logErr,
		})
	}

	return processErr
}

func (t TournamentsOrchestrator) processTournamentsByPeriod(activeTournaments []tournaments.TournamentModel, from, to time.Time) {
	var tournamentsGroup sync.WaitGroup
	tournamentsGroup.Add(len(activeTournaments))

	compositelogger.Info("Start processing tournaments", map[string]interface{}{
		"count":   len(activeTournaments),
		"aliases": getTournamentsAliases(activeTournaments),
	})

	for _, tournament := range activeTournaments {
		go func(tournament tournaments.TournamentModel) {
			defer tournamentsGroup.Done()

			err := t.ProcessTournament(tournament, from, to, nil, true)
			if err != nil {
				compositelogger.Error("Error while processing tournament", map[string]interface{}{
					"error":        err,
					"tournamentId": tournament.Id,
				})
			}
		}(tournament)
	}

	tournamentsGroup.Wait()
}

func getTournamentsAliases(activeTournaments []tournaments.TournamentModel) []string {
	uniqueAliases := make(map[string]struct{})

	for _, tournament := range activeTournaments {
		if tournament.League.Alias == "" {
			continue
		}
		uniqueAliases[tournament.League.Alias] = struct{}{}
	}

	aliases := make([]string, 0, len(uniqueAliases))
	for alias := range uniqueAliases {
		aliases = append(aliases, alias)
	}
	sort.Strings(aliases)

	return aliases
}
