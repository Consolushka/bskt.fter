package ports

import "IMP/app/internal/core/players"

// PlayerReviewRepo хранит решения оператора по существующим игрокам.
type PlayerReviewRepo interface {
	// SetDistinct ставит или снимает отметку о разных людях. Порядок ID не важен.
	SetDistinct(first, second uint, distinct bool) error
	// LinkExternalId привязывает номер, если он ещё не занят другим игроком.
	LinkExternalId(scope, externalId string, playerId uint) error
	// PreviewMerge показывает последствия слияния и возможные препятствия без записи.
	PreviewMerge(keep, from uint) (players.MergePlan, error)
	// Merge проверяет актуальные данные и переносит все записи на keep либо отменяет изменения.
	Merge(keep, from uint, confirmations []players.SourceDateConfirmation) (players.MergeResult, error)
}
