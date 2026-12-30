package sportoteka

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
	game := GameBoxScoreEntity{Teams: []TeamBoxScoreEntity{{TeamNumber: 1}, {TeamNumber: 2}}}
	overtime := 5
	tournament := tournaments.TournamentModel{RegulationDuration: 40, OvertimeDuration: &overtime}
	for periods, want := range map[int]int{4: 40, 5: 45, 6: 50} {
		game.Game.Periods = periods
		entity, err := transformer.Transform(game)
		require.NoError(t, err)
		duration, err := tournament.GameDuration(entity.Periods)
		require.NoError(t, err)
		assert.Equal(t, want, duration, "periods: %d", periods)
	}
}

func intPtr(v int) *int {
	return &v
}

func TestEntityTransformer_Transform(t *testing.T) {
	transformer := EntityTransformer{}

	scheduledAt := time.Date(2026, 2, 14, 12, 30, 0, 0, time.UTC)
	game := GameBoxScoreEntity{
		Game: GameInfoEntity{
			Periods:       6,
			ScheduledTime: scheduledAt,
		},
		Team1: TeamInfoEntity{
			AbcName:    "T1",
			Name:       "Home Team",
			RegionName: "Home City",
		},
		Team2: TeamInfoEntity{
			AbcName:    "Away T",
			Name:       "Away Team",
			RegionName: "Away City",
		},
		Teams: []TeamBoxScoreEntity{
			{
				TeamNumber: 2,
				Total: TeamBoxScoreTotalsEntity{
					Points: 88,
				},
				Starts: []TeamBoxScoreStartEntity{
					{
						StartRole: "Team",
					},
					{
						StartRole: "Player",
						PersonId:  intPtr(2),
						LastName:  "Away",
						FirstName: "Player",
						Birthday:  "2001-02-03T00:00:00",
						Stats: PlayerBoxScoreStatsEntity{
							Second:    600,
							PlusMinus: -5,
						},
					},
				},
			},
			{
				TeamNumber: 1,
				Total: TeamBoxScoreTotalsEntity{
					Points: 95,
				},
				Starts: []TeamBoxScoreStartEntity{
					{
						StartRole: "Player",
						PersonId:  intPtr(1),
						LastName:  "Home",
						FirstName: "Good",
						Birthday:  "2000-01-01T00:00:00",
						Stats: PlayerBoxScoreStatsEntity{
							Second:    900,
							PlusMinus: 10,
						},
					},
					{
						StartRole: "Player",
						PersonId:  intPtr(3),
						LastName:  "Home",
						FirstName: "BadBirth",
						Birthday:  "bad-date",
						Stats: PlayerBoxScoreStatsEntity{
							Second:    120,
							PlusMinus: 0,
						},
					},
				},
			},
		},
	}

	entity, err := transformer.Transform(game)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if entity.GameModel.ScheduledAt != scheduledAt {
		t.Fatalf("unexpected scheduledAt: %v", entity.GameModel.ScheduledAt)
	}

	if entity.HomeTeamStat.TeamModel.Name != "Home Team" {
		t.Fatalf("unexpected home team name: %s", entity.HomeTeamStat.TeamModel.Name)
	}
	if entity.HomeTeamStat.TeamModel.Alias != "T1" {
		t.Fatalf("unexpected home alias: %s", entity.HomeTeamStat.TeamModel.Alias)
	}
	if entity.HomeTeamStat.GameTeamStatModel.Score != 95 {
		t.Fatalf("unexpected home score: %d", entity.HomeTeamStat.GameTeamStatModel.Score)
	}
	if entity.HomeTeamStat.GameTeamStatModel.FinalDiff != 7 {
		t.Fatalf("unexpected home final diff: %d", entity.HomeTeamStat.GameTeamStatModel.FinalDiff)
	}
	// One valid player, one invalid birthday skipped.
	if len(entity.HomeTeamStat.PlayerStats) != 1 {
		t.Fatalf("unexpected home players count: %d", len(entity.HomeTeamStat.PlayerStats))
	}
	if entity.HomeTeamStat.PlayerStats[0].PlayerExternalId != "1" {
		t.Fatalf("unexpected home player external id: %s", entity.HomeTeamStat.PlayerStats[0].PlayerExternalId)
	}

	if entity.AwayTeamStat.TeamModel.Name != "Away Team" {
		t.Fatalf("unexpected away team name: %s", entity.AwayTeamStat.TeamModel.Name)
	}
	// Сокращение «Away T» — просто обрезанное имя: алиас не берём, его сгенерирует репозиторий.
	if entity.AwayTeamStat.TeamModel.Alias != "" {
		t.Fatalf("expected empty alias for truncated abbreviation, got %s", entity.AwayTeamStat.TeamModel.Alias)
	}
	if entity.AwayTeamStat.GameTeamStatModel.Score != 88 {
		t.Fatalf("unexpected away score: %d", entity.AwayTeamStat.GameTeamStatModel.Score)
	}
	if entity.AwayTeamStat.GameTeamStatModel.FinalDiff != -7 {
		t.Fatalf("unexpected away final diff: %d", entity.AwayTeamStat.GameTeamStatModel.FinalDiff)
	}
	// One Team-role player skipped, one valid player remains.
	if len(entity.AwayTeamStat.PlayerStats) != 1 {
		t.Fatalf("unexpected away players count: %d", len(entity.AwayTeamStat.PlayerStats))
	}
	if entity.AwayTeamStat.PlayerStats[0].PlayerExternalId != "2" {
		t.Fatalf("unexpected away player external id: %s", entity.AwayTeamStat.PlayerStats[0].PlayerExternalId)
	}
}

