package espn

import (
	"IMP/app/internal/core/games"
	"IMP/app/internal/core/players"
	"IMP/app/internal/core/teams"
	"IMP/app/internal/core/tournaments"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const fixtureEventId = "401909888"

func loadFixture[T any](t *testing.T, name string) T {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	require.NoError(t, err)
	var v T
	require.NoError(t, json.Unmarshal(data, &v))
	return v
}

func manualEvent(seasonType, period int) EventEntity {
	return EventEntity{
		Id:     "1",
		Date:   "2026-10-29T00:00Z",
		Season: SeasonEntity{Type: seasonType},
		Competitions: []CompetitionEntity{{
			Type:   CompetitionTypeEntity{Abbreviation: "STD"},
			Status: StatusEntity{Type: StatusTypeEntity{Completed: true}, Period: period},
			Competitors: []CompetitorEntity{
				{HomeAway: "home", Score: "100", Team: TeamEntity{Id: "16", Abbreviation: "MIN"}},
				{HomeAway: "away", Score: "90", Team: TeamEntity{Id: "9", Abbreviation: "GS"}},
			},
		}},
	}
}

func fixtureGame(t *testing.T) games.GameStatEntity {
	t.Helper()
	sb := loadFixture[ScoreboardResponse](t, "scoreboard_20261028.json")
	for _, ev := range sb.Events {
		if ev.Id != fixtureEventId {
			continue
		}
		game, ok, err := newEntityTransformer().TransformEvent(ev)
		require.NoError(t, err)
		require.True(t, ok)
		return game
	}
	t.Fatalf("event %s not found in fixture", fixtureEventId)
	return games.GameStatEntity{}
}

func fixtureGameWithBoxScore(t *testing.T) games.GameStatEntity {
	t.Helper()
	game := fixtureGame(t)
	game.GameModel.Duration = 48
	summary := loadFixture[SummaryResponse](t, "summary_401909888.json")
	require.NoError(t, newEntityTransformer().MapBoxScore(summary, &game))
	return game
}

func findPlayer(t *testing.T, stats []players.PlayerStatisticEntity, id string) (players.PlayerStatisticEntity, bool) {
	t.Helper()
	for _, p := range stats {
		if p.PlayerExternalId == id {
			return p, true
		}
	}
	return players.PlayerStatisticEntity{}, false
}

func TestEntityTransformer_TransformEvent_Fixture(t *testing.T) {
	sb := loadFixture[ScoreboardResponse](t, "scoreboard_20261028.json")
	require.Len(t, sb.Events, 12)

	tr := newEntityTransformer()
	var target games.GameStatEntity
	for _, ev := range sb.Events {
		game, ok, err := tr.TransformEvent(ev)
		require.NoError(t, err)
		require.True(t, ok)
		if ev.Id == fixtureEventId {
			target = game
		}
	}
	assert.Equal(t, time.Date(2026, 10, 29, 0, 0, 0, 0, time.UTC), target.GameModel.ScheduledAt)
	assert.Equal(t, 4, target.Periods)
	assert.Equal(t, fixtureEventId, target.ExternalGameId)
	assert.Equal(t, 16, target.HomeTeamExternalId)
	assert.Equal(t, 9, target.AwayTeamExternalId)
	assert.Equal(t, 114, target.HomeTeamStat.GameTeamStatModel.Score)
	assert.Equal(t, -5, target.HomeTeamStat.GameTeamStatModel.FinalDiff)
	assert.Equal(t, teams.TeamModel{Name: "Timberwolves", HomeTown: "Minnesota", Alias: "MIN"}, target.HomeTeamStat.TeamModel)
	assert.Equal(t, 119, target.AwayTeamStat.GameTeamStatModel.Score)
	assert.Equal(t, 5, target.AwayTeamStat.GameTeamStatModel.FinalDiff)
	assert.Equal(t, teams.TeamModel{Name: "Warriors", HomeTown: "Golden State", Alias: "GSW"}, target.AwayTeamStat.TeamModel)
	assert.Nil(t, target.HomeTeamStat.PlayerStats)
	assert.Nil(t, target.AwayTeamStat.PlayerStats)
}

func TestEntityTransformer_TransformEvent_SkipsPreseason(t *testing.T) {
	sb := loadFixture[ScoreboardResponse](t, "scoreboard_20261010_preseason.json")
	require.NotEmpty(t, sb.Events)
	for _, ev := range sb.Events {
		_, ok, err := newEntityTransformer().TransformEvent(ev)
		require.NoError(t, err)
		assert.False(t, ok, "event %s", ev.Id)
	}
}

func TestEntityTransformer_TransformEvent_SkipsAllStar(t *testing.T) {
	sb := loadFixture[ScoreboardResponse](t, "scoreboard_20260215_allstar.json")
	require.NotEmpty(t, sb.Events)
	for _, ev := range sb.Events {
		_, ok, err := newEntityTransformer().TransformEvent(ev)
		require.NoError(t, err)
		assert.False(t, ok, "event %s", ev.Id)
	}
}

func TestEntityTransformer_TransformEvent_SkipsUnfinished(t *testing.T) {
	ev := manualEvent(seasonTypeRegular, 4)
	ev.Competitions[0].Status.Type.Completed = false

	_, ok, err := newEntityTransformer().TransformEvent(ev)
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestEntityTransformer_TransformEvent_KeepsPlayoffsAndPlayIn(t *testing.T) {
	for _, seasonType := range []int{seasonTypePostseason, seasonTypePlayIn} {
		_, ok, err := newEntityTransformer().TransformEvent(manualEvent(seasonType, 4))
		require.NoError(t, err)
		assert.True(t, ok, "season type %d", seasonType)
	}
}

func TestEntityTransformer_TransformEvent_Overtime(t *testing.T) {
	overtime := 5
	tournament := tournaments.TournamentModel{RegulationDuration: 48, OvertimeDuration: &overtime}
	for period, want := range map[int]int{5: 53, 6: 58} {
		game, ok, err := newEntityTransformer().TransformEvent(manualEvent(seasonTypeRegular, period))
		require.NoError(t, err)
		require.True(t, ok)
		assert.Zero(t, game.GameModel.Duration)
		duration, err := tournament.GameDuration(game.Periods)
		require.NoError(t, err)
		assert.Equal(t, want, duration, "period %d", period)
	}
}

func TestEntityTransformer_TransformEvent_ParsesDateWithSeconds(t *testing.T) {
	ev := manualEvent(seasonTypeRegular, 4)
	ev.Date = "2026-10-29T00:00:00Z"

	game, ok, err := newEntityTransformer().TransformEvent(ev)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, time.Date(2026, 10, 29, 0, 0, 0, 0, time.UTC), game.GameModel.ScheduledAt)
}

func TestEntityTransformer_TransformEvent_ReturnsErrorOnBadScore(t *testing.T) {
	ev := manualEvent(seasonTypeRegular, 4)
	ev.Competitions[0].Competitors[0].Score = "x"

	_, _, err := newEntityTransformer().TransformEvent(ev)
	require.ErrorContains(t, err, "event 1")
}

func TestEntityTransformer_TransformEvent_ReturnsErrorOnBadDate(t *testing.T) {
	ev := manualEvent(seasonTypeRegular, 4)
	ev.Date = "yesterday"

	_, _, err := newEntityTransformer().TransformEvent(ev)
	require.ErrorContains(t, err, "event 1")
	require.ErrorContains(t, err, "yesterday")
}

func TestEntityTransformer_TransformEvent_ReturnsErrorWhenHomeMissing(t *testing.T) {
	ev := manualEvent(seasonTypeRegular, 4)
	ev.Competitions[0].Competitors[0].HomeAway = "away"

	_, _, err := newEntityTransformer().TransformEvent(ev)
	require.ErrorContains(t, err, "home or away competitor missing")
}

// TestCompetitionCompetitors проверяет состав сторон независимо от порядка записей.
func TestCompetitionCompetitors(t *testing.T) {
	comp := manualEvent(seasonTypeRegular, 4).Competitions[0]
	home, away := comp.Competitors[0], comp.Competitors[1]
	comp.Competitors = []CompetitorEntity{away, home}
	gotHome, gotAway, err := comp.competitors()
	require.NoError(t, err)
	assert.Equal(t, &home, gotHome)
	assert.Equal(t, &away, gotAway)

	for _, sides := range [][]CompetitorEntity{{home, home}, {home, away, home}} {
		comp.Competitors = sides
		_, _, err := comp.competitors()
		require.EqualError(t, err, "home or away competitor missing")
	}
}

// TestTransformEvent_CheckedStart проверяет сверку дат и сведения о командах при ошибке времени.
func TestTransformEvent_CheckedStart(t *testing.T) {
	invalid := false
	for _, tc := range []struct {
		name, date, wantError string
		timeValid             *bool
	}{
		{name: "missing competition date"},
		{name: "same instant", date: "2026-10-28T20:00-04:00"},
		{name: "invalid time", date: "2026-10-28T00:00Z", timeValid: &invalid, wantError: "invalid event time"},
		{name: "different dates", date: "2026-10-28T00:00Z", wantError: "conflicting competition date"},
		{name: "invalid competition date", date: "yesterday", wantError: "conflicting competition date"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			event := manualEvent(seasonTypeRegular, 4)
			event.Competitions[0].Date = tc.date
			event.Competitions[0].TimeValid = tc.timeValid
			game, ok, err := newEntityTransformer().TransformEvent(event)
			if tc.wantError == "" {
				require.NoError(t, err)
				require.True(t, ok)
				assert.Equal(t, time.Date(2026, 10, 29, 0, 0, 0, 0, time.UTC), game.GameModel.ScheduledAt)
				return
			}
			require.EqualError(t, err, tc.wantError)
			assert.False(t, ok)
			assert.Equal(t, 16, game.HomeTeamExternalId)
			assert.Equal(t, 9, game.AwayTeamExternalId)
			assert.Equal(t, "MIN", game.HomeTeamStat.TeamModel.Alias)
			assert.Equal(t, "GSW", game.AwayTeamStat.TeamModel.Alias)
		})
	}
}

