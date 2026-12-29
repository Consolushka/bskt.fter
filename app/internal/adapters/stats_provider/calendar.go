package stats_provider

import (
	"IMP/app/internal/core/externalid"
	"IMP/app/internal/core/games"
	"IMP/app/internal/ports"
)

// Копии собираем до запроса протокола. Порядок первых появлений игр сохраняется.
type calendarEntry struct {
	periods int
	game    games.GameStatEntity
	reason  string
}

func uniqueGames(entries []calendarEntry, scope string, options ports.PollOptions) []games.GameStatEntity {
	positions := make(map[string]int)
	unique := make([]calendarEntry, 0, len(entries))
	for _, entry := range entries {
		game := entry.game
		id := game.ExternalGameId
		if ok, _ := externalid.Validate(scope, id); !ok {
			skip(options, scope, game, "invalid game ID")
			continue
		}
		index, seen := positions[id]
		if !seen {
			positions[id] = len(unique)
			unique = append(unique, entry)
			continue
		}
		unique[index].checkCopy(entry)
	}
	result := make([]games.GameStatEntity, 0, len(unique))
	for _, entry := range unique {
		if reason := entry.skipReason(); reason != "" {
			skip(options, scope, entry.game, reason)
			continue
		}
		result = append(result, entry.game)
	}
	return result
}

func (e *calendarEntry) checkCopy(other calendarEntry) {
	prior, game := e.game, other.game
	if other.periods != e.periods || other.reason != "" || !game.GameModel.ScheduledAt.Equal(prior.GameModel.ScheduledAt) ||
		game.HomeTeamExternalId != prior.HomeTeamExternalId || game.AwayTeamExternalId != prior.AwayTeamExternalId ||
		game.GameModel.Duration != prior.GameModel.Duration ||
		game.HomeTeamStat.GameTeamStatModel.Score != prior.HomeTeamStat.GameTeamStatModel.Score ||
		game.AwayTeamStat.GameTeamStatModel.Score != prior.AwayTeamStat.GameTeamStatModel.Score {
		e.reason = "conflicting calendar entries"
	}
}

func (e calendarEntry) skipReason() string {
	switch {
	case e.reason != "":
		return e.reason
	case e.game.GameModel.ScheduledAt.IsZero():
		return "invalid game start time"
	case !e.game.HasValidExternalTeamIDs():
		return "invalid team IDs"
	default:
		return ""
	}
}

func skip(options ports.PollOptions, scope string, game games.GameStatEntity, reason string) {
	if options.OnSkippedGame != nil {
		options.OnSkippedGame(scope, game, reason)
	}
}
