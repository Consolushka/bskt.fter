package espn

import (
	"IMP/app/internal/core/externalid"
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

type EntityTransformer struct{}

func NewEntityTransformer() EntityTransformer {
	return EntityTransformer{}
}

// TransformEvent превращает событие scoreboard в игру. ok == false: событие отфильтровано
// (не завершено, предсезонка, звёздный уикенд). Ошибка — только для завершённого
// события, которое не разбирается; вызывающий решает, что с ним делать.
func (e EntityTransformer) TransformEvent(event EventEntity) (games.GameStatEntity, bool, error) {
	if !isImportable(event) {
		return games.GameStatEntity{}, false, nil
	}
	comp := event.Competitions[0]

	home, away, err := comp.competitors()
	if err != nil {
		return games.GameStatEntity{}, false, fmt.Errorf("event %s: %w", event.Id, err)
	}

	game := games.GameStatEntity{ExternalGameId: string(event.Id)}
	game.HomeTeamStat = teamStat(home.Team, 0, 0)
	game.AwayTeamStat = teamStat(away.Team, 0, 0)
	game.HomeTeamExternalId, err = strconv.Atoi(home.Team.Id)
	if err != nil {
		return game, false, errors.New("invalid home team ID")
	}
	game.AwayTeamExternalId, err = strconv.Atoi(away.Team.Id)
	if err != nil {
		return game, false, errors.New("invalid away team ID")
	}
	scheduledAt, err := comp.checkedStart(game.ExternalGameId, event.Date)
	if err != nil {
		return game, false, err
	}
	game.GameModel.ScheduledAt = scheduledAt
	// Без id игра прошла бы мимо обогащения и сохранилась бы без игроков — навсегда.
	if ok, _ := externalid.ESPN(string(event.Id)); !ok {
		return game, false, errors.New("event without id")
	}
	homeScore, err := strconv.Atoi(home.Score)
	if err != nil {
		return game, false, fmt.Errorf("event %s: home score: %w", event.Id, err)
	}
	awayScore, err := strconv.Atoi(away.Score)
	if err != nil {
		return game, false, fmt.Errorf("event %s: away score: %w", event.Id, err)
	}
	overtimes := max(0, comp.Status.Period-regulationPeriods)
	game.GameModel.Duration = regulationPeriods*regulationPeriodMinutes + overtimes*overtimePeriodMinutes
	game.HomeTeamStat = teamStat(home.Team, homeScore, awayScore)
	game.AwayTeamStat = teamStat(away.Team, awayScore, homeScore)
	return game, true, nil
}

// MapBoxScore раскладывает игроков из summary по командам игры.
func (e EntityTransformer) MapBoxScore(resp SummaryResponse, game *games.GameStatEntity) error {
	if err := verifySummary(resp, *game); err != nil {
		return err
	}
	game.HomeTeamStat.PlayerStats = nil
	game.AwayTeamStat.PlayerStats = nil
	seenHome, seenAway := false, false

	for _, block := range resp.Boxscore.Players {
		teamId, err := strconv.Atoi(block.Team.Id)
		if err != nil {
			return fmt.Errorf("box score team id %q: %w", block.Team.Id, err)
		}

		var target *teams.TeamStatEntity
		switch teamId {
		case game.HomeTeamExternalId:
			if seenHome {
				return games.ProtocolError("duplicate home box score")
			}
			target, seenHome = &game.HomeTeamStat, true
		case game.AwayTeamExternalId:
			if seenAway {
				return games.ProtocolError("duplicate away box score")
			}
			target, seenAway = &game.AwayTeamStat, true
		default:
			return fmt.Errorf("box score team %s is neither home nor away", block.Team.Id)
		}

		if len(block.Statistics) == 0 || len(block.Statistics[0].Athletes) == 0 {
			continue
		}
		result, err := mapPlayers(block.Statistics[0])
		if err != nil {
			return err
		}
		target.PlayerStats = result
	}

	return nil
}

// VerifyTotals сверяет сумму по игрокам с итогами команды: если не сходится,
// разбор box score нельзя сохранять — данные неполные или перепутаны.
func (e EntityTransformer) VerifyTotals(game games.GameStatEntity) error {
	if err := verifyTeam(game, game.HomeTeamStat); err != nil {
		return err
	}
	return verifyTeam(game, game.AwayTeamStat)
}

// MapAthleteBio сохраняет каждое доступное поле независимо от заполнения второго.
func (e EntityTransformer) MapAthleteBio(resp AthleteResponse) (players.PlayerBioEntity, error) {
	bio := players.PlayerBioEntity{FullName: strings.TrimSpace(resp.DisplayName)}
	if resp.DateOfBirth == "" {
		return bio, nil
	}
	day, err := time.Parse(time.DateOnly, resp.DateOfBirth)
	if err != nil {
		day, err = parseEventDate(resp.DateOfBirth)
	}
	if err != nil {
		return players.PlayerBioEntity{}, errors.New("invalid dateOfBirth")
	}
	bio.BirthDate = players.CalendarDay(day)
	return bio, nil
}

// Коды команд в БД заданы первым провайдером (api-sports), а заголовок игры
// входит в unique-индекс games — расходящиеся аббревиатуры ESPN приводим к ним.
var canonicalTeamCode = map[string]string{
	"GS":   "GSW",
	"NO":   "NOP",
	"NY":   "NYK",
	"SA":   "SAS",
	"UTAH": "UTA",
	"WSH":  "WAS",
}

func teamCode(abbreviation string) string {
	if code, ok := canonicalTeamCode[abbreviation]; ok {
		return code
	}
	return abbreviation
}

const (
	seasonTypeRegular    = 2
	seasonTypePostseason = 3
	seasonTypePlayIn     = 5

	competitionTypeAllStar = "ALLSTAR"

	regulationPeriods       = 4
	regulationPeriodMinutes = 12
	overtimePeriodMinutes   = 5

	// ESPN отдаёт минуты без секунд; запасной разбор — time.RFC3339.
	eventDateLayout = "2006-01-02T15:04Z07:00"
)

var requiredLabels = []string{"MIN", "PTS", "REB", "AST", "TO", "STL", "BLK", "FG", "+/-"}

func isImportable(event EventEntity) bool {
	if len(event.Competitions) == 0 {
		return false
	}
	comp := event.Competitions[0]
	if !comp.Status.Type.Completed || comp.Type.Abbreviation == competitionTypeAllStar {
		return false
	}
	switch event.Season.Type {
	case seasonTypeRegular, seasonTypePostseason, seasonTypePlayIn:
		return true
	}
	return false
}

func (c CompetitionEntity) competitors() (home, away *CompetitorEntity, err error) {
	for i := range c.Competitors {
		side := &c.Competitors[i]
		switch side.HomeAway {
		case "home":
			home = side
		case "away":
			away = side
		}
	}
	if home == nil || away == nil || len(c.Competitors) != 2 {
		return nil, nil, errors.New("home or away competitor missing")
	}
	return home, away, nil
}

func (c CompetitionEntity) checkedStart(eventID, eventDate string) (time.Time, error) {
	scheduledAt, err := parseEventDate(eventDate)
	if err != nil {
		return time.Time{}, fmt.Errorf("event %s: date %q: %w", eventID, eventDate, err)
	}
	if c.TimeValid != nil && !*c.TimeValid {
		return time.Time{}, errors.New("invalid event time")
	}
	if c.Date != "" {
		at, err := parseEventDate(c.Date)
		if err != nil || !at.Equal(scheduledAt) {
			return time.Time{}, errors.New("conflicting competition date")
		}
	}
	return scheduledAt, nil
}

func parseEventDate(date string) (time.Time, error) {
	if t, err := time.Parse(eventDateLayout, date); err == nil {
		return t, nil
	}
	t, err := time.Parse(time.RFC3339, date)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse date: %w", err)
	}
	return t, nil
}

