package sportoteka

import (
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/players"
	"IMP/app/internal/core/teams"
	"IMP/app/pkg/statsutil"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// entityTransformer преобразует протокол источника в статистику игры.
type entityTransformer struct {
}

// newEntityTransformer создаёт преобразователь протоколов.
func newEntityTransformer() entityTransformer {
	return entityTransformer{}
}

// Transform проверяет принадлежность блоков сторонам и итоговый счёт до разбора игроков.
func (e *entityTransformer) Transform(game GameBoxScoreEntity) (games.GameStatEntity, error) {
	g := game.Game
	if err := g.checkPeriods(); err != nil {
		return games.GameStatEntity{}, err
	}
	if !g.ValidTime() {
		return games.GameStatEntity{}, errors.New("invalid start time")
	}
	if game.Team1.TeamId <= 0 || game.Team2.TeamId <= 0 || game.Team1.TeamId == game.Team2.TeamId {
		return games.GameStatEntity{}, errors.New("invalid team IDs")
	}
	sides, err := game.checkedSides()
	if err != nil {
		return games.GameStatEntity{}, err
	}
	home, homeErr := e.teamTransform(game.Team1, *sides[0], *sides[1].Total.Points)
	away, awayErr := e.teamTransform(game.Team2, *sides[1], *sides[0].Total.Points)
	if homeErr != nil || awayErr != nil {
		return games.GameStatEntity{HomeTeamStat: home, AwayTeamStat: away}, errors.Join(homeErr, awayErr)
	}
	return games.GameStatEntity{
		Periods:      *g.Periods,
		GameModel:    games.GameModel{ScheduledAt: time.Time(g.ScheduledTime)},
		HomeTeamStat: home,
		AwayTeamStat: away,
	}, nil
}

// ValidTime отличает назначенное время от условной полуночи.
func (g GameInfoEntity) ValidTime() bool {
	return (g.HasTime == nil || *g.HasTime) && g.LocalTime != "--:--" && !time.Time(g.ScheduledTime).IsZero()
}

var errMissingStats = errors.New("missing player stats")

var periodScore = regexp.MustCompile(`^[0-9]+\s*:\s*[0-9]+$`)

func (g GameInfoEntity) checkPeriods() error {
	if g.Periods == nil || *g.Periods <= 0 {
		return errors.New("invalid number of periods")
	}
	if strings.TrimSpace(g.FullScore) == "" {
		return nil
	}
	count := 0
	for score := range strings.SplitSeq(g.FullScore, ",") {
		if !periodScore.MatchString(strings.TrimSpace(score)) {
			return errors.New("invalid fullScore")
		}
		count++
	}
	if count != *g.Periods {
		return errors.New("periods disagree with fullScore")
	}
	return nil
}

func (g GameBoxScoreEntity) checkedSides() ([2]*TeamBoxScoreEntity, error) {
	var sides [2]*TeamBoxScoreEntity
	for i := range g.Teams {
		team := &g.Teams[i]
		if team.TeamNumber == 0 {
			continue
		}
		n := team.TeamNumber - 1
		if n < 0 || n > 1 || sides[n] != nil {
			return sides, errors.New("unexpected or repeated side")
		}
		sides[n] = team
	}
	for n, header := range []TeamInfoEntity{g.Team1, g.Team2} {
		team := sides[n]
		if team == nil || team.TeamId != header.TeamId {
			return sides, errors.New("missing or mismatched team")
		}
		score := []*int{g.Game.Score1, g.Game.Score2}[n]
		if team.Total.Points == nil || score != nil && *team.Total.Points != *score {
			return sides, errors.New("missing or mismatched team points")
		}
	}
	return sides, nil
}

func (e *entityTransformer) teamTransform(info TeamInfoEntity, team TeamBoxScoreEntity, opponent int) (teams.TeamStatEntity, error) {
	// Пустой срез означает ноль пригодных строк. При ошибке разбора число неизвестно (nil).
	result := teams.TeamStatEntity{PlayerStats: []players.PlayerStatisticEntity{},
		TeamModel:         teams.TeamModel{Name: info.Name, HomeTown: info.RegionName, Alias: teams.ProviderAlias(info.AbcName, info.Name)},
		GameTeamStatModel: teams.GameTeamStatModel{Score: *team.Total.Points, FinalDiff: *team.Total.Points - opponent},
	}
	var missing error
	for _, player := range team.Starts {
		if player.StartRole != "Player" {
			continue
		}
		if player.TeamNumber != 0 && player.TeamNumber != team.TeamNumber {
			return teams.TeamStatEntity{}, errors.New("player on wrong side")
		}
		stat, err := e.playerTransform(player)
		if errors.Is(err, errMissingStats) {
			missing = err
			continue
		}
		if err != nil {
			return teams.TeamStatEntity{}, err
		}
		result.PlayerStats = append(result.PlayerStats, stat)
	}
	return result, missing
}

func (e *entityTransformer) playerTransform(player TeamBoxScoreStartEntity) (players.PlayerStatisticEntity, error) {
	var id string
	if player.PersonId != nil {
		id = strconv.Itoa(*player.PersonId)
	}
	if player.Stats == nil {
		return players.PlayerStatisticEntity{}, fmt.Errorf("%w for player %s", errMissingStats, id)
	}
	var parsedBirth time.Time
	if player.Birthday != "" {
		var err error
		parsedBirth, err = time.Parse("2006-01-02T15:04:05", player.Birthday)
		if err != nil {
			return players.PlayerStatisticEntity{}, fmt.Errorf("invalid birth date for player %s", id)
		}
	}
	playerAttempts := player.Stats.Shot2 + player.Stats.Shot3
	percentage := statsutil.FromRatio(player.Stats.Goal2+player.Stats.Goal3, playerAttempts)
	return players.PlayerStatisticEntity{
		PlayerExternalId: id,
		PlayerModel: players.PlayerModel{
			FullName:  strings.TrimSpace(player.LastName + " " + player.FirstName),
			BirthDate: parsedBirth,
		},
		GameTeamPlayerStatModel: players.GameTeamPlayerStatModel{
			PlayedSeconds:        player.Stats.Second,
			PlsMin:               int8(player.Stats.PlusMinus),
			Points:               uint8(player.Stats.Points),
			Rebounds:             uint8(player.Stats.DefReb + player.Stats.OffReb),
			Assists:              uint8(player.Stats.Assist),
			Steals:               uint8(player.Stats.Steal),
			Blocks:               uint8(player.Stats.Block),
			Turnovers:            uint8(player.Stats.Turnover),
			FieldGoalsPercentage: percentage,
		},
	}, nil
}
