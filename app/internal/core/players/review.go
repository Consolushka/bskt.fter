package players

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// ReviewError объясняет оператору, почему его решение нельзя применить.
type ReviewError string

// ErrPlayerNotFound означает, что указанный игрок отсутствует или уже удалён.
const ErrPlayerNotFound ReviewError = "игрок не найден"

// SourceDateConfirmation разрешает ещё одну дату рождения для конкретной привязки.
type SourceDateConfirmation struct {
	// Scope определяет источник номера.
	Scope string
	// ExternalId хранит номер игрока в источнике.
	ExternalId string
	// Date указывает подтверждённый оператором календарный день.
	Date time.Time
}

// LinkTransfer показывает изменение допустимой даты у переносимой привязки.
type LinkTransfer struct {
	// PlayerExternalIdModel содержит исходного владельца и прежнее исключение.
	PlayerExternalIdModel
	// NextDate требует подтверждения. Без неё исключение после переноса не нужно.
	NextDate *time.Time
	// Conflict запрещает перенос, если нужно сохранить сразу две дополнительные даты.
	Conflict bool
}

// MarkTransfer описывает изменение отметки о разных людях.
type MarkTransfer struct {
	// Before хранит исходную пару и время решения.
	Before DistinctPlayerModel
	// After хранит итоговую пару и время решения.
	After DistinctPlayerModel
	// Exists означает, что итоговая пара уже отмечена и останется без изменений.
	Exists bool
}

// StatConflict указывает на статистику обоих игроков за одну команду в одной игре.
type StatConflict struct {
	// GameId указывает на игру.
	GameId uint
	// TeamId указывает на команду.
	TeamId uint
}

// MergePlan описывает последствия слияния на момент чтения.
type MergePlan struct {
	// Keep сохраняет имя и дату рождения.
	Keep PlayerModel
	// From удаляется после переноса.
	From PlayerModel
	// Stats показывает число переносимых строк статистики.
	Stats int64
	// KeepLinks остаются без изменений.
	KeepLinks []PlayerExternalIdModel
	// Links показывает изменения переносимых привязок.
	Links []LinkTransfer
	// Marks показывает изменения отметок о разных людях.
	Marks []MarkTransfer
	// Conflicts перечисляет совпадения игры и команды у обоих игроков.
	Conflicts []StatConflict
	// Distinct запрещает слияние до явной отмены отметки оператором.
	Distinct bool
	// DateLoss запрещает замену известной даты неизвестной.
	DateLoss bool
}

// MergeResult перечисляет записи, перенесённые при успешном слиянии.
type MergeResult struct {
	// KeepId указывает на оставшегося игрока.
	KeepId uint
	// Stats хранит число перенесённых строк статистики.
	Stats int64
	// Links хранит число перенесённых внешних номеров.
	Links int64
	// Marks учитывает все исходные отметки, включая совпавшие с существующими.
	Marks int64
}

// Error возвращает причину отказа без служебной диагностики базы данных.
func (e ReviewError) Error() string { return string(e) }

// NewDistinctPair проверяет номера игроков и ставит меньший первым.
func NewDistinctPair(first, second uint) (DistinctPlayerModel, error) {
	if first == second || min(first, second) == 0 || max(first, second) > math.MaxInt32 {
		return DistinctPlayerModel{}, ReviewError("нужны два разных положительных ID игроков")
	}
	return DistinctPlayerModel{PlayerId1: min(first, second), PlayerId2: max(first, second)}, nil
}

// NewMergePlan рассчитывает перенос по привязкам и отметкам обоих игроков.
func NewMergePlan(keep, from PlayerModel, links []PlayerExternalIdModel, marks []DistinctPlayerModel) MergePlan {
	p := MergePlan{Keep: keep, From: from}
	unknown := !IsKnownBirthDate(keep.BirthDate)
	p.DateLoss = unknown && IsKnownBirthDate(from.BirthDate)
	for _, link := range links {
		if link.PlayerId == keep.Id {
			p.KeepLinks = append(p.KeepLinks, link)
			continue
		}
		move := LinkTransfer{PlayerExternalIdModel: link}
		if unknown {
			p.DateLoss = p.DateLoss || link.ConfirmedSourceBirthDate != nil
		} else {
			move.NextDate, move.Conflict = nextDate(keep.BirthDate, from.BirthDate, link.ConfirmedSourceBirthDate)
		}
		p.Links = append(p.Links, move)
	}
	p.planMarks(marks)
	return p
}

