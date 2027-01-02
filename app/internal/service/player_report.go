package service

import (
	"IMP/app/internal/core/players"
	"IMP/app/internal/ports"
	"context"
	"fmt"
	"maps"
	"slices"
)

// DailyPairLimit ограничивает число пар с подробностями в суточном отчёте.
const DailyPairLimit = 50

// PlayerReport ищет возможные дубли игроков без изменения данных.
type PlayerReport struct {
	repo ports.PlayerReportRepo
}

// NewPlayerReport создаёт сервис проверки игроков по данным одного репозитория.
func NewPlayerReport(repo ports.PlayerReportRepo) *PlayerReport {
	return &PlayerReport{repo: repo}
}

// Daily возвращает точное число пар. При превышении лимита подробности не загружаются.
func (r *PlayerReport) Daily(ctx context.Context) (count int64, pairs []players.Duplicate, err error) {
	s, err := r.snapshot(ctx, false)
	if err != nil {
		return 0, nil, err
	}
	for _, m := range s.matches {
		if err := ctx.Err(); err != nil {
			return 0, nil, fmt.Errorf("daily player report: %w", err)
		}
		pairs = append(pairs, s.index.Details(m, s.games))
	}
	return s.count, pairs, nil
}

// Full выдаёт все пары по одной после закрытия транзакции. Ошибка вывода прерывает обход.
func (r *PlayerReport) Full(ctx context.Context, emit func(players.Duplicate) error) error {
	s, err := r.snapshot(ctx, true)
	if err != nil || s.count == 0 {
		return err
	}
	err = s.index.Walk(ctx, func(m players.Match) error {
		return emit(s.index.Details(m, s.games))
	})
	if err != nil {
		return fmt.Errorf("emit player report: %w", err)
	}
	return nil
}

type playerSnapshot struct {
	index   *players.DuplicateIndex
	games   map[uint]players.LastGame
	count   int64
	matches []players.Match
}

func (r *PlayerReport) snapshot(ctx context.Context, full bool) (playerSnapshot, error) {
	var s playerSnapshot
	err := r.repo.WithSnapshot(ctx, func(reader ports.ReportReader) error {
		rows, err := reader.ListPlayers()
		if err != nil {
			return fmt.Errorf("list players: %w", err)
		}
		distinct, err := reader.ListDistinct()
		if err != nil {
			return fmt.Errorf("list distinct players: %w", err)
		}
		teams, err := reader.ListTeams()
		if err != nil {
			return fmt.Errorf("list player teams: %w", err)
		}
		s.index, err = players.NewDuplicateIndex(ctx, rows, distinct, teams)
		if err != nil {
			return fmt.Errorf("index players: %w", err)
		}
		ids, err := s.collectMatches(ctx, full)
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		s.games, err = reader.ListLastGames(ids)
		if err != nil {
			return fmt.Errorf("load last games: %w", err)
		}
		return nil
	})
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return playerSnapshot{}, fmt.Errorf("read player report: %w", err)
	}
	return s, nil
}

func (s *playerSnapshot) collectMatches(ctx context.Context, full bool) ([]uint, error) {
	ids := make(map[uint]bool)
	err := s.index.Walk(ctx, func(m players.Match) error {
		s.count++
		if !full {
			if s.count > DailyPairLimit {
				s.matches, ids = nil, nil
				return nil
			}
			s.matches = append(s.matches, m)
		}
		ids[m.PlayerId1], ids[m.PlayerId2] = true, true
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("compare players: %w", err)
	}
	return slices.Sorted(maps.Keys(ids)), nil
}
