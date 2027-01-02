package ports

import (
	"IMP/app/internal/core/games"
	"errors"
)

// ErrSourceConflict означает, что номер матча в этом турнире и источнике уже занят.
var ErrSourceConflict = errors.New("game source already belongs to another game")

// GamesRepo хранит матчи и сведения об источнике статистики.
type GamesRepo interface {
	// Exists ищет игру по времени, турниру и названию.
	Exists(model games.GameModel) (bool, error)
	// CreateIfAbsent возвращает true только при вставке новой игры.
	CreateIfAbsent(game games.GameModel) (games.GameModel, bool, error)
	// GetIdentity читает стороны и источник по тому же ключу, что и Exists.
	GetIdentity(game games.GameModel) (games.GameIdentity, error)
	// CreateSource записывает источник новой игры. Занятый номер даёт ErrSourceConflict.
	CreateSource(source games.GameSource) error
}
