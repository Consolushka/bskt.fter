package service

import (
	"IMP/app/internal/core/players"
	"IMP/app/internal/ports"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

// WritePlayerPair выводит одну пару целиком, без разметки и ограничения длины Telegram.
func WritePlayerPair(sources ports.StatsSources, out io.Writer, pair players.Duplicate) error {
	text := reportBlocks(sources, pair, 0)[0] + "\n\n"
	if _, err := io.WriteString(out, text); err != nil {
		return fmt.Errorf("write player pair: %w", err)
	}
	return nil
}

// PlayerReportMessages готовит сообщения для логгера по результату Daily.
// Если пары не найдены, сообщений нет. При превышении лимита достаточно числа пар.
func PlayerReportMessages(sources ports.StatsSources, day time.Time, count int64, pairs []players.Duplicate) []string {
	if count == 0 {
		return nil
	}
	if count > DailyPairLimit {
		return []string{fmt.Sprintf("Duplicate players report is too large\nFound — %d pairs\nTelegram limit — %d pairs\nFull report — players report --stdout", count, DailyPairLimit)}
	}

	title := "Possible duplicate players · " + day.UTC().Format(time.DateOnly) + " · "
	// Переход через 9, 99 и т.д. требует больше места под номер и число частей.
	for digits := 1; ; digits++ {
		limit := 3500 - units(title) - 2*digits - len("/\n\n")
		var blocks []string
		for _, pair := range pairs {
			parts := reportBlocks(sources, pair, limit)
			blocks = append(blocks, parts...)
		}
		messages := pack(blocks, "\n\n", limit)
		if len(strconv.Itoa(len(messages))) > digits {
			continue
		}
		for i, body := range messages {
			messages[i] = fmt.Sprintf("%s%d/%d\n\n%s", title, i+1, len(messages), body)
		}
		return messages
	}
}

var newlines = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ")

// Остальные специальные символы MarkdownV2 обрабатывает сам логгер.
var telegramEscape = strings.NewReplacer("\\", "\\\\", "(", "\\(", ")", "\\)")

const linkUnavailable = "Source link unavailable"

func sourceLink(source ports.StatsSource, id string, telegram bool) string {
	endpoint, ok := source.GameStatsEndpoint(id)
	// В Telegram оставляем место для даты, заголовка и повторённых номеров игроков.
	const maxLinkLength = 3200
	if !ok || telegram && units(endpoint.URL) > maxLinkLength {
		return linkUnavailable
	}
	if endpoint.RequiresKey() {
		return "API key required\n" + endpoint.URL
	}
	return endpoint.URL
}

func reportBlocks(sources ports.StatsSources, pair players.Duplicate, limit int) []string {
	text := func(s string) string {
		s = newlines.Replace(s)
		if limit > 0 {
			return telegramEscape.Replace(s)
		}
		return s
	}
	player := func(p players.PlayerModel, game *players.LastGame) []string {
		birth := "unknown"
		if players.IsKnownBirthDate(p.BirthDate) {
			birth = p.BirthDate.Format("02.01.2006")
		}
		name := fmt.Sprintf("#%d %s · %s", p.Id, text(p.FullName), birth)
		if game == nil {
			return []string{name, "No matches found"}
		}
		link := linkUnavailable
		if source, err := sources.ByScope(game.Scope); err == nil {
			link = sourceLink(source, game.ExternalId, limit > 0)
		}
		return []string{name, "Team — " + text(game.Team), "Tournament — " + text(game.Tournament), "League — " + text(game.League),
			"Last game — " + game.ScheduledAt.UTC().Format("02.01.2006") + "\n" + link}
	}
	first, second := player(pair.First, pair.FirstGame), player(pair.Second, pair.SecondGame)
	teams := make([]string, len(pair.CommonTeams))
	for i, team := range pair.CommonTeams {
		teams[i] = text(team.Name)
	}
	const label = "Common teams — "
	reasons := matchReasons(pair)
	summary := reasons
	if len(teams) > 0 {
		summary = label + strings.Join(teams, ", ") + "\n" + summary
	}
	blocks := []string{strings.Join(first, "\n"), strings.Join(second, "\n"), summary}
	body := strings.Join(blocks, "\n\n")
	if limit == 0 || units(body) <= limit {
		return []string{body}
	}

	ids := fmt.Sprintf("#%d ↔ #%d\n", pair.First.Id, pair.Second.Id)
	available := limit - units(ids)
	// Имена и названия в БД до 255 символов. Дата и ссылка уже объединены в одну строку.
	blocks = append(pack(first, "\n", available), pack(second, "\n", available)...)
	for _, names := range pack(teams, ", ", available-units(label)) {
		blocks = append(blocks, label+names)
	}
	blocks = append(blocks, reasons)
	parts := pack(blocks, "\n\n", available)
	for i := range parts {
		parts[i] = ids + parts[i]
	}
	return parts
}

func matchReasons(pair players.Duplicate) string {
	var reasons []string
	if pair.ByName {
		reasons = append(reasons, "name")
	}
	if pair.ByTypo {
		reasons = append(reasons, "birth date and typo")
	}
	if pair.ByTeam {
		reasons = append(reasons, "birth date and team")
	}
	result := "Matched — " + strings.Join(reasons, ", ")
	a, b := players.CalendarDay(pair.First.BirthDate), players.CalendarDay(pair.Second.BirthDate)
	if !a.IsZero() && !b.IsZero() && !a.Equal(b) {
		result += "\nBirth dates differ"
	}
	return result
}

// pack объединяет целые элементы, каждый из которых помещается в одну часть.
func pack(items []string, separator string, limit int) []string {
	var parts []string
	start, size := 0, 0
	for i, item := range items {
		length := units(item)
		if i > start && size+len(separator)+length > limit {
			parts = append(parts, strings.Join(items[start:i], separator))
			start, size = i, 0
		}
		if i > start {
			size += len(separator)
		}
		size += length
	}
	if start < len(items) {
		parts = append(parts, strings.Join(items[start:], separator))
	}
	return parts
}

func units(s string) int {
	total := 0
	for _, r := range s {
		total += utf16.RuneLen(r)
	}
	return total
}
