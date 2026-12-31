package infobasket

import (
	"IMP/app/internal/adapters/stats_provider/calendar"
	"IMP/app/internal/core/externalid"
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/players"
	"IMP/app/internal/ports"
	"IMP/app/internal/service/remote_cache_loader"
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	// Расписание сверяется с московским временем. Описание часовых поясов встраиваем
	// в программу, иначе на сервере без этой базы сверка молча отключится.
	_ "time/tzdata"
)

// Adapter читает расписание и проверяет актуальные протоколы соревнования.
type Adapter struct {
	client      ClientInterface
	source      Endpoints
	transformer EntityTransformer
	compId      int
	options     ports.PollOptions
}

// NewAdapter связывает клиента с соревнованием. Поддомен для scope и кеша расписания берётся из source.
func NewAdapter(client ClientInterface, source Endpoints, transformer EntityTransformer, compId int, options ports.PollOptions) Adapter {
	return Adapter{client: client, source: source, transformer: transformer, compId: compId, options: options}
}

// Source возвращает правила номеров и адреса источника.
func (i Adapter) Source() ports.StatsSource { return i.source }

// RegulationMinutes возвращает длину матча без овертайма, если в турнире она не указана.
func (i Adapter) RegulationMinutes() int { return 40 }

// NeedsBio всегда отвечает «нет»: все данные игрока уже есть в протоколе.
func (i Adapter) NeedsBio(_ players.PlayerModel) bool {
	return false
}

// TeamIdScope разделяет базы номеров у разных поддоменов.
func (i Adapter) TeamIdScope() string { return i.source.Scope() }

// GetPlayerBio не делает запроса, данные игрока уже есть в протоколе.
func (i Adapter) GetPlayerBio(string) (players.PlayerBioEntity, error) {
	return players.PlayerBioEntity{}, nil
}

// EnrichGameStats возвращает протокол, полученный при чтении расписания.
func (i Adapter) EnrichGameStats(game games.GameStatEntity) (games.GameStatEntity, error) {
	if _, err := externalid.Numeric(game.ExternalGameId); err != nil {
		return game, fmt.Errorf("game: %w", err)
	}
	return game, nil
}

// GetGamesStatsByPeriod при ручном запуске обходит кеш. Для уточнения переносов нужен один свежий календарь на проход.
func (i Adapter) GetGamesStatsByPeriod(from, to time.Time) ([]games.GameStatEntity, error) {
	fresh := sync.OnceValues(func() ([]GameScheduleDto, error) {
		return i.client.ScheduledGames(i.compId)
	})
	schedule, err := i.loadSchedule(fresh)
	if err != nil {
		return nil, err
	}
	entries := make(map[calendar.GameID][]scheduledGame)
	var order []calendar.GameID
	for _, row := range schedule {
		entry, parseErr := parseSchedule(row)
		if parseErr != nil {
			calendar.Skip(i.options, i.TeamIdScope(), entry.game, "invalid schedule date")
			continue
		}
		if !entry.inPeriod(from, to) {
			continue
		}
		if row.GameID <= 0 {
			calendar.Skip(i.options, i.TeamIdScope(), entry.game, "invalid game ID")
			continue
		}
		if len(entries[row.GameID]) == 0 {
			order = append(order, row.GameID)
		}
		entries[row.GameID] = append(entries[row.GameID], entry)
	}
	var result []games.GameStatEntity
	for _, id := range order {
		entry, reason := mergeSchedule(entries[id])
		if reason != "" {
			calendar.Skip(i.options, i.TeamIdScope(), entry.game, reason)
			continue
		}
		game, ok := i.readInfobasket(entry, fresh)
		if ok {
			result = append(result, game)
		}
	}
	return result, nil
}

var _ ports.TeamIdScopeProvider = (*Adapter)(nil)
var _ ports.StatsProvider = (*Adapter)(nil)

type scheduledGame struct {
	game    games.GameStatEntity
	at      time.Time
	moscow  time.Time
	dayOnly bool
}

func (i Adapter) loadSchedule(fresh func() ([]GameScheduleDto, error)) ([]GameScheduleDto, error) {
	var schedule []GameScheduleDto
	var err error
	if i.options.Manual {
		schedule, err = fresh()
	} else {
		resource := NewInfobasketCachedResource(func(int) ([]GameScheduleDto, error) { return fresh() }, i.compId, i.source.leadHost)
		schedule, err = remote_cache_loader.LoadLocalFile[[]GameScheduleDto](resource)
	}
	if err != nil {
		return nil, fmt.Errorf("read Infobasket schedule: %w", err)
	}
	if schedule == nil {
		return nil, errors.New("missing Infobasket schedule")
	}
	return schedule, nil
}

func (s scheduledGame) inPeriod(from, to time.Time) bool {
	if s.dayOnly {
		return !s.at.After(to) && s.at.AddDate(0, 0, 1).After(from)
	}
	return !s.at.Before(from) && !s.at.After(to)
}