func TestEntityTransformer_MapBoxScore_Fixture(t *testing.T) {
	game := fixtureGameWithBoxScore(t)

	assert.Len(t, game.AwayTeamStat.PlayerStats, 11)
	assert.Len(t, game.HomeTeamStat.PlayerStats, 10)

	p, ok := findPlayer(t, game.AwayTeamStat.PlayerStats, "5175737")
	require.True(t, ok)
	assert.Equal(t, "Yaxel Lendeborg", p.PlayerModel.FullName)
	s := p.GameTeamPlayerStatModel
	assert.Equal(t, 2100, s.PlayedSeconds)
	assert.Equal(t, uint8(26), s.Points)
	assert.Equal(t, uint8(9), s.Rebounds)
	assert.Equal(t, uint8(1), s.Assists)
	assert.Equal(t, uint8(7), s.Turnovers)
	assert.Equal(t, uint8(1), s.Steals)
	assert.Equal(t, uint8(1), s.Blocks)
	assert.InDelta(t, 0.55, s.FieldGoalsPercentage, 1e-4)
	assert.Equal(t, int8(2), s.PlsMin)

	for _, team := range []teams.TeamStatEntity{game.HomeTeamStat, game.AwayTeamStat} {
		for _, pl := range team.PlayerStats {
			assert.NotEqual(t, "Gui Santos", pl.PlayerModel.FullName)
		}
	}

	var hyland *players.PlayerStatisticEntity
	for i, pl := range game.HomeTeamStat.PlayerStats {
		if pl.PlayerModel.FullName == "Bones Hyland" {
			hyland = &game.HomeTeamStat.PlayerStats[i]
		}
	}
	for i, pl := range game.AwayTeamStat.PlayerStats {
		if pl.PlayerModel.FullName == "Bones Hyland" {
			hyland = &game.AwayTeamStat.PlayerStats[i]
		}
	}
	require.NotNil(t, hyland)
	assert.Equal(t, int8(0), hyland.GameTeamPlayerStatModel.PlsMin)
}

