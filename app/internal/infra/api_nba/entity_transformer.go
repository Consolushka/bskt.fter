package api_nba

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

func (e *EntityTransformer) TransformWithoutPlayers(game GameEntity) games.GameStatEntity {
	duration := 0
	for i := 0; i < game.Periods.Total; i++ {
		if i <= 4 {
			duration += 12
		} else {
			duration += 5
		}
	}

	businessEntity := games.GameStatEntity{
		GameModel: games.GameModel{
			ScheduledAt: time.Time(game.Date.Start),
			Duration:    duration,
		},
		HomeTeamStat: teams.TeamStatEntity{
			TeamModel: teams.TeamModel{
				Name:     game.Teams.Home.Nickname,
				HomeTown: strings.TrimRight(strings.Replace(game.Teams.Home.Name, game.Teams.Home.Nickname, "", 1), " "),
				Alias:    game.Teams.Home.Code,
			},
			GameTeamStatModel: teams.GameTeamStatModel{
				Score:     game.Scores.Home.Points,
				FinalDiff: game.Scores.Home.Points - game.Scores.Visitors.Points,
			},
			PlayerStats: nil,
		},
		AwayTeamStat: teams.TeamStatEntity{
			TeamModel: teams.TeamModel{
				Name:     game.Teams.Visitors.Nickname,
				HomeTown: strings.TrimRight(strings.Replace(game.Teams.Visitors.Name, game.Teams.Visitors.Nickname, "", 1), " "),
				Alias:    game.Teams.Visitors.Code,
			},
			GameTeamStatModel: teams.GameTeamStatModel{
				Score:     game.Scores.Visitors.Points,
				FinalDiff: game.Scores.Visitors.Points - game.Scores.Home.Points,
			},
			PlayerStats: nil,
		},
	}

	return businessEntity
}

// MapPlayerStatistics сверяет строки протокола с игрой и распределяет игроков по командам.
func (e *EntityTransformer) MapPlayerStatistics(response PlayerStatisticResponse, game *games.GameStatEntity) error {
	if len(response.Errors) > 0 {
		return games.ProtocolError("provider rejected player statistics")
	}
	if !game.HasValidExternalTeamIDs() {
		return games.ProtocolError("invalid team IDs")
	}
	homeTeamPlayers := make([]players.PlayerStatisticEntity, 0)
	awayTeamPlayers := make([]players.PlayerStatisticEntity, 0)

	var homePoints, awayPoints int
	for _, playerStat := range response.Response {
		if err := playerStat.validateForGame(game.ExternalGameId); err != nil {
			return err
		}
		playerStatEntity := players.PlayerStatisticEntity{}

		playerStatsErr := e.mapPlayerStatistic(playerStat, &playerStatEntity)
		if playerStatsErr != nil {
			return fmt.Errorf("error mapping player statistic for player %d: %w", playerStat.Player.Id, playerStatsErr)
		}

		switch playerStat.Team.Id {
		case game.HomeTeamExternalId:
			homePoints += playerStat.Points
			homeTeamPlayers = append(homeTeamPlayers, playerStatEntity)
		case game.AwayTeamExternalId:
			awayPoints += playerStat.Points
			awayTeamPlayers = append(awayTeamPlayers, playerStatEntity)
		default:
			return games.ProtocolError("player statistics refer to another team")
		}
	}

	if len(homeTeamPlayers) > 0 && len(awayTeamPlayers) > 0 {
		if err := verifyPoints(game, homePoints, awayPoints); err != nil {
			return err
		}
	}
	game.HomeTeamStat.PlayerStats = homeTeamPlayers
	game.AwayTeamStat.PlayerStats = awayTeamPlayers

	return nil
}

// NewEntityTransformer создаёт преобразователь ответов API NBA.
func NewEntityTransformer() EntityTransformer {
	return EntityTransformer{}
}

func (p PlayerStatisticEntity) validateForGame(gameID string) error {
	if p.Points < 0 || p.Points > 255 {
		return games.ProtocolError(fmt.Sprintf("player %d points outside 0-255", p.Player.Id))
	}
	if p.Game.Id <= 0 || strconv.Itoa(p.Game.Id) != gameID {
		return games.ProtocolError("player statistics refer to another game")
	}
	return nil
}

func verifyPoints(game *games.GameStatEntity, homePoints, awayPoints int) error {
	if score := game.HomeTeamStat.GameTeamStatModel.Score; score != homePoints {
		return games.ProtocolError(fmt.Sprintf("home points: team %d, players %d", score, homePoints))
	}
	if score := game.AwayTeamStat.GameTeamStatModel.Score; score != awayPoints {
		return games.ProtocolError(fmt.Sprintf("away points: team %d, players %d", score, awayPoints))
	}
	return nil
}

func (e *EntityTransformer) mapPlayerStatistic(player PlayerStatisticEntity, playerBusinessEntity *players.PlayerStatisticEntity) error {
	splittedGameTime := strings.Split(player.Min, ":")
	if splittedGameTime[0] == "--" {
		splittedGameTime[0] = "0"
	}
	minutesPlayed, err := strconv.Atoi(splittedGameTime[0])
	if err != nil {
		return errors.New(err.Error())
	}

	var secondsAfterMinutes int
	if len(splittedGameTime) == 1 {
		secondsAfterMinutes = 0
	} else {
		secondsAfterMinutes, err = strconv.Atoi(splittedGameTime[1])
		if err != nil {
			return errors.New(err.Error())
		}
	}

	secondsPlayed := minutesPlayed*60 + secondsAfterMinutes
	plsMin, err := strconv.Atoi(player.PlusMinus)
	if err != nil {
		return errors.New(err.Error())
	}

	fgp, err := strconv.ParseFloat(player.Fgp, 32)
	if err != nil {
		return errors.New(err.Error())
	}

	*playerBusinessEntity = players.PlayerStatisticEntity{
		PlayerExternalId: strconv.Itoa(player.Player.Id),
		PlayerModel: players.PlayerModel{
			FullName: player.Player.Firstname + " " + player.Player.Lastname,
		},
		GameTeamPlayerStatModel: players.GameTeamPlayerStatModel{
			PlayedSeconds:        secondsPlayed,
			PlsMin:               int8(plsMin),
			Points:               uint8(player.Points),
			Rebounds:             uint8(player.TotReb),
			Assists:              uint8(player.Assists),
			Steals:               uint8(player.Steals),
			Blocks:               uint8(player.Blocks),
			FieldGoalsPercentage: statsutil.FromPercentage100(fgp),
			Turnovers:            uint8(player.Turnovers),
		},
	}

	return nil
}