func teamStat(team TeamEntity, score, opponentScore int) teams.TeamStatEntity {
	return teams.TeamStatEntity{
		TeamModel: teams.TeamModel{
			Name:     team.Name,
			HomeTown: team.Location,
			Alias:    teamCode(team.Abbreviation),
		},
		GameTeamStatModel: teams.GameTeamStatModel{
			Score:     score,
			FinalDiff: score - opponentScore,
		},
	}
}

func verifySummary(resp SummaryResponse, game games.GameStatEntity) error {
	if resp.Header.Id != "" && resp.Header.Id != game.ExternalGameId {
		return games.ProtocolError("summary event ID mismatch")
	}
	if len(resp.Header.Competitions) == 0 {
		return games.ProtocolError("summary competition missing")
	}
	comp := resp.Header.Competitions[0]
	if done := comp.Status.Type.Completed; done != nil && !*done {
		return games.ProtocolError("summary game is unfinished")
	}
	if comp.Date != "" {
		at, err := parseEventDate(comp.Date)
		if err != nil || !at.Equal(game.GameModel.ScheduledAt) {
			return games.ProtocolError("summary date mismatch")
		}
	}
	return comp.verifyTeams(game)
}

func (c SummaryCompetition) verifyTeams(game games.GameStatEntity) error {
	if len(c.Competitors) != 2 {
		return games.ProtocolError("summary competitors missing")
	}
	seen := map[string]bool{}
	for _, side := range c.Competitors {
		id, score := game.HomeTeamExternalId, game.HomeTeamStat.GameTeamStatModel.Score
		if side.HomeAway == "away" {
			id, score = game.AwayTeamExternalId, game.AwayTeamStat.GameTeamStatModel.Score
		} else if side.HomeAway != "home" {
			return games.ProtocolError("unknown summary side")
		}
		if seen[side.HomeAway] || side.Team.Id != strconv.Itoa(id) || side.Score != strconv.Itoa(score) {
			return games.ProtocolError("summary team or score mismatch")
		}
		seen[side.HomeAway] = true
	}
	return nil
}