func manualGame() games.GameStatEntity {
	return games.GameStatEntity{HomeTeamExternalId: 16, AwayTeamExternalId: 9}
}

func manualSummary(labels []string, stats []string) SummaryResponse {
	block := func(id string) BoxscorePlayersEntity {
		return BoxscorePlayersEntity{
			Team: TeamEntity{Id: id},
			Statistics: []PlayersStatisticsEntity{{
				Labels: labels,
				Athletes: []AthleteStatsEntity{{
					Athlete: AthleteEntity{Id: "7", DisplayName: "Test Player"},
					Stats:   stats,
				}},
			}},
		}
	}
	summary := SummaryResponse{Boxscore: BoxscoreEntity{Players: []BoxscorePlayersEntity{block("16"), block("9")}}}
	summary.Header.Competitions = []SummaryCompetition{{Competitors: []CompetitorEntity{{HomeAway: "home", Team: TeamEntity{Id: "16"}, Score: "0"}, {HomeAway: "away", Team: TeamEntity{Id: "9"}, Score: "0"}}}}
	return summary
}

func TestEntityTransformer_MapBoxScore_LabelsOrderIndependent(t *testing.T) {
	labels := []string{"+/-", "BLK", "STL", "TO", "AST", "REB", "FG", "PTS", "MIN"}
	stats := []string{"-5", "1", "2", "3", "4", "5", "4-8", "10", "20"}

	game := manualGame()
	require.NoError(t, newEntityTransformer().MapBoxScore(manualSummary(labels, stats), &game))

	require.Len(t, game.HomeTeamStat.PlayerStats, 1)
	s := game.HomeTeamStat.PlayerStats[0].GameTeamPlayerStatModel
	assert.Equal(t, 1200, s.PlayedSeconds)
	assert.Equal(t, uint8(10), s.Points)
	assert.Equal(t, uint8(5), s.Rebounds)
	assert.Equal(t, uint8(4), s.Assists)
	assert.Equal(t, uint8(3), s.Turnovers)
	assert.Equal(t, uint8(2), s.Steals)
	assert.Equal(t, uint8(1), s.Blocks)
	assert.InDelta(t, 0.5, s.FieldGoalsPercentage, 1e-4)
	assert.Equal(t, int8(-5), s.PlsMin)
}

