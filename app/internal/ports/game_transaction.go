package ports

// GameTransaction объединяет запись игры, команд и игроков в одну транзакцию.
type GameTransaction interface {
	// Within откатывает изменения при ошибке действия и возвращает ошибку фиксации.
	Within(func(GamesRepo, TeamsRepo, PlayersRepo) error) error
}