func parseSchedule(row GameScheduleDto) (scheduledGame, error) {
	var entry scheduledGame
	game := &entry.game
	game.ExternalGameId = strconv.Itoa(int(row.GameID))
	game.HomeTeamExternalId, game.AwayTeamExternalId = row.TeamAid, row.TeamBid
	game.HomeTeamStat.TeamModel.Name, game.AwayTeamStat.TeamModel.Name = cmp.Or(row.CompTeamNameAen, row.TeamNameAen), cmp.Or(row.CompTeamNameBen, row.TeamNameBen)
	day, err := time.Parse("02.01.2006", row.GameDate)
	if err != nil {
		return entry, errors.New("invalid calendar day")
	}
	game.RetryDateUTC = day
	entry.at, err = time.Parse("02.01.2006 15:04", row.GameDate+" "+row.GameTime)
	entry.dayOnly = err != nil || row.HasTime != nil && !*row.HasTime
	if entry.dayOnly {
		entry.at = day
		return entry, nil
	}
	if millis, ok := strings.CutPrefix(row.GameDateTimeMoscow, "/Date("); ok && strings.HasSuffix(millis, ")/") {
		n, parseErr := strconv.ParseInt(strings.TrimSuffix(millis, ")/"), 10, 64)
		zone, zoneErr := time.LoadLocation("Europe/Moscow")
		if parseErr == nil && zoneErr == nil {
			entry.moscow = time.UnixMilli(n).In(zone)
		}
	}
	return entry, nil
}

func mergeSchedule(copies []scheduledGame) (scheduledGame, string) {
	first := copies[0]
	if !first.game.HasValidExternalTeamIDs() {
		return first, "invalid team IDs"
	}
	for _, item := range copies[1:] {
		if !first.mergeCopy(item) {
			return first, conflictingSchedules(copies)
		}
	}
	return first, ""
}

func (s *scheduledGame) mergeCopy(other scheduledGame) bool {
	if s.game.HomeTeamExternalId != other.game.HomeTeamExternalId || s.game.AwayTeamExternalId != other.game.AwayTeamExternalId ||
		s.dayOnly != other.dayOnly || !s.at.Equal(other.at) {
		return false
	}
	if s.moscow.IsZero() {
		s.moscow = other.moscow
	}
	return other.moscow.IsZero() || s.moscow.Equal(other.moscow)
}

func conflictingSchedules(copies []scheduledGame) string {
	var dates []string
	for _, item := range copies {
		dates = append(dates, item.at.Format("2006-01-02 15:04"))
		if !item.moscow.IsZero() {
			dates = append(dates, item.moscow.Format("2006-01-02 15:04 MST"))
		}
	}
	slices.Sort(dates)
	return "conflicting schedules: " + strings.Join(slices.Compact(dates), ", ")
}

func (i Adapter) readInfobasket(entry scheduledGame, fresh func() ([]GameScheduleDto, error)) (games.GameStatEntity, bool) {
	game := entry.game
	reject := func(reason string) (games.GameStatEntity, bool) {
		calendar.Skip(i.options, i.TeamIdScope(), game, reason)
		return games.GameStatEntity{}, false
	}
	box, err := i.client.BoxScore(game.ExternalGameId)
	if err != nil {
		return reject("Infobasket box score request failed")
	}
	if box.GameStatus != 1 {
		return games.GameStatEntity{}, false
	}
	if err = entry.checkIdentity(box); err != nil {
		return reject(err.Error())
	}
	mapped, err := i.transformer.Transform(box)
	if err != nil {
		return reject(err.Error())
	}
	mapped.ExternalGameId = game.ExternalGameId
	mapped.RetryDateUTC = game.RetryDateUTC
	game = mapped
	at := mapped.GameModel.ScheduledAt
	if entry.startConflicts(box.GameTime, at) {
		if entry.moscow.Format(time.DateOnly) == at.Format(time.DateOnly) {
			return reject("schedule time mismatch")
		}
		return reject(rescheduleReason(entry, &game, fresh))
	}
	return mapped, true
}

func (s scheduledGame) checkIdentity(box GameBoxScoreResponse) error {
	if id := box.Online.GameID; id != nil && strconv.Itoa(*id) != s.game.ExternalGameId {
		return errors.New("box score game ID mismatch")
	}
	for _, team := range box.GameTeams {
		if team.TeamNumber == 1 && team.TeamID != s.game.HomeTeamExternalId || team.TeamNumber == 2 && team.TeamID != s.game.AwayTeamExternalId {
			return errors.New("box score team ID mismatch")
		}
	}
	return nil
}

func (s scheduledGame) startConflicts(localTime string, at time.Time) bool {
	if s.moscow.IsZero() {
		return false
	}
	// Даты сравнимы, только когда местные и московские часы совпадают.
	local, err := time.Parse("15.04", localTime)
	return err == nil && local.Hour() == at.Hour() && local.Minute() == at.Minute() &&
		s.moscow.Format("2006-01-02 15:04") != at.Format("2006-01-02 15:04")
}

func rescheduleReason(entry scheduledGame, game *games.GameStatEntity, fresh func() ([]GameScheduleDto, error)) string {
	at := game.GameModel.ScheduledAt
	schedule, loadErr := fresh()
	var matches []scheduledGame
	for _, row := range schedule {
		if strconv.Itoa(int(row.GameID)) != game.ExternalGameId || row.TeamAid != game.HomeTeamExternalId || row.TeamBid != game.AwayTeamExternalId {
			continue
		}
		revised, parseErr := parseSchedule(row)
		if parseErr == nil {
			matches = append(matches, revised)
		}
	}
	if loadErr == nil && len(matches) == 1 && matches[0].moscow.Format("2006-01-02 15:04") == at.Format("2006-01-02 15:04") {
		game.RetryDateUTC = matches[0].game.RetryDateUTC
		return fmt.Sprintf("schedule moved from %s to %s UTC", entry.at.Format(time.DateOnly), matches[0].at.Format(time.DateOnly))
	}
	// В отсутствие подтверждения предупреждение должно содержать только исходный интервал.
	game.RetryDateUTC = time.Time{}
	game.GameModel.ScheduledAt = time.Time{}
	return "schedule date mismatch, verify current schedule manually"
}
