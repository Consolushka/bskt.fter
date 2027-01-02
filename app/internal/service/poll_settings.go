package service

import (
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/tournaments"
	"IMP/app/internal/ports"
	"time"

	compositelogger "github.com/Consolushka/golang.composite_logger/pkg"
)

// pollSettings определяет начало поиска и предупреждения о том, что провайдер пропустил.
func pollSettings(factory ports.StatsFactory, tournament tournaments.TournamentModel, from, to time.Time, manual bool) (searchFrom time.Time, options ports.PollOptions) {
	searchFrom = factory.SearchFrom(from, manual)
	options = ports.PollOptions{Manual: manual, OnSkippedGame: func(source ports.StatsSource, game games.GameStatEntity, reason string) {
		warnSkippedGame(tournament, searchFrom, to, source, game, reason, false, nil)
	}}
	if !manual {
		return searchFrom, options
	}
	options.OnSkippedDate = func(source ports.StatsSource, day time.Time, reason string) {
		// Дни запаса перед периодом оператор не запрашивал.
		if day.Before(from.UTC().Truncate(24*time.Hour)) || day.After(to) {
			return
		}
		compositelogger.Warn("Calendar date skipped", map[string]any{
			"scope": source.Scope(), "tournamentId": tournament.Id, "tournamentName": tournament.Name,
			"dateUTC": day.UTC().Format(time.DateOnly), "reason": reason,
		})
	}
	return searchFrom, options
}
