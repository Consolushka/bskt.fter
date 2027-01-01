package service

import (
	"IMP/app/internal/adapters/stats_provider"
	"IMP/app/internal/core/players"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/stretchr/testify/require"
)

// TestPlayerReportMessages проверяет общие данные пары и различия между выводом в терминал и сообщением.
func TestPlayerReportMessages(t *testing.T) {
	day := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	game := &players.LastGame{Team: "Хозяева", Tournament: "Кубок\rгорода", League: "Лига\nА", ScheduledAt: day, Scope: "API_NBA", ExternalId: "7"}
	pair := players.Duplicate{
		First:     players.PlayerModel{Id: 17, FullName: "Иван (И.)\r\nПетров-Б\\В", BirthDate: day},
		Second:    players.PlayerModel{Id: 42, FullName: "Ivan Petrov", BirthDate: day},
		Match:     players.Match{ByName: true, ByTypo: true, ByTeam: true},
		FirstGame: game, SecondGame: game,
		CommonTeams: []players.PlayerTeam{{Name: "Север"}, {Name: "Юг"}},
	}
	format := func() string {
		messages := PlayerReportMessages(stats_provider.NewSources(), day, 1, []players.Duplicate{pair})
		require.Len(t, messages, 1)
		return messages[0]
	}
	msg := format()
	require.Contains(t, msg, "Possible duplicate players · 2026-12-22 · 1/1\n\n#17 Иван \\(И.\\) Петров-Б\\\\В · 22.12.2026")
	require.Contains(t, msg, "Common teams — Север, Юг\nMatched — name, birth date and typo, birth date and team")
	require.Equal(t, 2, strings.Count(msg, "Team — Хозяева\nTournament — Кубок города\nLeague — Лига А\nLast game — 22.12.2026\nAPI key required\nhttps://v2.nba.api-sports.io/players/statistics?game=7"))
	var out strings.Builder
	require.NoError(t, WritePlayerPair(stats_provider.NewSources(), &out, pair))
	require.Contains(t, out.String(), "Иван (И.) Петров-Б\\В")
	pair.Second.BirthDate = day.AddDate(1, 0, 0)
	pair.SecondGame = nil
	game.Scope = "unknown"
	msg = format()
	require.Contains(t, msg, "Birth dates differ")
	require.Contains(t, msg, "Last game — 22.12.2026\nSource link unavailable")
	require.Contains(t, msg, "#42 Ivan Petrov · 22.12.2027\nNo matches found")
	pair.Second.BirthDate = time.Time{}
	msg = format()
	require.NotContains(t, msg, "Birth dates differ")
	require.Contains(t, msg, "#42 Ivan Petrov · unknown")
}

// TestReportLongESPNLink проверяет сохранение ведущих нулей и ограничение длины только в Telegram.
func TestReportLongESPNLink(t *testing.T) {
	const prefix = "https://site.api.espn.com/apis/site/v2/sports/basketball/nba/summary?event="
	for _, length := range []int{3200, 3201, 4000} {
		id := strings.Repeat("0", length-len(prefix)-1) + "7"
		pair := players.Duplicate{FirstGame: &players.LastGame{Scope: "ESPN_NBA", ExternalId: id}}
		var out strings.Builder
		require.NoError(t, WritePlayerPair(stats_provider.NewSources(), &out, pair))
		require.Contains(t, out.String(), prefix+id)
		messages := PlayerReportMessages(stats_provider.NewSources(), time.Time{}, 1, []players.Duplicate{pair})
		require.Len(t, messages, 1)
		require.LessOrEqual(t, len(utf16.Encode([]rune(messages[0]))), 3500)
		if length == 3200 {
			require.Contains(t, messages[0], prefix+id)
		} else {
			require.NotContains(t, messages[0], prefix)
			require.Contains(t, messages[0], "Source link unavailable")
		}
	}
}

// TestReportLength проверяет точную границу в 3500 единиц, включая номер, скобки и символы за пределами основной плоскости.
func TestReportLength(t *testing.T) {
	pair := players.Duplicate{First: players.PlayerModel{Id: 17, FullName: "Игрок (А)"}, Second: players.PlayerModel{Id: 42}}
	pair.ByName = true
	for range 16 {
		pair.CommonTeams = append(pair.CommonTeams, players.PlayerTeam{Name: strings.Repeat("🏀", 100)})
	}
	format := func() []string {
		return PlayerReportMessages(stats_provider.NewSources(), time.Time{}, 1, []players.Duplicate{pair})
	}
	size := func(s string) int { return len(utf16.Encode([]rune(s))) }
	pair.Second.FullName = strings.Repeat("А", 3500-size(format()[0]))
	messages := format()
	require.Len(t, messages, 1)
	require.Equal(t, 3500, size(messages[0]))
	pair.Second.FullName += "А"
	messages = format()
	require.Len(t, messages, 2)
	for _, msg := range messages {
		require.LessOrEqual(t, size(msg), 3500)
		require.Contains(t, msg, "#17 ↔ #42")
	}
}

// TestLongReport проверяет все части списка команд по порядку и целостность обеих ссылок.
func TestLongReport(t *testing.T) {
	day := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	long := strings.Repeat("🏀", 255)
	game := players.LastGame{Team: long, Tournament: long, League: long, ScheduledAt: day, Scope: "INFOBASKET:reg", ExternalId: "125"}
	other := game
	other.Scope = "SPORTOTEKA"
	pair := players.Duplicate{First: players.PlayerModel{Id: 17, FullName: long}, Second: players.PlayerModel{Id: 42, FullName: long}, FirstGame: &game, SecondGame: &other}
	pair.ByName = true
	var want, got []string
	for i := range 160 {
		name := fmt.Sprintf("%d-%s", i, strings.Repeat("Я", 242))
		want = append(want, name)
		pair.CommonTeams = append(pair.CommonTeams, players.PlayerTeam{Name: name})
	}
	messages := PlayerReportMessages(stats_provider.NewSources(), day, 1, []players.Duplicate{pair})
	require.Greater(t, len(messages), 10)
	for i, msg := range messages {
		require.LessOrEqual(t, len(utf16.Encode([]rune(msg))), 3500)
		require.Contains(t, msg, fmt.Sprintf(" · %d/%d\n\n#17 ↔ #42", i+1, len(messages)))
		for line := range strings.SplitSeq(msg, "\n") {
			if teams, ok := strings.CutPrefix(line, "Common teams — "); ok {
				got = append(got, strings.Split(teams, ", ")...)
			}
		}
	}
	require.Equal(t, want, got)
	all := strings.Join(messages, "\n")
	for _, url := range []string{"https://reg.infobasket.su/Widget/GetOnline/125?format=json&lang=ru", "https://basket.sportoteka.org/api/abc/games/game?id=125&lang=en"} {
		require.Equal(t, 1, strings.Count(all, "Last game — 22.12.2026\n"+url))
	}
	require.Equal(t, 1, strings.Count(all, "Matched — name"))
}