func mapPlayers(stats PlayersStatisticsEntity) ([]players.PlayerStatisticEntity, error) {
	index := make(map[string]int, len(stats.Labels))
	for i, label := range stats.Labels {
		index[label] = i
	}
	for _, label := range requiredLabels {
		if _, ok := index[label]; !ok {
			return nil, fmt.Errorf("box score label %q missing", label)
		}
	}

	result := []players.PlayerStatisticEntity{}
	for _, a := range stats.Athletes {
		if a.DidNotPlay || len(a.Stats) == 0 {
			continue
		}
		if len(a.Stats) != len(stats.Labels) {
			return nil, fmt.Errorf("athlete %s: stats length %d != labels %d", a.Athlete.Id, len(a.Stats), len(stats.Labels))
		}
		// ESPN иногда отдаёт игрока со скамейки без пометки «не играл», но с минутами "--".
		// Если у него всё же есть очки, это поймает сверка итогов команды.
		if a.Stats[index["MIN"]] == "--" {
			continue
		}
		p, err := mapAthlete(index, a)
		if err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, nil
}

func mapAthlete(index map[string]int, a AthleteStatsEntity) (players.PlayerStatisticEntity, error) {
	num := func(label string) (int, error) {
		v := a.Stats[index[label]]
		n, err := strconv.Atoi(v)
		if err != nil {
			return 0, fmt.Errorf("athlete %s: %s %q: %w", a.Athlete.Id, label, v, err)
		}
		return n, nil
	}

	vals := map[string]int{}
	for _, label := range requiredLabels {
		if label == "FG" {
			continue
		}
		n, err := num(label)
		if err != nil {
			return players.PlayerStatisticEntity{}, err
		}
		vals[label] = n
	}

	if vals["PTS"] < 0 || vals["PTS"] > 255 {
		return players.PlayerStatisticEntity{}, games.ProtocolError("player points outside 0-255")
	}
	fg := a.Stats[index["FG"]]
	madeStr, attemptedStr, _ := strings.Cut(fg, "-")
	made, err := strconv.Atoi(madeStr)
	if err != nil {
		return players.PlayerStatisticEntity{}, fmt.Errorf("athlete %s: FG %q: %w", a.Athlete.Id, fg, err)
	}
	attempted, err := strconv.Atoi(attemptedStr)
	if err != nil {
		return players.PlayerStatisticEntity{}, fmt.Errorf("athlete %s: FG %q: %w", a.Athlete.Id, fg, err)
	}

	return players.PlayerStatisticEntity{
		PlayerModel:      players.PlayerModel{FullName: a.Athlete.DisplayName},
		PlayerExternalId: a.Athlete.Id,
		GameTeamPlayerStatModel: players.GameTeamPlayerStatModel{
			PlayedSeconds:        vals["MIN"] * 60,
			PlsMin:               int8(vals["+/-"]),
			Points:               uint8(vals["PTS"]),
			Assists:              uint8(vals["AST"]),
			Rebounds:             uint8(vals["REB"]),
			Steals:               uint8(vals["STL"]),
			Blocks:               uint8(vals["BLK"]),
			Turnovers:            uint8(vals["TO"]),
			FieldGoalsPercentage: statsutil.FromRatio(made, attempted),
		},
	}, nil
}

func verifyTeam(game games.GameStatEntity, stat teams.TeamStatEntity) error {
	alias := stat.TeamModel.Alias

	played := len(stat.PlayerStats)
	if played == 0 {
		return fmt.Errorf("team %s: no players with stats", alias)
	}

	sumPoints, sumSeconds := 0, 0
	for _, p := range stat.PlayerStats {
		sumPoints += int(p.GameTeamPlayerStatModel.Points)
		sumSeconds += p.GameTeamPlayerStatModel.PlayedSeconds
	}
	if sumPoints != stat.GameTeamStatModel.Score {
		return fmt.Errorf("team %s: players points %d, team total %d", alias, sumPoints, stat.GameTeamStatModel.Score)
	}

	sumMinutes := sumSeconds / 60
	expectedMinutes := 5 * game.GameModel.Duration
	tolerance := (played + 1) / 2
	diff := sumMinutes - expectedMinutes
	if diff < 0 {
		diff = -diff
	}
	if diff > tolerance {
		return fmt.Errorf("team %s: players minutes %d, expected %d ± %d", alias, sumMinutes, expectedMinutes, tolerance)
	}
	return nil
}
