package stats_provider

import (
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/players"
	"IMP/app/internal/ports"
	"errors"
	"strconv"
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
		if ok, _ := players.ValidateExternalID(scope, id); !ok {
			skip(options, scope, game, "invalid game ID")
			continue
		}
		index, seen := positions[id]
		if !seen {
			positions[id] = len(unique)
			unique = append(unique, entry)
			continue
		}
		prior := unique[index].game
		if entry.periods != unique[index].periods || entry.reason != "" || !game.GameModel.ScheduledAt.Equal(prior.GameModel.ScheduledAt) ||
			game.HomeTeamExternalId != prior.HomeTeamExternalId || game.AwayTeamExternalId != prior.AwayTeamExternalId ||
			game.GameModel.Duration != prior.GameModel.Duration ||
			game.HomeTeamStat.GameTeamStatModel.Score != prior.HomeTeamStat.GameTeamStatModel.Score ||
			game.AwayTeamStat.GameTeamStatModel.Score != prior.AwayTeamStat.GameTeamStatModel.Score {
			unique[index].reason = "conflicting calendar entries"
		}
	}
	result := make([]games.GameStatEntity, 0, len(unique))
	for _, entry := range unique {
		game := entry.game
		switch {
		case entry.reason != "":
			skip(options, scope, game, entry.reason)
		case game.GameModel.ScheduledAt.IsZero():
			skip(options, scope, game, "invalid game start time")
		case game.HomeTeamExternalId <= 0 || game.AwayTeamExternalId <= 0 || game.HomeTeamExternalId == game.AwayTeamExternalId:
			skip(options, scope, game, "invalid team IDs")
		default:
			result = append(result, game)
		}
	}
	return result
}

func skip(options ports.PollOptions, scope string, game games.GameStatEntity, reason string) {
	if options.OnSkippedGame != nil {
		options.OnSkippedGame(scope, game, reason)
	}
}

func numericID(id string) (int, error) {
	n, err := strconv.Atoi(id)
	if err != nil || n <= 0 || strconv.Itoa(n) != id {
		return 0, errors.New("invalid numeric ID")
	}
	return n, nil
}
