package service

import (
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/players"
	"IMP/app/internal/core/teams"
	"IMP/app/internal/ports"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// AmbiguousPlayerError сообщает, какие данные игрока требуют проверки перед повтором импорта.
type AmbiguousPlayerError struct {
	// Reason описывает причину отказа.
	Reason string
	// Scope определяет источник спорных номеров.
	Scope string
	// ExternalIDs содержит номера игроков в источнике.
	ExternalIDs []string
	// PlayerIDs содержит только номера игроков, существовавших до начала записи.
	PlayerIDs []uint
}

// Error возвращает причину и проверяемые номера без протокола матча.
func (e *AmbiguousPlayerError) Error() string {
	return fmt.Sprintf("%s: scope %s, external IDs %v, player IDs %v", e.Reason, e.Scope, e.ExternalIDs, e.PlayerIDs)
}

var errPlayerRace = errors.New("player or link changed concurrently")

type playerKey struct {
	name string
	day  time.Time
}

type participant struct {
	key      playerKey
	external string
	stat     players.GameTeamPlayerStatModel
	player   *players.PlayerModel
	linked   bool
}

func savePlayers(repo ports.PlayersRepo, game games.GameStatEntity, gameID uint, source ports.StatsSource, ids []string) error {
	rows, existing, err := findPlayers(repo, game, gameID, source, ids)
	if err != nil {
		return err
	}
	links, err := lockPlayers(repo, existing, source.Scope())
	if err != nil {
		return err
	}
	pending, err := planPlayers(rows, links, source.Scope())
	if err != nil {
		return err
	}

	if err := createPendingPlayers(repo, pending); err != nil {
		return err
	}
	if err := linkPlayers(repo, rows, source.Scope()); err != nil {
		return err
	}
	for _, row := range rows {
		row.stat.PlayerId = row.player.Id
		if statErr := repo.CreateStat(row.stat); statErr != nil {
			return fmt.Errorf("create player stats for external ID %s: %w", row.external, statErr)
		}
	}
	return nil
}

func createPendingPlayers(repo ports.PlayersRepo, pending map[playerKey]*players.PlayerModel) error {
	// Порядок вставок одинаков во всех воркерах, включая матчи с обратным порядком команд.
	keys := slices.SortedFunc(maps.Keys(pending), func(a, b playerKey) int {
		if cmp := strings.Compare(a.name, b.name); cmp != 0 {
			return cmp
		}
		return a.day.Compare(b.day)
	})
	for _, key := range keys {
		player, created, createErr := repo.CreateIfAbsent(*pending[key])
		if createErr != nil {
			return fmt.Errorf("create player: %w", createErr)
		}
		if !created {
			return errPlayerRace
		}
		pending[key].Id = player.Id
	}
	return nil
}

func linkPlayers(repo ports.PlayersRepo, rows []participant, scope string) error {
	slices.SortStableFunc(rows, func(a, b participant) int { return strings.Compare(a.external, b.external) })
	for _, row := range rows {
		if row.linked || row.external == "" {
			continue
		}
		created, linkErr := repo.LinkIfAbsent(scope, row.external, row.player.Id)
		if linkErr != nil {
			return fmt.Errorf("link player %s: %w", row.external, linkErr)
		}
		if !created {
			return errPlayerRace
		}
	}
	return nil
}

func findPlayers(repo ports.PlayersRepo, game games.GameStatEntity, gameID uint, source ports.StatsSource, ids []string) ([]participant, map[uint]*players.PlayerModel, error) {
	var linked map[string]players.PlayerModel
	if len(ids) > 0 {
		var err error
		linked, err = repo.ListByExternalIds(source.Scope(), ids)
		if err != nil {
			return nil, nil, fmt.Errorf("read player links: %w", err)
		}
	}
	existing := make(map[uint]*players.PlayerModel)
	var rows []participant
	for _, side := range []teams.TeamStatEntity{game.HomeTeamStat, game.AwayTeamStat} {
		for _, input := range side.PlayerStats {
			row := participant{
				key:  playerKey{strings.TrimSpace(input.PlayerModel.FullName), players.CalendarDay(input.PlayerModel.BirthDate)},
				stat: input.GameTeamPlayerStatModel,
			}
			row.stat.GameId, row.stat.TeamId = gameID, side.TeamModel.Id
			if present, _ := source.CheckID(input.PlayerExternalId); present {
				row.external = input.PlayerExternalId
			}
			match, ok := linked[row.external]
			row.linked = ok
			if !ok {
				var err error
				match, err = findByNameAndDay(repo, source.Scope(), row)
				if err != nil {
					return nil, nil, err
				}
			}
			if match.Id != 0 {
				if existing[match.Id] == nil {
					existing[match.Id] = &match
				}
				row.player = existing[match.Id]
			}
			rows = append(rows, row)
		}
	}
	return rows, existing, nil
}

func findByNameAndDay(repo ports.PlayersRepo, scope string, row participant) (players.PlayerModel, error) {
	if row.key.name == "" || row.external == "" && row.key.day.IsZero() {
		return players.PlayerModel{}, ambiguous(scope, "insufficient player data", nil, row.external)
	}
	candidates, err := repo.ListByNameAndDay(row.key.name, row.key.day)
	if err != nil {
		return players.PlayerModel{}, fmt.Errorf("find player by name and day: %w", err)
	}
	switch len(candidates) {
	case 0:
		return players.PlayerModel{}, nil
	case 1:
		return candidates[0], nil
	}
	var matches []uint
	for _, p := range candidates {
		matches = append(matches, p.Id)
	}
	return players.PlayerModel{}, ambiguous(scope, "multiple matches for name and birth date", matches, row.external)
}

func lockPlayers(repo ports.PlayersRepo, existing map[uint]*players.PlayerModel, scope string) (map[uint]map[string]*time.Time, error) {
	if len(existing) == 0 {
		return map[uint]map[string]*time.Time{}, nil
	}
	ids := slices.Sorted(maps.Keys(existing))
	locked, err := repo.LockByIds(ids)
	if err != nil {
		return nil, fmt.Errorf("lock players: %w", err)
	}
	if len(locked) != len(ids) {
		return nil, errPlayerRace
	}
	for i, player := range locked {
		if player.Id != ids[i] {
			return nil, errPlayerRace
		}
		*existing[player.Id] = player
	}
	links, err := repo.ListLinks(ids)
	if err != nil {
		return nil, fmt.Errorf("reread player links: %w", err)
	}
	byPlayer := make(map[uint]map[string]*time.Time)
	for _, link := range links {
		if link.Scope != scope {
			continue
		}
		if byPlayer[link.PlayerId] == nil {
			byPlayer[link.PlayerId] = map[string]*time.Time{}
		}
		byPlayer[link.PlayerId][link.ExternalId] = link.ConfirmedSourceBirthDate
	}
	return byPlayer, nil
}

func planPlayers(rows []participant, links map[uint]map[string]*time.Time, scope string) (map[playerKey]*players.PlayerModel, error) {
	pending := make(map[playerKey]*players.PlayerModel)
	newLinks := make(map[*players.PlayerModel]string)
	byTeam := make(map[uint]map[*players.PlayerModel]string)
	for i := range rows {
		row := &rows[i]
		if row.player == nil {
			if pending[row.key] == nil {
				pending[row.key] = &players.PlayerModel{FullName: row.key.name, BirthDate: row.key.day}
			}
			row.player = pending[row.key]
		} else if err := checkPlayer(*row, links[row.player.Id], scope); err != nil {
			return nil, err
		}

		if !row.linked && row.external != "" {
			if previous, ok := newLinks[row.player]; ok {
				return nil, ambiguous(scope, "two new IDs for the same name and birth date", []uint{row.player.Id}, previous, row.external)
			}
			newLinks[row.player] = row.external
		}
		team := row.stat.TeamId
		if byTeam[team] == nil {
			byTeam[team] = make(map[*players.PlayerModel]string)
		}
		if previous, ok := byTeam[team][row.player]; ok {
			return nil, ambiguous(scope, "duplicate player in one team", []uint{row.player.Id}, previous, row.external)
		}
		byTeam[team][row.player] = row.external
	}
	return pending, nil
}

func checkPlayer(row participant, links map[string]*time.Time, scope string) error {
	confirmed, linked := links[row.external]
	if linked != row.linked {
		return errPlayerRace
	}
	ids := []uint{row.player.Id}
	if linked {
		if row.acceptsLinkedBirthDate(confirmed) {
			return nil
		}
		return ambiguous(scope, "birth dates disagree", ids, row.external)
	}
	day := players.CalendarDay(row.player.BirthDate)
	if row.player.FullName != row.key.name || !day.Equal(row.key.day) {
		return errPlayerRace
	}
	if day.IsZero() {
		return ambiguous(scope, "name already taken without a birth date", ids, row.external)
	}
	if row.external != "" && len(links) > 0 {
		return ambiguous(scope, "another ID in the same source", ids, append(slices.Sorted(maps.Keys(links)), row.external)...)
	}
	return nil
}

func (p participant) acceptsLinkedBirthDate(confirmed *time.Time) bool {
	day := players.CalendarDay(p.player.BirthDate)
	return day.IsZero() || p.key.day.IsZero() || p.key.day.Equal(day) ||
		confirmed != nil && p.key.day.Equal(players.CalendarDay(*confirmed))
}

func ambiguous(scope, reason string, ids []uint, external ...string) error {
	return &AmbiguousPlayerError{Reason: reason, Scope: scope,
		PlayerIDs:   slices.DeleteFunc(ids, func(id uint) bool { return id == 0 }),
		ExternalIDs: slices.DeleteFunc(external, func(id string) bool { return id == "" })}
}
