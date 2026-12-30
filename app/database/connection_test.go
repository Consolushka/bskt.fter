package database

import (
	"IMP/app/internal/infra/config"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// TestOpen проверяет, что ошибка не раскрывает пароль и не затрагивает общее соединение.
func TestOpen(t *testing.T) {
	old := db
	defer func() { db = old }()
	cached := &gorm.DB{}
	db = cached
	conn, err := Open(config.DatabaseConfig{Port: "invalid", Password: "secret"})
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "secret")
	assert.Nil(t, conn)
	assert.Same(t, cached, db)
}

// TestGetDB проверяет доступ к общему соединению до и после открытия.
func TestGetDB(t *testing.T) {
	// Сбрасываем глобальное состояние перед тестом
	oldDb := db
	db = nil
	defer func() { db = oldDb }()

	t.Run("should return nil if db is not initiated", func(t *testing.T) {
		res := GetDB()
		assert.Nil(t, res)
	})

	t.Run("should return db instance if initiated", func(t *testing.T) {
		mockDB := &gorm.DB{}
		db = mockDB
		res := GetDB()
		assert.Equal(t, mockDB, res)
	})
}

// TestOpenDbConnection_Singleton проверяет повторное использование соединения.
func TestOpenDbConnection_Singleton(t *testing.T) {
	// Сбрасываем глобальное состояние
	oldDb := db
	mockDB := &gorm.DB{}
	db = mockDB
	defer func() { db = oldDb }()

	// Если db уже не nil, функция должна вернуть её сразу, не пытаясь подключиться
	res := OpenDbConnection(config.DatabaseConfig{})
	assert.Equal(t, mockDB, res)
}

// TestOpenDbConnection_Panic проверяет остановку запуска при ошибке соединения.
func TestOpenDbConnection_Panic(t *testing.T) {
	// Сбрасываем глобальное состояние
	oldDb := db
	db = nil
	defer func() { db = oldDb }()

	assert.PanicsWithValue(t, "failed to connect database", func() {
		OpenDbConnection(config.DatabaseConfig{Port: "invalid"})
	})
}
