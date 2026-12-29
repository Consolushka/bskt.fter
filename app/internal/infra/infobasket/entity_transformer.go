package infobasket

import (
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/players"
	"IMP/app/internal/core/teams"
	"IMP/app/pkg/statsutil"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// EntityTransformer преобразует протокол источника в статистику игры.
type EntityTransformer struct{}

// NewEntityTransformer создаёт преобразователь протоколов.
func NewEntityTransformer() EntityTransformer {
	return EntityTransformer{}
}

// Transform сохраняет московские часы в прежнем ключе игры без сдвига часового пояса.
func (e *EntityTransformer) Transform(game GameBoxScoreResponse) (games.GameStatEntity, error) {
	at, err := time.Parse("02.01.2006 15.04", game.GameDate+" "+game.GameTimeMsk)
	if err != nil || game.HasTime != nil && !*game.HasTime || game.GameTime == "--:--" {
		return games.GameStatEntity{}, errors.New("invalid game start time")
	}
	sides, err := game.checkedSides()
	if err != nil {
		return games.GameStatEntity{}, err
	}
	home, err := e.transformTeam(*sides[0], sides[1].Score)
	if err != nil {
		return games.GameStatEntity{}, err
	}
	away, err := e.transformTeam(*sides[1], sides[0].Score)
	if err != nil {
		return games.GameStatEntity{}, err
	}
	duration := min(max(game.MaxPeriod, 0), 5)*10 + max(game.MaxPeriod-5, 0)*5
	return games.GameStatEntity{
		GameModel:    games.GameModel{ScheduledAt: at, Duration: duration},
		HomeTeamStat: home, AwayTeamStat: away, HomeTeamExternalId: sides[0].TeamID, AwayTeamExternalId: sides[1].TeamID,
	}, nil
}

func (g GameBoxScoreResponse) checkedSides() ([2]*TeamBoxScoreDto, error) {
	var sides [2]*TeamBoxScoreDto
	for i := range g.GameTeams {
		team := &g.GameTeams[i]
		n := team.TeamNumber - 1
		if n < 0 || n > 1 || sides[n] != nil || team.TeamID <= 0 {
			return sides, errors.New("invalid team block")
		}
		sides[n] = team
	}
	if sides[0] == nil || sides[1] == nil || sides[0].TeamID == sides[1].TeamID {
		return sides, errors.New("missing or duplicate team")
	}
	return sides, nil
}

func (e *EntityTransformer) transformTeam(team TeamBoxScoreDto, opponentScore int) (teams.TeamStatEntity, error) {
	playerStats := make([]players.PlayerStatisticEntity, 0, len(team.Players))
	for _, player := range team.Players {
		if player.TeamNumber != 0 && player.TeamNumber != team.TeamNumber {
			return teams.TeamStatEntity{}, fmt.Errorf("wrong side for player %d", player.PersonID)
		}
		stat, err := playersTrans(player)
		if err != nil {
			return teams.TeamStatEntity{}, err
		}
		playerStats = append(playerStats, stat)
	}
	return teams.TeamStatEntity{
		TeamModel: teams.TeamModel{
			Name:     team.TeamName.CompTeamNameEn,
			HomeTown: team.TeamName.CompTeamRegionNameEn,
			Alias:    teams.ProviderAlias(team.TeamName.CompTeamAbcNameEn, team.TeamName.CompTeamNameEn),
		},
		GameTeamStatModel: teams.GameTeamStatModel{
			Score:     team.Score,
			FinalDiff: team.Score - opponentScore,
		},
		PlayerStats: playerStats,
	}, nil
}

func playersTrans(playerStat PlayerBoxScoreDto) (players.PlayerStatisticEntity, error) {
	var parsedBirth time.Time
	if playerStat.PersonBirth != "" {
		var err error
		parsedBirth, err = time.Parse("02.01.2006", playerStat.PersonBirth)
		if err != nil {
			return players.PlayerStatisticEntity{}, fmt.Errorf("invalid birth date for player %d", playerStat.PersonID)
		}
	}
	playerName := playerStat.PersonNameEn
	if playerName == "New Player" {
		playerName = playerStat.PersonNameRu
	}

	playerAttempts := playerStat.Shot2 + playerStat.Shot3
	percentage := statsutil.FromRatio(playerStat.Goal2+playerStat.Goal3, playerAttempts)
	return players.PlayerStatisticEntity{
		PlayerExternalId: strconv.Itoa(playerStat.PersonID),
		PlayerModel: players.PlayerModel{
			FullName:  playerName,
			BirthDate: parsedBirth,
		},
		GameTeamPlayerStatModel: players.GameTeamPlayerStatModel{
			PlayedSeconds:        playerStat.Seconds,
			PlsMin:               int8(playerStat.PlusMinus),
			Points:               uint8(playerStat.Points),
			Rebounds:             uint8(playerStat.Rebound),
			Assists:              uint8(playerStat.Assist),
			Steals:               uint8(playerStat.Steal),
			Blocks:               uint8(playerStat.Blocks),
			Turnovers:            uint8(playerStat.Turnover),
			FieldGoalsPercentage: percentage,
		},
	}, nil
}
