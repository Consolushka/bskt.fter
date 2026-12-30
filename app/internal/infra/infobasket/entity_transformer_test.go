package infobasket

import (
	"IMP/app/internal/core/tournaments"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestEntityTransformer_GameDuration проверяет длительность матча без овертайма и с одним или двумя овертаймами.
func TestEntityTransformer_GameDuration(t *testing.T) {
	transformer := NewEntityTransformer()
	game := GameBoxScoreResponse{
		GameDate:    "14.02.2026",
		GameTimeMsk: "21.30",
		GameTeams:   []TeamBoxScoreDto{{TeamNumber: 1, TeamID: 42}, {TeamNumber: 2, TeamID: 43}},
	}
	overtime := 5
	tournament := tournaments.TournamentModel{RegulationDuration: 40, OvertimeDuration: &overtime}
	for periods, want := range map[int]int{4: 40, 5: 45, 6: 50} {
		game.MaxPeriod = periods
		entity, err := transformer.Transform(game)
		require.NoError(t, err)
		duration, err := tournament.GameDuration(entity.Periods)
		require.NoError(t, err)
		assert.Equal(t, want, duration, "periods: %d", periods)
	}
}

// TestCheckedSides проверяет распределение команд по сторонам и отбраковку неверных номеров.
func TestCheckedSides(t *testing.T) {
	home := TeamBoxScoreDto{TeamNumber: 1, TeamID: 42}
	away := TeamBoxScoreDto{TeamNumber: 2, TeamID: 43}
	game := GameBoxScoreResponse{GameTeams: []TeamBoxScoreDto{away, home}}
	sides, err := game.checkedSides()
	require.NoError(t, err)
	require.Equal(t, [2]*TeamBoxScoreDto{&home, &away}, sides)
	for _, tc := range []struct {
		teams  []TeamBoxScoreDto
		reason string
	}{
		{[]TeamBoxScoreDto{home}, "missing or duplicate team"},
		{[]TeamBoxScoreDto{home, home}, "invalid team block"},
		{[]TeamBoxScoreDto{home, {TeamNumber: 3, TeamID: 43}}, "invalid team block"},
		{[]TeamBoxScoreDto{home, {TeamNumber: 2}}, "invalid team block"},
		{[]TeamBoxScoreDto{home, {TeamNumber: 2, TeamID: 42}}, "missing or duplicate team"},
	} {
		game.GameTeams = tc.teams
		_, err = game.checkedSides()
		require.EqualError(t, err, tc.reason)
	}
}

func TestEntityTransformer_Transform(t *testing.T) {
	transformer := EntityTransformer{}

	game := GameBoxScoreResponse{
		GameDate:    "14.02.2026",
		GameTimeMsk: "21.30",
		MaxPeriod:   6,
		GameTeams: []TeamBoxScoreDto{
			{
				TeamName: TeamNameBoxScoreDto{
					CompTeamAbcNameEn:    "HOME",
					CompTeamNameEn:       "Home Team",
					CompTeamRegionNameEn: "Home City",
				},
				TeamNumber: 1, TeamID: 2650,
				Score: 100,
				Players: []PlayerBoxScoreDto{
					{
						PersonID:     10,
						PersonNameEn: "New Player",
						PersonNameRu: "Новый Игрок",
						PersonBirth:  "01.01.2000",
						Seconds:      900,
						PlusMinus:    7,
					},
					{
						PersonID:     11,
						PersonNameEn: "Bad Date",
						PersonBirth:  "31-12-2000",
						Seconds:      100,
						PlusMinus:    -2,
					},
				},
			},
			{
				TeamName: TeamNameBoxScoreDto{
					CompTeamAbcNameEn:    "Away T",
					CompTeamNameEn:       "Away Team",
					CompTeamRegionNameEn: "Away City",
				},
				TeamNumber: 2, TeamID: 1390,
				Score: 94,
				Players: []PlayerBoxScoreDto{
					{
						PersonID:     20,
						PersonNameEn: "Away Player",
						PersonBirth:  "02.02.2001",
						Seconds:      850,
						PlusMinus:    -3,
					},
				},
			},
		},
	}

	_, err := transformer.Transform(game)
	require.ErrorContains(t, err, "birth date")
	game.GameTeams[0].Players[1].PersonBirth = ""
	entity, err := transformer.Transform(game)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if entity.HomeTeamExternalId != 2650 || entity.AwayTeamExternalId != 1390 {
		t.Fatalf("unexpected team ids: %d, %d", entity.HomeTeamExternalId, entity.AwayTeamExternalId)
	}

	expectedScheduled, _ := time.Parse("02.01.2006 15.04", "14.02.2026 21.30")
	if !entity.GameModel.ScheduledAt.Equal(expectedScheduled) {
		t.Fatalf("unexpected scheduled time: %v", entity.GameModel.ScheduledAt)
	}

	if entity.HomeTeamStat.TeamModel.Name != "Home Team" {
		t.Fatalf("unexpected home team name: %s", entity.HomeTeamStat.TeamModel.Name)
	}
	if entity.HomeTeamStat.TeamModel.Alias != "HOME" {
		t.Fatalf("unexpected home alias: %s", entity.HomeTeamStat.TeamModel.Alias)
	}
	if entity.HomeTeamStat.GameTeamStatModel.Score != 100 {
		t.Fatalf("unexpected home score: %d", entity.HomeTeamStat.GameTeamStatModel.Score)
	}
	if entity.HomeTeamStat.GameTeamStatModel.FinalDiff != 6 {
		t.Fatalf("unexpected home final diff: %d", entity.HomeTeamStat.GameTeamStatModel.FinalDiff)
	}

	if len(entity.HomeTeamStat.PlayerStats) != 2 {
		t.Fatalf("unexpected home players count: %d", len(entity.HomeTeamStat.PlayerStats))
	}
	if entity.HomeTeamStat.PlayerStats[0].PlayerModel.FullName != "Новый Игрок" {
		t.Fatalf("expected fallback russian name, got %s", entity.HomeTeamStat.PlayerStats[0].PlayerModel.FullName)
	}
	if entity.HomeTeamStat.PlayerStats[1].PlayerExternalId != "11" {
		t.Fatalf("expected player with missing birth date, got external id %s", entity.HomeTeamStat.PlayerStats[1].PlayerExternalId)
	}

	if entity.AwayTeamStat.TeamModel.Name != "Away Team" {
		t.Fatalf("unexpected away team name: %s", entity.AwayTeamStat.TeamModel.Name)
	}
	// Сокращение «Away T» — просто обрезанное имя: алиас не берём, его сгенерирует репозиторий.
	if entity.AwayTeamStat.TeamModel.Alias != "" {
		t.Fatalf("expected empty alias for truncated abbreviation, got %s", entity.AwayTeamStat.TeamModel.Alias)
	}
	if entity.AwayTeamStat.GameTeamStatModel.Score != 94 {
		t.Fatalf("unexpected away score: %d", entity.AwayTeamStat.GameTeamStatModel.Score)
	}
	if entity.AwayTeamStat.GameTeamStatModel.FinalDiff != -6 {
		t.Fatalf("unexpected away final diff: %d", entity.AwayTeamStat.GameTeamStatModel.FinalDiff)
	}
}

func TestEntityTransformer_Transform_InvalidGameDateTime(t *testing.T) {
	transformer := EntityTransformer{}

	game := GameBoxScoreResponse{
		GameDate:    "bad-date",
		GameTimeMsk: "21.30",
		GameTeams: []TeamBoxScoreDto{
			{TeamName: TeamNameBoxScoreDto{CompTeamAbcNameEn: "A"}},
			{TeamName: TeamNameBoxScoreDto{CompTeamAbcNameEn: "B"}},
		},
	}

	_, err := transformer.Transform(game)
	if err == nil {
		t.Fatal("expected error for invalid game date/time")
	}
}

func TestPlayersTrans(t *testing.T) {
	t.Run("success_regular_name", func(t *testing.T) {
		player := PlayerBoxScoreDto{
			PersonID:     1,
			PersonNameEn: "John Doe",
			PersonNameRu: "Джон Доу",
			PersonBirth:  "03.03.2003",
			Seconds:      777,
			PlusMinus:    9,
		}

		result, err := playersTrans(player)
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if result.PlayerExternalId != "1" {
			t.Fatalf("unexpected external id: %s", result.PlayerExternalId)
		}
		if result.PlayerModel.FullName != "John Doe" {
			t.Fatalf("unexpected full name: %s", result.PlayerModel.FullName)
		}
		if result.GameTeamPlayerStatModel.PlayedSeconds != 777 {
			t.Fatalf("unexpected seconds: %d", result.GameTeamPlayerStatModel.PlayedSeconds)
		}
		if result.GameTeamPlayerStatModel.PlsMin != 9 {
			t.Fatalf("unexpected plus-minus: %d", result.GameTeamPlayerStatModel.PlsMin)
		}
	})

	t.Run("success_new_player_name_fallback", func(t *testing.T) {
		player := PlayerBoxScoreDto{
			PersonID:     2,
			PersonNameEn: "New Player",
			PersonNameRu: "Новый Игрок",
			PersonBirth:  "04.04.2004",
		}

		result, err := playersTrans(player)
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if result.PlayerModel.FullName != "Новый Игрок" {
			t.Fatalf("expected russian fallback name, got %s", result.PlayerModel.FullName)
		}
	})

	t.Run("invalid_birth_date", func(t *testing.T) {
		player := PlayerBoxScoreDto{
			PersonID:     3,
			PersonNameEn: "Bad Birth",
			PersonBirth:  "2004-04-04",
		}

		_, err := playersTrans(player)
		if err == nil {
			t.Fatal("expected error for invalid birth date")
		}
	})

	t.Run("field_goals_percentage_zero_attempts", func(t *testing.T) {
		player := PlayerBoxScoreDto{
			PersonID:    4,
			PersonBirth: "01.01.2000",
			Shot2:       0,
			Shot3:       0,
		}

		result, err := playersTrans(player)
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if result.GameTeamPlayerStatModel.FieldGoalsPercentage != 0 {
			t.Fatalf("expected 0 percentage for 0 attempts, got %f", result.GameTeamPlayerStatModel.FieldGoalsPercentage)
		}
	})

	t.Run("field_goals_percentage_with_attempts", func(t *testing.T) {
		player := PlayerBoxScoreDto{
			PersonID:    5,
			PersonBirth: "01.01.2000",
			Goal2:       1,
			Shot2:       2,
			Goal3:       1,
			Shot3:       2,
		}

		result, err := playersTrans(player)
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		expected := float32(0.5)
		if result.GameTeamPlayerStatModel.FieldGoalsPercentage != expected {
			t.Errorf("expected %f percentage, got %f", expected, result.GameTeamPlayerStatModel.FieldGoalsPercentage)
		}
	})
}
