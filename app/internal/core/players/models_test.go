package players

import (
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm/schema"
)

func TestPlayerModel_TableName(t *testing.T) {
	model := PlayerModel{}
	assert.Equal(t, "players", model.TableName())
}

func TestGameTeamPlayerStatModel_TableName(t *testing.T) {
	model := GameTeamPlayerStatModel{}
	assert.Equal(t, "game_team_player_stats", model.TableName())
}

// TestPlayerExternalIdModel_Schema проверяет ключ привязки и поиск по игроку и источнику.
func TestPlayerExternalIdModel_Schema(t *testing.T) {
	model := PlayerExternalIdModel{}
	parsed, err := schema.Parse(&model, &sync.Map{}, schema.NamingStrategy{})
	require.NoError(t, err)

	assert.Equal(t, "player_external_ids", parsed.Table)
	assert.Equal(t, []string{"scope", "external_id"}, parsed.PrimaryFieldDBNames)
	assert.Equal(t, []string{"scope", "external_id", "player_id", "confirmed_source_birth_date"}, parsed.DBNames)

	index := parsed.LookIndex("player_external_ids_player_id_scope_idx")
	require.NotNil(t, index)
	require.Len(t, index.Fields, 2)
	assert.Equal(t, "player_id", index.Fields[0].DBName)
	assert.Equal(t, "scope", index.Fields[1].DBName)
	assert.Empty(t, index.Class)
}

// TestPlayerExternalIdModel_ConfirmedSourceBirthDate проверяет хранение даты и её отсутствие.
func TestPlayerExternalIdModel_ConfirmedSourceBirthDate(t *testing.T) {
	model := PlayerExternalIdModel{}
	parsed, err := schema.Parse(&model, &sync.Map{}, schema.NamingStrategy{})
	require.NoError(t, err)
	dateField := parsed.LookUpField("confirmed_source_birth_date")
	require.NotNil(t, dateField)
	assert.Equal(t, schema.DataType("date"), dateField.DataType)
	assert.False(t, dateField.NotNull)

	ctx := t.Context()
	value, _ := dateField.ValueOf(ctx, reflect.ValueOf(model))
	assert.Nil(t, value)

	day := time.Date(1990, time.June, 15, 0, 0, 0, 0, time.UTC)
	model.ConfirmedSourceBirthDate = &day
	value, _ = dateField.ValueOf(ctx, reflect.ValueOf(model))
	assert.Equal(t, &day, value)
}

// TestDistinctPlayerModel_Schema проверяет порядок ключей и использование существующих ID игроков.
func TestDistinctPlayerModel_Schema(t *testing.T) {
	parsed, err := schema.Parse(&DistinctPlayerModel{}, &sync.Map{}, schema.NamingStrategy{})
	require.NoError(t, err)

	assert.Equal(t, "distinct_players", parsed.Table)
	assert.Equal(t, []string{"player_id_1", "player_id_2"}, parsed.PrimaryFieldDBNames)
	assert.Equal(t, []string{"player_id_1", "player_id_2", "created_at"}, parsed.DBNames)
	for _, field := range parsed.PrimaryFields {
		assert.False(t, field.AutoIncrement, field.DBName)
		assert.False(t, field.HasDefaultValue, field.DBName)
	}

	createdAt := parsed.LookUpField("created_at")
	require.NotNil(t, createdAt)
	assert.Equal(t, "CURRENT_TIMESTAMP", createdAt.DefaultValue)
}
