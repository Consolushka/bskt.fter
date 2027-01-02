package games

import (
	"IMP/app/internal/core/teams"
	"fmt"
	"time"
)

// GameStatEntity содержит игру, стороны и статистику участников.
type GameStatEntity struct {
	GameModel GameModel
	// Periods включает четыре основные четверти и все овертаймы.
	Periods        int
	ExternalGameId string
	// RetryDateUTC задаёт день ручного повтора, когда день отбора может отличаться от времени игры.
	RetryDateUTC       time.Time
	HomeTeamExternalId int
	AwayTeamExternalId int
	HomeTeamStat       teams.TeamStatEntity
	AwayTeamStat       teams.TeamStatEntity
}

// AssignTeams подставляет в игру команды из базы и собирает из их алиасов название.
// Название входит в ключ игры, поэтому собирается только из алиасов, лежащих в базе:
// сокращения провайдера меняются, и одна игра записалась бы дважды.
func (e *GameStatEntity) AssignTeams(home, away teams.TeamModel) {
	e.HomeTeamStat.TeamModel = home
	e.AwayTeamStat.TeamModel = away
	e.GameModel.Title = home.Alias + " - " + away.Alias
}

// HasValidExternalTeamIDs проверяет, что номера команд у источника положительны и различны.
func (g GameStatEntity) HasValidExternalTeamIDs() bool {
	return g.HomeTeamExternalId > 0 && g.AwayTeamExternalId > 0 && g.HomeTeamExternalId != g.AwayTeamExternalId
}

// GameIdentity хранит известные стороны и источник ранее сохранённой игры.
type GameIdentity struct {
	// HomeTeamId равен нулю, если в базе нет строки хозяев.
	HomeTeamId uint
	// AwayTeamId равен нулю, если в базе нет строки гостей.
	AwayTeamId uint
	// Scope указывает источник, когда он известен.
	Scope string
	// ExternalId хранит номер матча в этом источнике.
	ExternalId string
}

// Check проверяет совпадение сторон и номера матча в пределах одного источника.
func (id GameIdentity) Check(game GameStatEntity, scope string) error {
	home, away := game.HomeTeamStat.TeamModel.Id, game.AwayTeamStat.TeamModel.Id
	if id.HomeTeamId != 0 && id.HomeTeamId != home || id.AwayTeamId != 0 && id.AwayTeamId != away ||
		id.Scope == scope && id.ExternalId != "" && id.ExternalId != game.ExternalGameId {
		return fmt.Errorf("game identity conflict: stored teams %d/%d source %s/%s, incoming teams %d/%d source %s/%s",
			id.HomeTeamId, id.AwayTeamId, id.Scope, id.ExternalId, home, away, scope, game.ExternalGameId)
	}
	return nil
}

// ProtocolError содержит только проверенные данные для предупреждения о расхождении протокола.
type ProtocolError string

// Error возвращает причину отказа без содержимого ответа провайдера.
func (e ProtocolError) Error() string { return string(e) }