func TestEntityTransformer_PlayerTransform(t *testing.T) {
	transformer := EntityTransformer{}

	t.Run("success_case", func(t *testing.T) {
		player := TeamBoxScoreStartEntity{
			PersonId:  intPtr(42),
			LastName:  "Doe",
			FirstName: "John",
			Birthday:  "1999-12-31T00:00:00",
			Stats: PlayerBoxScoreStatsEntity{
				Second:    321,
				PlusMinus: 7,
			},
		}

		stat, err := transformer.playerTransform(player)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if stat.PlayerExternalId != "42" {
			t.Fatalf("unexpected external id: %s", stat.PlayerExternalId)
		}
		if stat.PlayerModel.FullName != "Doe John" {
			t.Fatalf("unexpected full name: %s", stat.PlayerModel.FullName)
		}
		if stat.GameTeamPlayerStatModel.PlayedSeconds != 321 {
			t.Fatalf("unexpected played seconds: %d", stat.GameTeamPlayerStatModel.PlayedSeconds)
		}
		if stat.GameTeamPlayerStatModel.PlsMin != 7 {
			t.Fatalf("unexpected plus-minus: %d", stat.GameTeamPlayerStatModel.PlsMin)
		}
	})

	t.Run("invalid_birthday", func(t *testing.T) {
		player := TeamBoxScoreStartEntity{
			PersonId:  intPtr(1),
			LastName:  "Invalid",
			FirstName: "Birth",
			Birthday:  "bad-date",
		}

		_, err := transformer.playerTransform(player)
		if err == nil {
			t.Fatal("expected error for invalid birthday")
		}
	})

	t.Run("field_goals_percentage_zero_attempts", func(t *testing.T) {
		player := TeamBoxScoreStartEntity{
			PersonId: intPtr(4),
			Birthday: "2000-01-01T00:00:00",
			Stats: PlayerBoxScoreStatsEntity{
				Shot2: 0,
				Shot3: 0,
			},
		}

		result, err := transformer.playerTransform(player)
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if result.GameTeamPlayerStatModel.FieldGoalsPercentage != 0 {
			t.Fatalf("expected 0 percentage for 0 attempts, got %f", result.GameTeamPlayerStatModel.FieldGoalsPercentage)
		}
	})

	t.Run("field_goals_percentage_with_attempts", func(t *testing.T) {
		player := TeamBoxScoreStartEntity{
			PersonId: intPtr(5),
			Birthday: "2000-01-01T00:00:00",
			Stats: PlayerBoxScoreStatsEntity{
				Goal2: 1,
				Shot2: 2, // 1/2 = 0.5
				Goal3: 1,
				Shot3: 2, // (1+1)/(2+2) = 2/4 = 0.5
			},
		}

		result, err := transformer.playerTransform(player)
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		expected := float32(0.5)
		if result.GameTeamPlayerStatModel.FieldGoalsPercentage != expected {
			t.Errorf("expected %f percentage, got %f", expected, result.GameTeamPlayerStatModel.FieldGoalsPercentage)
		}
	})
}