func TestEntityTransformer_MapBoxScore_ReturnsErrorOnMissingLabel(t *testing.T) {
	labels := []string{"MIN", "PTS", "REB", "AST", "TO", "STL", "BLK", "FG"}
	stats := []string{"20", "10", "5", "4", "3", "2", "1", "4-8"}

	game := manualGame()
	err := newEntityTransformer().MapBoxScore(manualSummary(labels, stats), &game)
	require.ErrorContains(t, err, "+/-")
}

func TestEntityTransformer_MapBoxScore_ReturnsErrorOnStatsLengthMismatch(t *testing.T) {
	labels := []string{"MIN", "PTS", "REB", "AST", "TO", "STL", "BLK", "FG", "+/-"}
	summary := manualSummary(labels, []string{"20", "10", "5", "4", "3", "2", "1", "4-8", "+2"})
	home := &summary.Boxscore.Players[0].Statistics[0]
	home.Athletes = append(home.Athletes, AthleteStatsEntity{Stats: []string{"20", "10"}})

	game := manualGame()
	err := newEntityTransformer().MapBoxScore(summary, &game)
	require.ErrorContains(t, err, "stats length 2 != labels 9")
	assert.Nil(t, game.HomeTeamStat.PlayerStats)
}

func TestEntityTransformer_MapBoxScore_ReturnsErrorOnUnknownTeam(t *testing.T) {
	labels := []string{"MIN", "PTS", "REB", "AST", "TO", "STL", "BLK", "FG", "+/-"}
	stats := []string{"20", "10", "5", "4", "3", "2", "1", "4-8", "+2"}
	summary := manualSummary(labels, stats)
	summary.Boxscore.Players[0].Team.Id = "99"

	game := manualGame()
	err := newEntityTransformer().MapBoxScore(summary, &game)
	require.ErrorContains(t, err, "99")
}