// Check проверяет препятствия и точное соответствие подтверждений текущему плану.
func (p MergePlan) Check(confirmations []SourceDateConfirmation) error {
	if err := p.checkRestrictions(); err != nil {
		return err
	}
	return p.checkConfirmations(confirmations)
}

func (p MergePlan) checkRestrictions() error {
	if p.Distinct {
		return ReviewError("игроки отмечены как разные люди, сначала отмените отметку")
	}
	if len(p.Conflicts) != 0 {
		var msg strings.Builder
		msg.WriteString("конфликт статистики")
		for _, c := range p.Conflicts {
			fmt.Fprintf(&msg, " (игра %d, команда %d)", c.GameId, c.TeamId)
		}
		return ReviewError(msg.String())
	}
	if p.DateLoss {
		return ReviewError("будет потеряна дата рождения, поменяйте направление или уточните дату у --keep")
	}
	return nil
}

func (p MergePlan) checkConfirmations(confirmations []SourceDateConfirmation) error {
	confirmed := make(map[SourceDateConfirmation]bool)
	for _, c := range confirmations {
		scope, err := LinkScope(c.Scope, c.ExternalId)
		c.Scope, c.Date = scope, CalendarDay(c.Date)
		if err != nil || confirmed[c] {
			return ReviewError("повторное или неверное подтверждение даты рождения")
		}
		confirmed[c] = true
	}
	for _, link := range p.Links {
		if link.Conflict {
			return ReviewError(fmt.Sprintf("три разные даты рождения для %s/%s", link.Scope, link.ExternalId))
		}
		if link.NextDate == nil {
			continue
		}
		c := SourceDateConfirmation{link.Scope, link.ExternalId, *link.NextDate}
		if !confirmed[c] {
			return ReviewError(fmt.Sprintf("требуется --confirm-source-date %s/%s=%s", c.Scope, c.ExternalId, c.Date.Format(time.DateOnly)))
		}
		delete(confirmed, c)
	}
	if len(confirmed) != 0 {
		return ReviewError("лишнее подтверждение даты рождения")
	}
	return nil
}

func nextDate(keep, from time.Time, old *time.Time) (*time.Time, bool) {
	keep, from = CalendarDay(keep), CalendarDay(from)
	var next *time.Time
	if !from.IsZero() && from != keep {
		next = &from
	}
	if old != nil {
		day := CalendarDay(*old)
		if !day.IsZero() && day != keep && day != from {
			if next != nil {
				return nil, true
			}
			next = &day
		}
	}
	return next, false
}

func (p *MergePlan) planMarks(marks []DistinctPlayerModel) {
	existing := make(map[uint]DistinctPlayerModel)
	for _, mark := range marks {
		if other, ok := mark.other(p.Keep.Id); ok {
			existing[other] = mark
		}
	}
	for _, mark := range marks {
		other, ok := mark.other(p.From.Id)
		if !ok {
			continue
		}
		if other == p.Keep.Id {
			p.Distinct = true
			continue
		}
		after, exists := existing[other]
		if !exists {
			after.PlayerId1, after.PlayerId2 = min(p.Keep.Id, other), max(p.Keep.Id, other)
			after.CreatedAt = mark.CreatedAt
		}
		p.Marks = append(p.Marks, MarkTransfer{Before: mark, After: after, Exists: exists})
	}
}

func (m DistinctPlayerModel) other(id uint) (uint, bool) {
	if m.PlayerId1 == id {
		return m.PlayerId2, true
	}
	return m.PlayerId1, m.PlayerId2 == id
}
