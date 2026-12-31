package calendar

import (
	"IMP/app/internal/core/externalid"
	"IMP/app/internal/core/games"
	"IMP/app/internal/ports"
	"time"
)

// SearchMargin сдвигает начало поиска назад: игра, начавшаяся до периода, могла завершиться уже внутри него.
const SearchMargin = 24 * time.Hour

// Entry хранит игру из календаря и причину, по которой её нельзя импортировать.
type Entry struct {
	Game   games.GameStatEntity
	Reason string
}

// Unique убирает повторы игр и отсеивает непригодные.
// Копии собираем до запроса протокола. Порядок первых появлений игр сохраняется.
func Unique(entries []Entry, scope string, options ports.PollOptions) []games.GameStatEntity {
	positions := make(map[string]int)
	unique := make([]Entry, 0, len(entries))
	for _, entry := range entries {
		game := entry.Game
		id := game.ExternalGameId
		if ok, _ := externalid.Validate(scope, id); !ok {
			Skip(options, scope, game, "invalid game ID")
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
			Skip(options, scope, entry.Game, reason)
			continue
		}
		result = append(result, entry.Game)
	}
	return result
}

func (e *Entry) checkCopy(other Entry) {
	prior, game := e.Game, other.Game
	if other.Reason != "" || !game.GameModel.ScheduledAt.Equal(prior.GameModel.ScheduledAt) ||
		game.HomeTeamExternalId != prior.HomeTeamExternalId || game.AwayTeamExternalId != prior.AwayTeamExternalId ||
		game.Periods != prior.Periods ||
		game.HomeTeamStat.GameTeamStatModel.Score != prior.HomeTeamStat.GameTeamStatModel.Score ||
		game.AwayTeamStat.GameTeamStatModel.Score != prior.AwayTeamStat.GameTeamStatModel.Score {
		e.Reason = "conflicting calendar entries"
	}
}

func (e Entry) skipReason() string {
	switch {
	case e.Reason != "":
		return e.Reason
	case e.Game.GameModel.ScheduledAt.IsZero():
		return "invalid game start time"
	case !e.Game.HasValidExternalTeamIDs():
		return "invalid team IDs"
	default:
		return ""
	}
}

// Skip сообщает о пропущенной игре, если вызывающий хочет об этом знать.
func Skip(options ports.PollOptions, scope string, game games.GameStatEntity, reason string) {
	if options.OnSkippedGame != nil {
		options.OnSkippedGame(scope, game, reason)
	}
}