func TestEntityTransformer_MapBoxScore_KeepsAvailableTeam(t *testing.T) {
	labels := []string{"MIN", "PTS", "REB", "AST", "TO", "STL", "BLK", "FG", "+/-"}
	stats := []string{"20", "10", "5", "4", "3", "2", "1", "4-8", "+2"}
	summary := manualSummary(labels, stats)
	summary.Boxscore.Players = summary.Boxscore.Players[:1]

	game := manualGame()
	err := newEntityTransformer().MapBoxScore(summary, &game)
	require.NoError(t, err)
	require.Len(t, game.HomeTeamStat.PlayerStats, 1)
	assert.Nil(t, game.AwayTeamStat.PlayerStats)
}

func TestEntityTransformer_VerifyTotals_Fixture(t *testing.T) {
	game := fixtureGameWithBoxScore(t)
	require.NoError(t, newEntityTransformer().VerifyTotals(game))

	game.GameModel.Duration = 53
	require.ErrorContains(t, newEntityTransformer().VerifyTotals(game), "expected 265")
}

func TestEntityTransformer_VerifyTotals_ReturnsErrorOnPointsMismatch(t *testing.T) {
	game := fixtureGameWithBoxScore(t)
	kept := []players.PlayerStatisticEntity{}
	for _, p := range game.AwayTeamStat.PlayerStats {
		if p.PlayerExternalId != "5175737" {
			kept = append(kept, p)
		}
	}
	game.AwayTeamStat.PlayerStats = kept

	err := newEntityTransformer().VerifyTotals(game)
	require.ErrorContains(t, err, "GSW")
	require.ErrorContains(t, err, "93")
	require.ErrorContains(t, err, "119")
}

func TestEntityTransformer_VerifyTotals_ReturnsErrorOnMinutesOutOfTolerance(t *testing.T) {
	game := fixtureGameWithBoxScore(t)
	game.HomeTeamStat.PlayerStats[0].GameTeamPlayerStatModel.PlayedSeconds += 20 * 60

	err := newEntityTransformer().VerifyTotals(game)
	require.ErrorContains(t, err, "expected 240")
}

func TestEntityTransformer_VerifyTotals_ReturnsErrorOnMinutesShortfall(t *testing.T) {
	// Выпавший из протокола игрок без очков заметен только по нехватке минут.
	game := fixtureGameWithBoxScore(t)
	game.HomeTeamStat.PlayerStats[0].GameTeamPlayerStatModel.PlayedSeconds -= 20 * 60

	err := newEntityTransformer().VerifyTotals(game)
	require.ErrorContains(t, err, "expected 240")
}

