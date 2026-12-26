package players_repo

import (
	"IMP/app/internal/core/players"
	"IMP/app/internal/ports"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SetDistinct ставит или снимает отметку о разных людях, сохраняя время первого решения.
func (g Gorm) SetDistinct(first, second uint, distinct bool) error {
	pair, err := players.NewDistinctPair(first, second)
	if err != nil {
		return fmt.Errorf("invalid pair: %w", err)
	}
	txErr := g.db.Transaction(func(tx *gorm.DB) error {
		if err := lockPlayers(tx, []uint{first, second}); err != nil {
			return err
		}
		if distinct {
			return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&pair).Error
		}
		return tx.Delete(&pair).Error
	})
	if txErr != nil {
		return fmt.Errorf("distinct player: %w", txErr)
	}
	return nil
}

// LinkExternalId добавляет проверенный номер, сохраняя прежнего владельца и его исключение по дате.
func (g Gorm) LinkExternalId(scope, externalId string, playerId uint) error {
	scope, err := players.LinkScope(scope, externalId)
	if err != nil {
		return fmt.Errorf("invalid scope: %w", err)
	}
	txErr := g.db.Transaction(func(tx *gorm.DB) error {
		if err := lockPlayers(tx, []uint{playerId}); err != nil {
			return err
		}
		inserted, err := NewGormRepo(tx).LinkIfAbsent(scope, externalId, playerId)
		if err != nil || inserted {
			return err
		}
		var link players.PlayerExternalIdModel
		if err := tx.Where("scope = ? AND external_id = ?", scope, externalId).Take(&link).Error; err != nil {
			return err
		}
		if link.PlayerId != playerId {
			return players.ReviewError(fmt.Sprintf("этот номер уже принадлежит игроку %d", link.PlayerId))
		}
		return nil
	})
	if txErr != nil {
		return fmt.Errorf("link player: %w", txErr)
	}
	return nil
}

