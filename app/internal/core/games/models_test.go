package games

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm/schema"
)

func TestGameModel_TableName(t *testing.T) {
	model := GameModel{}
	assert.Equal(t, "games", model.TableName())
}

// TestGameSource_Schema проверяет привязку к записанной игре и уникальность номера в турнире и источнике.
func TestGameSource_Schema(t *testing.T) {
	parsed, err := schema.Parse(&GameSource{}, &sync.Map{}, schema.NamingStrategy{})
	require.NoError(t, err)

	assert.Equal(t, "game_sources", parsed.Table)
	assert.Equal(t, []string{"game_id"}, parsed.PrimaryFieldDBNames)
	assert.Equal(t, []string{"game_id", "tournament_id", "scope", "external_id"}, parsed.DBNames)

	gameID := parsed.LookUpField("game_id")
	require.NotNil(t, gameID)
	assert.False(t, gameID.AutoIncrement)
	assert.False(t, gameID.HasDefaultValue)

	index := parsed.LookIndex("game_sources_tournament_scope_external_id_key")
	require.NotNil(t, index)
	require.Len(t, index.Fields, 3)
	assert.Equal(t, "UNIQUE", index.Class)
	assert.Equal(t, "tournament_id", index.Fields[0].DBName)
	assert.Equal(t, "scope", index.Fields[1].DBName)
	assert.Equal(t, "external_id", index.Fields[2].DBName)
}
