package stats_provider

import (
	"IMP/app/internal/adapters/cached_remote_resource"
	"IMP/app/internal/core/externalid"
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/players"
	"IMP/app/internal/infra/calendar"
	"IMP/app/internal/infra/infobasket"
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
)

// InfobasketStatsProviderAdapter читает расписание и проверяет актуальные протоколы соревнования.
type InfobasketStatsProviderAdapter struct {
	client      infobasket.ClientInterface
	transformer infobasket.EntityTransformer
	compId      int
	leadHost    string
	options     ports.PollOptions
}

// NewInfobasketStatsProviderAdapter принимает проверенный поддомен в нижнем регистре.
func NewInfobasketStatsProviderAdapter(client infobasket.ClientInterface, compId int, leadHost string, options ports.PollOptions) InfobasketStatsProviderAdapter {
	return InfobasketStatsProviderAdapter{client: client, transformer: infobasket.NewEntityTransformer(), compId: compId, leadHost: leadHost, options: options}
}

// TeamIdScope разделяет базы номеров у разных поддоменов.
func (i InfobasketStatsProviderAdapter) TeamIdScope() string { return "INFOBASKET:" + i.leadHost }

// GetPlayerBio не делает запроса, данные игрока уже есть в протоколе.
func (i InfobasketStatsProviderAdapter) GetPlayerBio(string) (players.PlayerBioEntity, error) {
	return players.PlayerBioEntity{}, nil
}

// EnrichGameStats возвращает протокол, полученный при чтении расписания.
func (i InfobasketStatsProviderAdapter) EnrichGameStats(game games.GameStatEntity) (games.GameStatEntity, error) {
	if _, err := externalid.Numeric(game.ExternalGameId); err != nil {
		return game, fmt.Errorf("game: %w", err)
	}
	return game, nil
}

// GetGamesStatsByPeriod при ручном запуске обходит кеш. Для уточнения переносов нужен один свежий календарь на проход.
func (i InfobasketStatsProviderAdapter) GetGamesStatsByPeriod(from, to time.Time) ([]games.GameStatEntity, error) {
	fresh := sync.OnceValues(func() ([]infobasket.GameScheduleDto, error) {
		return i.client.ScheduledGames(i.compId)
	})
	var schedule []infobasket.GameScheduleDto
	var err error
	if i.options.Manual {
		schedule, err = fresh()
	} else {
		resource := cached_remote_resource.NewInfobasketCachedResource(func(int) ([]infobasket.GameScheduleDto, error) { return fresh() }, i.compId, i.leadHost)
		schedule, err = remote_cache_loader.LoadLocalFile[[]infobasket.GameScheduleDto](resource)
	}
	if err != nil {
		return nil, fmt.Errorf("read Infobasket schedule: %w", err)
	}
	if schedule == nil {
		return nil, errors.New("missing Infobasket schedule")
	}
	entries := make(map[calendar.GameID][]scheduledGame)
	var order []calendar.GameID
	for _, row := range schedule {
		entry, parseErr := parseSchedule(row)
		if parseErr != nil {
			skip(i.options, i.TeamIdScope(), entry.game, "invalid schedule date")
			continue
		}
		if entry.at.After(to) || entry.at.Before(from) && (!entry.dayOnly || !entry.at.AddDate(0, 0, 1).After(from)) {
			continue
		}
		if row.GameID <= 0 {
			skip(i.options, i.TeamIdScope(), entry.game, "invalid game ID")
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
			skip(i.options, i.TeamIdScope(), entry.game, reason)
			continue
		}
		game, ok := i.readInfobasket(entry, fresh)
		if ok {
			result = append(result, game)
		}
	}
	return result, nil
}

var _ ports.TeamIdScopeProvider = (*InfobasketStatsProviderAdapter)(nil)
var _ ports.StatsProvider = (*InfobasketStatsProviderAdapter)(nil)

type scheduledGame struct {
	game    games.GameStatEntity
	at      time.Time
	moscow  time.Time
	dayOnly bool
}

func parseSchedule(row infobasket.GameScheduleDto) (scheduledGame, error) {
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
	if first.game.HomeTeamExternalId <= 0 || first.game.AwayTeamExternalId <= 0 || first.game.HomeTeamExternalId == first.game.AwayTeamExternalId {
		return first, "invalid team IDs"
	}
	conflict := false
	for _, item := range copies[1:] {
		if item.game.HomeTeamExternalId != first.game.HomeTeamExternalId || item.game.AwayTeamExternalId != first.game.AwayTeamExternalId ||
			item.dayOnly != first.dayOnly || !item.at.Equal(first.at) {
			conflict = true
		}
		if !item.moscow.IsZero() {
			if !first.moscow.IsZero() && !item.moscow.Equal(first.moscow) {
				conflict = true
			}
			first.moscow = item.moscow
		}
	}
	if !conflict {
		return first, ""
	}
	var dates []string
	for _, item := range copies {
		dates = append(dates, item.at.Format("2006-01-02 15:04"))
		if !item.moscow.IsZero() {
			dates = append(dates, item.moscow.Format("2006-01-02 15:04 MST"))
		}
	}
	slices.Sort(dates)
	return first, "conflicting schedules: " + strings.Join(slices.Compact(dates), ", ")
}

func (i InfobasketStatsProviderAdapter) readInfobasket(entry scheduledGame, fresh func() ([]infobasket.GameScheduleDto, error)) (games.GameStatEntity, bool) {
	game := entry.game
	reject := func(reason string) (games.GameStatEntity, bool) {
		skip(i.options, i.TeamIdScope(), game, reason)
		return games.GameStatEntity{}, false
	}
	box, err := i.client.BoxScore(game.ExternalGameId)
	if err != nil {
		return reject("Infobasket box score request failed")
	}
	if box.GameStatus != 1 {
		return games.GameStatEntity{}, false
	}
	if id := box.Online.GameID; id != nil && strconv.Itoa(*id) != game.ExternalGameId {
		return reject("box score game ID mismatch")
	}
	for _, team := range box.GameTeams {
		if team.TeamNumber == 1 && team.TeamID != game.HomeTeamExternalId || team.TeamNumber == 2 && team.TeamID != game.AwayTeamExternalId {
			return reject("box score team ID mismatch")
		}
	}
	mapped, err := i.transformer.Transform(box)
	if err != nil {
		return reject(err.Error())
	}
	mapped.ExternalGameId = game.ExternalGameId
	mapped.RetryDateUTC = game.RetryDateUTC
	game = mapped
	// Даты сравнимы, только когда местные и московские часы совпадают.
	local, err := time.Parse("15.04", box.GameTime)
	at := mapped.GameModel.ScheduledAt
	if err == nil && local.Hour() == at.Hour() && local.Minute() == at.Minute() && !entry.moscow.IsZero() && entry.moscow.Format("2006-01-02 15:04") != at.Format("2006-01-02 15:04") {
		if entry.moscow.Format(time.DateOnly) == at.Format(time.DateOnly) {
			return reject("schedule time mismatch")
		}
		return reject(rescheduleReason(entry, &game, fresh))
	}
	return mapped, true
}

func rescheduleReason(entry scheduledGame, game *games.GameStatEntity, fresh func() ([]infobasket.GameScheduleDto, error)) string {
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