func TestEntityTransformer_VerifyTotals_MinutesToleranceBoundary(t *testing.T) {
	// Нечётное число игроков различает допуск ⌈n/2⌉ от n/2: при 5 игравших допуск 3.
	build := func(shortfall int) games.GameStatEntity {
		game := manualGame()
		game.GameModel.Duration = 48
		game.HomeTeamStat.TeamModel.Alias = "MIN"
		game.AwayTeamStat.TeamModel.Alias = "GSW"
		for i := 0; i < 5; i++ {
			minutes := 48
			if i == 0 {
				minutes -= shortfall
			}
			stat := players.PlayerStatisticEntity{GameTeamPlayerStatModel: players.GameTeamPlayerStatModel{PlayedSeconds: minutes * 60, Points: 20}}
			game.HomeTeamStat.PlayerStats = append(game.HomeTeamStat.PlayerStats, stat)
			game.AwayTeamStat.PlayerStats = append(game.AwayTeamStat.PlayerStats, players.PlayerStatisticEntity{GameTeamPlayerStatModel: players.GameTeamPlayerStatModel{PlayedSeconds: 48 * 60, Points: 20}})
		}
		game.HomeTeamStat.GameTeamStatModel.Score = 100
		game.AwayTeamStat.GameTeamStatModel.Score = 100
		return game
	}

	require.NoError(t, newEntityTransformer().VerifyTotals(build(3)))
	require.ErrorContains(t, newEntityTransformer().VerifyTotals(build(4)), "expected 240 ± 3")
}

func TestEntityTransformer_VerifyTotals_ReturnsErrorOnNoPlayers(t *testing.T) {
	game := fixtureGame(t)

	err := newEntityTransformer().VerifyTotals(game)
	require.ErrorContains(t, err, "no players with stats")
}

func TestEntityTransformer_MapAthleteBio_Fixture(t *testing.T) {
	tr := newEntityTransformer()

	bio, err := tr.MapAthleteBio(loadFixture[AthleteResponse](t, "core_athlete_5175737.json"))
	require.NoError(t, err)
	assert.Equal(t, "Yaxel Lendeborg", bio.FullName)
	assert.Equal(t, time.Date(2002, 9, 30, 0, 0, 0, 0, time.UTC), bio.BirthDate)

	bio, err = tr.MapAthleteBio(loadFixture[AthleteResponse](t, "core_athlete_5279133.json"))
	require.NoError(t, err)
	assert.Equal(t, "Joan Beringer", bio.FullName)
	assert.Equal(t, time.Date(2006, 11, 11, 0, 0, 0, 0, time.UTC), bio.BirthDate)
}

