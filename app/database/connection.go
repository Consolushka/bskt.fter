package database

import (
	"IMP/app/internal/infra/config"
	"errors"
	"fmt"
	"strings"

	compositelogger "github.com/Consolushka/golang.composite_logger/pkg"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Open открывает отдельное соединение без вывода запросов и параметров подключения.
func Open(cfg config.DatabaseConfig) (*gorm.DB, error) {
	escape := strings.NewReplacer(`\`, `\\`, `'`, `\'`)
	dsn := fmt.Sprintf("host='%s' user='%s' password='%s' dbname='%s' port='%s' sslmode=disable",
		escape.Replace(cfg.Host), escape.Replace(cfg.User), escape.Replace(cfg.Password), escape.Replace(cfg.Name), escape.Replace(cfg.Port))
	connection, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		return nil, errors.New("failed to connect database")
	}
	return connection, nil
}

// OpenDbConnection запоминает первое соединение. При ошибке останавливает запуск приложения.
func OpenDbConnection(cfg config.DatabaseConfig) *gorm.DB {
	if db != nil {
		return db
	}

	connection, err := Open(cfg)
	if err != nil {
		compositelogger.Error("failed to connect database", map[string]interface{}{
			"host":   cfg.Host,
			"dbName": cfg.Name,
			"port":   cfg.Port,
			"error":  err,
		})
		panic("failed to connect database")
	}

	connection.Logger = logger.Default
	db = connection
	return db
}

// GetDB возвращает общее соединение или nil до его открытия.
func GetDB() *gorm.DB {
	if db == nil {
		compositelogger.Error("db is not initiated yet", nil)
	}
	return db
}

var db *gorm.DB
