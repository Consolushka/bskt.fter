package players_repo

import (
	"IMP/app/internal/core/players"
	"IMP/app/internal/ports"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

// WithSnapshot читает данные отчёта на один момент времени без блокировки игроков.
func (g Gorm) WithSnapshot(ctx context.Context, read func(ports.ReportReader) error) error {
	err := g.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return read(reportReader{tx})
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return fmt.Errorf("player report snapshot: %w", err)
	}
	return nil
}

// ListPlayers возвращает исходные имена и даты, в том числе у игроков без матчей.
func (r reportReader) ListPlayers() ([]players.PlayerModel, error) {
	var rows []players.PlayerModel
	err := r.db.Select("id, full_name, birth_date_at").Find(&rows).Error
	return rows, err
}

// ListDistinct возвращает проверенные пары по возрастанию номеров.
func (r reportReader) ListDistinct() ([]players.PlayerPair, error) {
	var rows []players.PlayerPair
	err := r.db.Model(&players.DistinctPlayerModel{}).Select("player_id_1, player_id_2").
		Order("player_id_1, player_id_2").Find(&rows).Error
	return rows, err
}

// ListTeams читает историю команд без повторов за все сезоны.
func (r reportReader) ListTeams() ([]players.PlayerTeam, error) {
	var teams []players.PlayerTeam
	err := r.db.Table("game_team_player_stats s").Distinct("s.player_id, s.team_id, t.name").
		Joins("JOIN teams t ON t.id = s.team_id").Find(&teams).Error
	return teams, err
}

// ListLastGames находит последнюю игру каждого игрока, включая матчи без выхода на площадку.
func (r reportReader) ListLastGames(ids []uint) (map[uint]players.LastGame, error) {
	games := make(map[uint]players.LastGame)
	if len(ids) == 0 {
		return games, nil
	}
	query, err := r.lastGamesQuery(ids)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		PlayerId uint
		players.LastGame
	}
	if err := query.Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("list last games: %w", err)
	}
	for _, row := range rows {
		games[row.PlayerId] = row.LastGame
	}
	return games, nil
}

var _ ports.PlayerReportRepo = (*Gorm)(nil)
var _ ports.ReportReader = (*reportReader)(nil)

type reportReader struct{ db *gorm.DB }

func (r reportReader) lastGamesQuery(ids []uint) (*gorm.DB, error) {
	postgres := r.db.Name() == "postgres"
	var array strings.Builder
	array.WriteByte('{')
	for i, id := range ids {
		if id == 0 || id > math.MaxInt32 {
			return nil, errors.New("неверный номер игрока")
		}
		if postgres {
			if i != 0 {
				array.WriteByte(',')
			}
			array.WriteString(strconv.FormatUint(uint64(id), 10))
		}
	}
	array.WriteByte('}')
	condition, value := "IN ?", any(ids)
	if postgres {
		// Срез GORM развернёт в отдельный параметр на игрока. Для полного отчёта передаём один массив.
		condition, value = "= ANY(CAST(? AS integer[]))", array.String()
	}
	return r.db.Raw(`
WITH ranked AS (
    SELECT s.player_id, s.team_id, g.id AS game_id, g.scheduled_at,
           t.name AS tournament, t.league_id,
           ROW_NUMBER() OVER (
               PARTITION BY s.player_id ORDER BY g.scheduled_at DESC, g.id DESC, s.team_id ASC
           ) AS position
    FROM game_team_player_stats s
    JOIN games g ON g.id = s.game_id
    JOIN tournaments t ON t.id = g.tournament_id
    WHERE t.deleted_at IS NULL AND s.player_id `+condition+`
)
SELECT r.player_id, r.scheduled_at, team.name AS team, r.tournament, l.name AS league,
       src.scope, src.external_id
FROM ranked r
JOIN teams team ON team.id = r.team_id
JOIN leagues l ON l.id = r.league_id
LEFT JOIN game_sources src ON src.game_id = r.game_id
WHERE r.position = 1`, value), nil
}