func TestEntityTransformer_MapBoxScore_ErrorBranches(t *testing.T) {
	labels := []string{"MIN", "PTS", "REB", "AST", "TO", "STL", "BLK", "FG", "+/-"}
	good := []string{"20", "10", "5", "4", "3", "2", "1", "4-8", "+2"}

	tests := []struct {
		name    string
		mutate  func(s *SummaryResponse)
		wantErr string
	}{
		{"non-numeric stat", func(s *SummaryResponse) { s.Boxscore.Players[0].Statistics[0].Athletes[0].Stats[1] = "ten" }, `PTS "ten"`},
		{"malformed FG", func(s *SummaryResponse) { s.Boxscore.Players[0].Statistics[0].Athletes[0].Stats[7] = "4/8" }, `FG "4/8"`},
		{"non-numeric team id", func(s *SummaryResponse) { s.Boxscore.Players[0].Team.Id = "x" }, `team id "x"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			summary := manualSummary(labels, append([]string(nil), good...))
			tc.mutate(&summary)
			game := manualGame()
			require.ErrorContains(t, newEntityTransformer().MapBoxScore(summary, &game), tc.wantErr)
		})
	}
}

func TestEntityTransformer_MapBoxScore_SkipsDidNotPlayEvenWithStats(t *testing.T) {
	labels := []string{"MIN", "PTS", "REB", "AST", "TO", "STL", "BLK", "FG", "+/-"}
	summary := manualSummary(labels, []string{"20", "10", "5", "4", "3", "2", "1", "4-8", "+2"})
	summary.Boxscore.Players[0].Statistics[0].Athletes[0].DidNotPlay = true

	game := manualGame()
	require.NoError(t, newEntityTransformer().MapBoxScore(summary, &game))
	assert.Equal(t, []players.PlayerStatisticEntity{}, game.HomeTeamStat.PlayerStats)
	assert.Len(t, game.AwayTeamStat.PlayerStats, 1)
}

func TestEntityTransformer_MapBoxScore_SkipsBenchedWithDashMinutes(t *testing.T) {
	labels := []string{"MIN", "PTS", "REB", "AST", "TO", "STL", "BLK", "FG", "+/-"}

	for _, minutes := range []string{"--", "-"} {
		t.Run(minutes, func(t *testing.T) {
			summary := manualSummary(labels, []string{minutes, "0", "0", "0", "0", "0", "0", "0-0", "0"})

			game := manualGame()
			require.NoError(t, newEntityTransformer().MapBoxScore(summary, &game))
			assert.Equal(t, []players.PlayerStatisticEntity{}, game.HomeTeamStat.PlayerStats)
			assert.Equal(t, []players.PlayerStatisticEntity{}, game.AwayTeamStat.PlayerStats)
		})
	}
}

// Прочерк вместо минут при ненулевых показателях — ошибка протокола: молча пропущенный игрок уже не попал бы в сохранённый матч.
func TestEntityTransformer_MapBoxScore_RejectsDashMinutesWithStats(t *testing.T) {
	labels := []string{"MIN", "PTS", "REB", "AST", "TO", "STL", "BLK", "FG", "+/-"}

	for _, minutes := range []string{"--", "-"} {
		for name, stats := range map[string][]string{
			"rebounds":   {minutes, "0", "2", "0", "0", "0", "0", "0-0", "0"},
			"missed FG":  {minutes, "0", "0", "0", "0", "0", "0", "0-1", "0"},
			"plus-minus": {minutes, "0", "0", "0", "0", "0", "0", "0-0", "-3"},
		} {
			t.Run(minutes+" "+name, func(t *testing.T) {
				game := manualGame()
				err := newEntityTransformer().MapBoxScore(manualSummary(labels, stats), &game)
				require.ErrorContains(t, err, `MIN "`+minutes+`"`)
			})
		}
	}
}

// BOS - NYK 23.10.2026: Pacome Dadiet (5211983) пришёл с didNotPlay=false и минутами "--".
func TestEntityTransformer_MapBoxScore_BenchedWithDashMinutesFixture(t *testing.T) {
	game := games.GameStatEntity{HomeTeamExternalId: 2, AwayTeamExternalId: 18}
	game.GameModel.Duration = 48
	game.HomeTeamStat.GameTeamStatModel.Score = 107
	game.AwayTeamStat.GameTeamStatModel.Score = 103
	summary := loadFixture[SummaryResponse](t, "summary_401909095.json")

	transformer := newEntityTransformer()
	require.NoError(t, transformer.MapBoxScore(summary, &game))
	require.NoError(t, transformer.VerifyTotals(game))

	_, found := findPlayer(t, game.AwayTeamStat.PlayerStats, "5211983")
	assert.False(t, found)
}

func TestEntityTransformer_TransformEvent_ReturnsErrorOnEmptyId(t *testing.T) {
	event := manualEvent(seasonTypeRegular, 4)
	event.Id = ""

	_, _, err := newEntityTransformer().TransformEvent(event)
	require.ErrorContains(t, err, "without id")
}

func TestEntityTransformer_MapAthleteBio_KeepsAvailableFieldOnEmptyName(t *testing.T) {
	bio, err := newEntityTransformer().MapAthleteBio(AthleteResponse{Id: "1", DateOfBirth: "2002-09-30T07:00Z"})
	require.NoError(t, err)
	require.Equal(t, 2002, bio.BirthDate.Year())
}

func TestEntityTransformer_MapAthleteBio_KeepsAvailableFieldOnEmptyDate(t *testing.T) {
	bio, err := newEntityTransformer().MapAthleteBio(AthleteResponse{Id: "1", DisplayName: "X"})
	require.NoError(t, err)
	require.Equal(t, "X", bio.FullName)
}

func TestEntityTransformer_MapAthleteBio_ReturnsErrorOnInvalidDate(t *testing.T) {
	_, err := newEntityTransformer().MapAthleteBio(AthleteResponse{Id: "1", DisplayName: "X", DateOfBirth: "not-a-date!"})
	require.ErrorContains(t, err, "invalid dateOfBirth")
}

func TestTeamCode(t *testing.T) {
	for in, want := range map[string]string{"GS": "GSW", "UTAH": "UTA", "MIN": "MIN", "": ""} {
		assert.Equal(t, want, teamCode(in), "input %q", in)
	}
}

// TestSummaryCompetitionVerifyTeams проверяет стороны, номера и счёт команд протокола.
func TestSummaryCompetitionVerifyTeams(t *testing.T) {
	game := manualGame()
	home := CompetitorEntity{HomeAway: "home", Team: TeamEntity{Id: "16"}, Score: "0"}
	away := CompetitorEntity{HomeAway: "away", Team: TeamEntity{Id: "9"}, Score: "0"}
	unknownSide, wrongTeam, wrongScore := away, away, away
	unknownSide.HomeAway, wrongTeam.Team.Id, wrongScore.Score = "visitor", "10", "1"
	for _, tc := range []struct {
		name string
		rows []CompetitorEntity
		err  games.ProtocolError
	}{
		{"reverse order", []CompetitorEntity{away, home}, ""},
		{"missing side", []CompetitorEntity{home}, "summary competitors missing"},
		{"unknown side", []CompetitorEntity{home, unknownSide}, "unknown summary side"},
		{"duplicate side", []CompetitorEntity{home, home}, "summary team or score mismatch"},
		{"wrong team", []CompetitorEntity{home, wrongTeam}, "summary team or score mismatch"},
		{"wrong score", []CompetitorEntity{home, wrongScore}, "summary team or score mismatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := (SummaryCompetition{Competitors: tc.rows}).verifyTeams(game)
			if tc.err == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, tc.err)
		})
	}
}

// TestSummaryIdentity сверяет заголовок реального матча, перестановки и повтор блоков.
func TestSummaryIdentity(t *testing.T) {
	for _, test := range []string{"valid", "no header", "no status", "no date", "no ID", "unfinished", "wrong ID", "wrong date", "wrong team", "wrong score", "home twice", "away twice", "points overflow"} {
		t.Run(test, func(t *testing.T) {
			game := fixtureGame(t)
			summary := loadFixture[SummaryResponse](t, "summary_with_event.json")
			summary.Boxscore = loadFixture[SummaryResponse](t, "summary_401909888.json").Boxscore
			comp := &summary.Header.Competitions[0]
			valid := false
			switch test {
			case "valid":
				valid = true
			case "no header":
				summary.Header.Competitions = nil
			case "no status":
				comp.Status.Type.Completed = nil
				valid = true
			case "no date":
				comp.Date = ""
				valid = true
			case "no ID":
				summary.Header.Id = ""
				valid = true
			case "unfinished":
				*comp.Status.Type.Completed = false
			case "wrong ID":
				summary.Header.Id = "7"
			case "wrong date":
				comp.Date = "2026-10-28T00:00Z"
			case "wrong team":
				comp.Competitors[0].Team.Id = "9"
			case "wrong score":
				comp.Competitors[0].Score = "119"
			case "home twice":
				summary.Boxscore.Players = append(summary.Boxscore.Players, summary.Boxscore.Players[1])
			case "away twice":
				summary.Boxscore.Players = append(summary.Boxscore.Players, summary.Boxscore.Players[0])
			case "points overflow":
				stats := summary.Boxscore.Players[0].Statistics[0]
				for i, label := range stats.Labels {
					if label == "PTS" {
						stats.Athletes[0].Stats[i] = "258"
					}
				}
			}
			err := newEntityTransformer().MapBoxScore(summary, &game)
			require.Equal(t, valid, err == nil)
		})
	}
}
