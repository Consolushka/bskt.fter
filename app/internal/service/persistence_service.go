package service

import (
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/teams"
	"IMP/app/internal/ports"
	"errors"
	"fmt"
)

// PersistenceServiceInterface сохраняет полный протокол одной игры.
type PersistenceServiceInterface interface {
	// SaveGame возвращает true только после фиксации новой игры.
	SaveGame(game games.GameStatEntity, source ports.StatsSource) (bool, error)
}

// PersistenceService сохраняет игру и все её строки в одной транзакции.
type PersistenceService struct{ tx ports.GameTransaction }

// NewPersistenceService принимает способ выполнения одной транзакции на игру.
func NewPersistenceService(tx ports.GameTransaction) *PersistenceService {
	return &PersistenceService{tx: tx}
}

// SaveGame повторяет запись один раз, если другой импорт первым создал игрока или привязку.
func (s PersistenceService) SaveGame(game games.GameStatEntity, source ports.StatsSource) (bool, error) {
	home, away := game.HomeTeamStat.TeamModel.Id, game.AwayTeamStat.TeamModel.Id
	if home == 0 || away == 0 || home == away {
		return false, errors.New("two distinct resolved teams required")
	}
	if err := validateGame(game, source); err != nil {
		return false, err
	}
	ids, err := rosterIDs(game, source)
	if err != nil {
		return false, err
	}

	created, err := s.saveGameOnce(game, source, ids)
	if errors.Is(err, errPlayerRace) {
		return s.saveGameOnce(game, source, ids)
	}
	return created, err
}

var _ PersistenceServiceInterface = (*PersistenceService)(nil)

var errReadSavedGame = errors.New("read saved game")

func (s PersistenceService) saveGameOnce(game games.GameStatEntity, source ports.StatsSource, ids []string) (bool, error) {
	var created bool
	err := s.tx.Within(func(gr ports.GamesRepo, tr ports.TeamsRepo, pr ports.PlayersRepo) error {
		saved, inserted, insertErr := gr.CreateIfAbsent(game.GameModel)
		if insertErr != nil {
			return fmt.Errorf("create game: %w", insertErr)
		}
		if !inserted {
			identity, readErr := gr.GetIdentity(game.GameModel)
			if readErr != nil {
				return fmt.Errorf("%w: %w", errReadSavedGame, readErr)
			}
			return identity.Check(game, source.Scope())
		}
		record := games.GameSource{GameId: saved.Id, TournamentId: saved.TournamentId, Scope: source.Scope(), ExternalId: game.ExternalGameId}
		if sourceErr := gr.CreateSource(record); sourceErr != nil {
			return fmt.Errorf("create game source: %w", sourceErr)
		}
		for i, side := range []teams.TeamStatEntity{game.HomeTeamStat, game.AwayTeamStat} {
			stat := side.GameTeamStatModel
			stat.GameId, stat.TeamId, stat.IsHome = saved.Id, side.TeamModel.Id, i == 0
			if statErr := tr.CreateStats(stat); statErr != nil {
				return fmt.Errorf("create team stats: %w", statErr)
			}
		}
		created = true
		return savePlayers(pr, game, saved.Id, source, ids)
	})
	if err != nil {
		return false, fmt.Errorf("save game %s: %w", game.ExternalGameId, err)
	}
	return created, nil
}

func validateGame(game games.GameStatEntity, source ports.StatsSource) error {
	if game.GameModel.ScheduledAt.IsZero() {
		return errors.New("missing game start time")
	}
	if ok, err := source.CheckID(game.ExternalGameId); err != nil || !ok {
		return errors.New("invalid game ID or source")
	}
	return nil
}

func rosterIDs(game games.GameStatEntity, source ports.StatsSource) ([]string, error) {
	var ids []string
	seen := make(map[string]bool)
	for _, side := range []teams.TeamStatEntity{game.HomeTeamStat, game.AwayTeamStat} {
		if len(side.PlayerStats) == 0 {
			return nil, errors.New("missing player statistics")
		}
		for _, row := range side.PlayerStats {
			id := row.PlayerExternalId
			present, err := source.CheckID(id)
			if err != nil {
				return nil, fmt.Errorf("invalid player ID: %w", err)
			}
			if !present {
				continue
			}
			if seen[id] {
				return nil, fmt.Errorf("duplicate player ID %s", id)
			}
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids, nil
}
