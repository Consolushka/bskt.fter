package api_basketball

import (
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/players"
	"IMP/app/internal/core/teams"
	"IMP/app/pkg/statsutil"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type EntityTransformer struct {
}

// MapLeaguePeriod выбирает из ответа /leagues сезон по его идентификатору и
// возвращает плановые даты начала и конца. Чистая функция: только разбор и маппинг,
// никаких сетевых вызовов.
func (e *EntityTransformer) MapLeaguePeriod(resp LeaguesResponse, season string) (time.Time, time.Time, error) {
	if len(resp.Response) == 0 {
		return time.Time{}, time.Time{}, errors.New("empty leagues response")
	}

	for _, s := range resp.Response[0].Seasons {
		if string(s.Season) != season {
			continue
		}

		start, err := time.Parse("2006-01-02", s.Start)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("parse start %q returned error: %w", s.Start, err)
		}
		end, err := time.Parse("2006-01-02", s.End)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("parse end %q returned error: %w", s.End, err)
		}

		return start, end, nil
	}

	return time.Time{}, time.Time{}, fmt.Errorf("season %q not found in leagues response", season)
}

func (e *EntityTransformer) TransformWithoutPlayers(game GameEntity) games.GameStatEntity {
	// Assume 12 mins for quarter by default if it's NBA, or maybe just look at the quarters
	// api-basketball doesn't explicitly tell quarter duration, but we can assume standard 4 quarters + overtimes
	duration := 48 // 4 * 12
	if game.Scores.Home.OverTime != nil || game.Scores.Away.OverTime != nil {
		duration += 5 // standard overtime
	}

	businessEntity := games.GameStatEntity{
		GameModel: games.GameModel{
			ScheduledAt: time.Time(game.Date),
			Duration:    duration,
		},
		HomeTeamStat: teams.TeamStatEntity{
			TeamModel: teams.TeamModel{
				Name: game.Teams.Home.Name,
			},
			GameTeamStatModel: teams.GameTeamStatModel{
				Score:     game.Scores.Home.Total,
				FinalDiff: game.Scores.Home.Total - game.Scores.Away.Total,
			},
			PlayerStats: nil,
		},
		AwayTeamStat: teams.TeamStatEntity{
			TeamModel: teams.TeamModel{
				Name: game.Teams.Away.Name,
			},
			GameTeamStatModel: teams.GameTeamStatModel{
				Score:     game.Scores.Away.Total,
				FinalDiff: game.Scores.Away.Total - game.Scores.Home.Total,
			},
			PlayerStats: nil,
		},
	}

	return businessEntity
}

// MapPlayerStatistics сверяет строки протокола с игрой и распределяет игроков по командам.
func (e *EntityTransformer) MapPlayerStatistics(response PlayerStatsResponse, game *games.GameStatEntity) error {
	if len(response.Errors) > 0 {
		return games.ProtocolError("provider rejected player statistics")
	}
	if !game.HasValidExternalTeamIDs() {
		return games.ProtocolError("invalid team IDs")
	}
	homeTeamPlayers := make([]players.PlayerStatisticEntity, 0)
	awayTeamPlayers := make([]players.PlayerStatisticEntity, 0)

	for _, playerStat := range response.Response {
		if playerStat.Game.Id <= 0 || strconv.Itoa(playerStat.Game.Id) != game.ExternalGameId {
			return games.ProtocolError("player statistics refer to another game")
		}
		playerStatEntity := players.PlayerStatisticEntity{}

		err := e.mapPlayerStatistic(playerStat, &playerStatEntity)
		if err != nil {
			return fmt.Errorf("error mapping player statistic for player %d: %w", playerStat.Player.Id, err)
		}

		switch playerStat.Team.Id {
		case game.HomeTeamExternalId:
			homeTeamPlayers = append(homeTeamPlayers, playerStatEntity)
		case game.AwayTeamExternalId:
			awayTeamPlayers = append(awayTeamPlayers, playerStatEntity)
		default:
			return games.ProtocolError("player statistics refer to another team")
		}
	}

	game.HomeTeamStat.PlayerStats = homeTeamPlayers
	game.AwayTeamStat.PlayerStats = awayTeamPlayers

	return nil
}

// NewEntityTransformer создаёт преобразователь ответов API Basketball.
func NewEntityTransformer() EntityTransformer {
	return EntityTransformer{}
}

func (e *EntityTransformer) mapPlayerStatistic(player PlayerStatsEntity, playerBusinessEntity *players.PlayerStatisticEntity) error {
	secondsPlayed := 0
	if player.Minutes != "" {
		splittedGameTime := strings.Split(player.Minutes, ":")
		minutesPlayed, err := strconv.Atoi(splittedGameTime[0])
		if err == nil {
			secondsAfterMinutes := 0
			if len(splittedGameTime) > 1 {
				secondsAfterMinutes, _ = strconv.Atoi(splittedGameTime[1])
			}
			secondsPlayed = minutesPlayed*60 + secondsAfterMinutes
		}
	}

	fgp := 0.0
	if player.FieldGoals.Percentage != nil {
		fgp = *player.FieldGoals.Percentage
	} else if player.FieldGoals.Attempts != nil && *player.FieldGoals.Attempts > 0 && player.FieldGoals.Total != nil {
		fgp = (float64(*player.FieldGoals.Total) / float64(*player.FieldGoals.Attempts)) * 100
	}

	*playerBusinessEntity = players.PlayerStatisticEntity{
		PlayerExternalId: strconv.Itoa(player.Player.Id),
		PlayerModel: players.PlayerModel{
			FullName: player.Player.Name,
		},
		GameTeamPlayerStatModel: players.GameTeamPlayerStatModel{
			PlayedSeconds:        secondsPlayed,
			PlsMin:               0, // api-basketball doesn't seem to have +/- in player stats in the example I got
			Points:               uint8(player.Points),
			Rebounds:             uint8(player.Rebounds.Total),
			Assists:              uint8(player.Assists),
			Steals:               0, // not in basic player stats example
			Blocks:               0, // not in basic player stats example
			FieldGoalsPercentage: statsutil.FromPercentage100(fgp),
			Turnovers:            0, // not in basic player stats example
		},
	}

	return nil
}