// PreviewMerge читает все данные плана на один момент времени без блокировки игроков.
func (g Gorm) PreviewMerge(keep, from uint) (players.MergePlan, error) {
	var plan players.MergePlan
	if _, err := players.NewDistinctPair(keep, from); err != nil {
		return plan, fmt.Errorf("invalid pair: %w", err)
	}
	err := g.db.Transaction(func(tx *gorm.DB) error {
		marks, err := listMarks(tx, keep, from)
		if err != nil {
			return err
		}
		plan, err = readPlan(tx, keep, from, marks)
		return err
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return players.MergePlan{}, fmt.Errorf("preview merge: %w", err)
	}
	return plan, nil
}

// Merge заново проверяет данные под блокировками и переносит все записи одной транзакцией.
func (g Gorm) Merge(keep, from uint, confirmations []players.SourceDateConfirmation) (players.MergeResult, error) {
	if _, err := players.NewDistinctPair(keep, from); err != nil {
		return players.MergeResult{}, fmt.Errorf("invalid pair: %w", err)
	}
	for {
		var result players.MergeResult
		err := g.db.Transaction(func(tx *gorm.DB) error {
			marks, err := lockMerge(tx, keep, from)
			if err != nil {
				return err
			}
			plan, err := readPlan(tx, keep, from, marks)
			if err != nil {
				return err
			}
			if err := plan.Check(confirmations); err != nil {
				return fmt.Errorf("check merge: %w", err)
			}
			result = players.MergeResult{KeepId: keep, Stats: plan.Stats, Links: int64(len(plan.Links)), Marks: int64(len(plan.Marks))}
			return applyMerge(tx, plan)
		}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
		if errors.Is(err, errNewNeighbor) {
			continue
		}
		if err != nil {
			return players.MergeResult{}, fmt.Errorf("merge players: %w", err)
		}
		return result, nil
	}
}

var _ ports.PlayerReviewRepo = (*Gorm)(nil)

var errNewNeighbor = errors.New("изменился состав связанных игроков")

func lockPlayers(tx *gorm.DB, ids []uint) error {
	locked, err := NewGormRepo(tx).LockByIds(ids)
	if err != nil {
		return err
	}
	if len(locked) != len(ids) {
		return players.ErrPlayerNotFound
	}
	return nil
}

func listMarks(tx *gorm.DB, keep, from uint) ([]players.DistinctPlayerModel, error) {
	ids := []uint{keep, from}
	var marks []players.DistinctPlayerModel
	err := tx.Where("player_id_1 IN ? OR player_id_2 IN ?", ids, ids).
		Order("player_id_1, player_id_2").Find(&marks).Error
	return marks, err
}

func lockMerge(tx *gorm.DB, keep, from uint) ([]players.DistinctPlayerModel, error) {
	marks, err := listMarks(tx, keep, from)
	if err != nil {
		return nil, err
	}
	ids := map[uint]bool{keep: true, from: true}
	for _, mark := range marks {
		ids[mark.PlayerId1], ids[mark.PlayerId2] = true, true
	}
	var locked []uint
	err = tx.Model(&players.PlayerModel{}).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id IN ?", slices.Sorted(maps.Keys(ids))).Order("id").Pluck("id", &locked).Error
	if err != nil {
		return nil, err
	}
	clear(ids)
	for _, id := range locked {
		ids[id] = true
	}
	if !ids[keep] || !ids[from] {
		return nil, players.ErrPlayerNotFound
	}

	// За время ожидания сосед мог исчезнуть или смениться. Добирать блокировки вне порядка нельзя.
	marks, err = listMarks(tx.Clauses(clause.Locking{Strength: "UPDATE"}), keep, from)
	if err != nil {
		return nil, err
	}
	for _, mark := range marks {
		if !ids[mark.PlayerId1] || !ids[mark.PlayerId2] {
			return nil, errNewNeighbor
		}
	}
	return marks, nil
}

func readPlan(tx *gorm.DB, keep, from uint, marks []players.DistinctPlayerModel) (players.MergePlan, error) {
	ids := []uint{keep, from}
	var pair []players.PlayerModel
	if err := tx.Where("id IN ?", ids).Find(&pair).Error; err != nil {
		return players.MergePlan{}, err
	}
	if len(pair) != 2 {
		return players.MergePlan{}, players.ErrPlayerNotFound
	}
	if pair[0].Id != keep {
		pair[0], pair[1] = pair[1], pair[0]
	}
	links, err := NewGormRepo(tx).ListLinks(ids)
	if err != nil {
		return players.MergePlan{}, err
	}
	plan := players.NewMergePlan(pair[0], pair[1], links, marks)
	if err = tx.Model(&players.GameTeamPlayerStatModel{}).Where("player_id = ?", from).Count(&plan.Stats).Error; err != nil {
		return players.MergePlan{}, err
	}
	err = tx.Table("game_team_player_stats a").Select("a.game_id, a.team_id").
		Joins("JOIN game_team_player_stats b ON a.game_id = b.game_id AND a.team_id = b.team_id").
		Where("a.player_id = ? AND b.player_id = ?", keep, from).
		Order("a.game_id, a.team_id").Scan(&plan.Conflicts).Error
	return plan, err
}

func applyMerge(tx *gorm.DB, plan players.MergePlan) error {
	from, keep := plan.From.Id, plan.Keep.Id
	stats := tx.Model(&players.GameTeamPlayerStatModel{}).Where("player_id = ?", from).UpdateColumn("player_id", keep)
	if err := expectRows(stats, plan.Stats); err != nil {
		return err
	}
	for _, link := range plan.Links {
		res := tx.Model(&players.PlayerExternalIdModel{}).
			Where("scope = ? AND external_id = ? AND player_id = ?", link.Scope, link.ExternalId, from).
			UpdateColumns(map[string]any{"player_id": keep, "confirmed_source_birth_date": link.NextDate})
		if err := expectRows(res, 1); err != nil {
			return err
		}
	}
	for _, mark := range plan.Marks {
		if mark.Exists {
			continue
		}
		res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&mark.After)
		if err := expectRows(res, 1); err != nil {
			return err
		}
	}
	deleted := tx.Where("player_id_1 = ? OR player_id_2 = ?", from, from).Delete(&players.DistinctPlayerModel{})
	if err := expectRows(deleted, int64(len(plan.Marks))); err != nil {
		return err
	}
	return expectRows(tx.Delete(&players.PlayerModel{}, from), 1)
}

func expectRows(res *gorm.DB, want int64) error {
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != want {
		return fmt.Errorf("ожидалось изменение %d строк, изменено %d", want, res.RowsAffected)
	}
	return nil
}
