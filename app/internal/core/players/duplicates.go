package players

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// PlayerPair хранит номера двух игроков по возрастанию.
type PlayerPair struct {
	// PlayerId1 указывает на игрока с меньшим номером.
	PlayerId1 uint `gorm:"column:player_id_1"`
	// PlayerId2 указывает на игрока с большим номером.
	PlayerId2 uint `gorm:"column:player_id_2"`
}

// PlayerTeam указывает, за какую команду выступал игрок.
type PlayerTeam struct {
	// PlayerId указывает на игрока.
	PlayerId uint
	// TeamId отличает команды даже при совпадении названий.
	TeamId uint
	// Name хранит название команды.
	Name string
}

// LastGame описывает последний по расписанию матч игрока в неудалённом турнире.
type LastGame struct {
	// ScheduledAt хранит время начала матча.
	ScheduledAt time.Time
	// Team указывает команду игрока в этом матче.
	Team string
	// Tournament хранит название турнира.
	Tournament string
	// League хранит название лиги.
	League string
	// Scope указывает источник статистики или пустую строку, если источник неизвестен.
	Scope string
	// ExternalId хранит номер игры у источника или пустую строку, если номер неизвестен.
	ExternalId string
}

// Match перечисляет все основания для проверки одной пары игроков.
type Match struct {
	// PlayerPair хранит номера сравниваемых игроков.
	PlayerPair
	// ByName означает совпадение имён с учётом инициалов и порядка двух слов.
	ByName bool
	// ByTypo означает различие в одну букву при общей известной дате рождения.
	ByTypo bool
	// ByTeam означает выступления за одну команду при общей известной дате рождения.
	ByTeam bool
}

// Duplicate содержит сведения, нужные оператору для проверки одной пары.
type Duplicate struct {
	// Match указывает пару и основания для проверки.
	Match
	// First хранит исходные данные игрока с меньшим номером.
	First PlayerModel
	// Second хранит исходные данные игрока с большим номером.
	Second PlayerModel
	// FirstGame содержит последний матч первого игрока, если он найден.
	FirstGame *LastGame
	// SecondGame содержит последний матч второго игрока, если он найден.
	SecondGame *LastGame
	// CommonTeams перечисляет общие команды по возрастанию номера, даже если даты рождения разные.
	CommonTeams []PlayerTeam
}

// DuplicateIndex группирует игроков для повторного поиска по одним и тем же данным.
type DuplicateIndex struct {
	people   map[uint]*profile
	distinct map[PlayerPair]bool
	names    map[nameKey][]uint
	days     map[time.Time][]uint
	clubs    map[clubDay][]uint
}

// NewDuplicateIndex готовит поиск без изменения исходных имён и дат.
func NewDuplicateIndex(ctx context.Context, rows []PlayerModel, distinct []PlayerPair, teams []PlayerTeam) (*DuplicateIndex, error) {
	if err := searchErr(ctx); err != nil {
		return nil, err
	}
	d := &DuplicateIndex{
		people:   make(map[uint]*profile, len(rows)),
		distinct: make(map[PlayerPair]bool, len(distinct)),
		names:    make(map[nameKey][]uint),
		days:     make(map[time.Time][]uint),
		clubs:    make(map[clubDay][]uint),
	}
	for _, pair := range distinct {
		if err := searchErr(ctx); err != nil {
			return nil, err
		}
		d.distinct[pair] = true
	}
	for _, row := range rows {
		if err := searchErr(ctx); err != nil {
			return nil, err
		}
		d.addPlayer(row)
	}
	for _, team := range teams {
		if err := searchErr(ctx); err != nil {
			return nil, err
		}
		d.addTeam(team)
	}
	return d, nil
}

// Walk передаёт каждую непроверенную пару один раз в порядке номеров и останавливается при первой ошибке.
func (d *DuplicateIndex) Walk(ctx context.Context, visit func(Match) error) error {
	for _, first := range slices.Sorted(maps.Keys(d.people)) {
		if err := searchErr(ctx); err != nil {
			return err
		}
		matches, err := d.matches(ctx, d.people[first])
		if err != nil {
			return err
		}
		for _, second := range slices.Sorted(maps.Keys(matches)) {
			if err := searchErr(ctx); err != nil {
				return err
			}
			if err := visit(matches[second]); err != nil {
				return err
			}
		}
	}
	return searchErr(ctx)
}

// Details дополняет пару из Walk этого индекса последними играми и всей историей общих команд.
func (d *DuplicateIndex) Details(m Match, games map[uint]LastGame) Duplicate {
	a, b := d.people[m.PlayerId1], d.people[m.PlayerId2]
	pair := Duplicate{Match: m, First: a.row, Second: b.row}
	if g, ok := games[m.PlayerId1]; ok {
		pair.FirstGame = &g
	}
	if g, ok := games[m.PlayerId2]; ok {
		pair.SecondGame = &g
	}
	for id, team := range a.teams {
		if _, ok := b.teams[id]; ok {
			pair.CommonTeams = append(pair.CommonTeams, team)
		}
	}
	slices.SortFunc(pair.CommonTeams, func(a, b PlayerTeam) int { return cmp.Compare(a.TeamId, b.TeamId) })
	return pair
}

type profile struct {
	row   PlayerModel
	day   time.Time
	name  []rune
	keys  []nameKey
	teams map[uint]PlayerTeam
}

type clubDay struct {
	team uint
	day  time.Time
}

type nameKey struct {
	form     string
	position int
	short    bool
}

func (d *DuplicateIndex) addPlayer(row PlayerModel) {
	words := strings.Fields(strings.ToLower(row.FullName))
	p := &profile{row: row, day: CalendarDay(row.BirthDate), name: []rune(strings.Join(words, " "))}
	p.keys = nameKeys(words)
	d.people[row.Id] = p
	for _, k := range p.keys {
		d.names[k] = append(d.names[k], row.Id)
	}
	if !p.day.IsZero() && len(p.name) != 0 {
		d.days[p.day] = append(d.days[p.day], row.Id)
	}
}

func (d *DuplicateIndex) addTeam(team PlayerTeam) {
	p := d.people[team.PlayerId]
	if p == nil {
		return
	}
	if p.teams == nil {
		p.teams = make(map[uint]PlayerTeam)
	}
	if _, ok := p.teams[team.TeamId]; ok {
		return
	}
	p.teams[team.TeamId] = team
	if !p.day.IsZero() {
		k := clubDay{team.TeamId, p.day}
		d.clubs[k] = append(d.clubs[k], team.PlayerId)
	}
}

func searchErr(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("duplicate search: %w", err)
	}
	return nil
}

func nameKeys(words []string) []nameKey {
	if len(words) == 0 {
		return nil
	}
	if len(words) == 2 {
		slices.Sort(words)
	}
	keys := []nameKey{{form: strings.Join(words, " ")}}
	for i, word := range words {
		letter, size := utf8.DecodeRuneInString(word)
		if !unicode.IsLetter(letter) {
			continue
		}
		rest := word[size:]
		short := rest == "" || rest == "."
		if !short && !strings.ContainsFunc(rest, unicode.IsLetter) {
			continue
		}
		// В двух словах ставим инициал первым в обоих порядках. В остальных сохраняем его позицию.
		words[i] = word[:size]
		k := nameKey{form: strings.Join(words, " "), position: i + 1, short: short}
		if len(words) == 2 && i == 1 {
			k.form, k.position = words[1]+" "+words[0], 1
		}
		words[i] = word
		keys = append(keys, k)
	}
	return keys
}

func (d *DuplicateIndex) matches(ctx context.Context, p *profile) (map[uint]Match, error) {
	found := make(map[uint]Match)
	add := func(ids []uint, reason Match) error {
		for _, id := range ids {
			if err := searchErr(ctx); err != nil {
				return err
			}
			reason.PlayerPair = PlayerPair{p.row.Id, id}
			d.addMatch(found, reason)
		}
		return nil
	}
	for _, k := range p.keys {
		if k.position != 0 {
			k.short = !k.short
		}
		if err := add(d.names[k], Match{ByName: true}); err != nil {
			return nil, err
		}
	}
	if !p.day.IsZero() {
		if len(p.name) != 0 {
			if err := add(d.days[p.day], Match{ByTypo: true}); err != nil {
				return nil, err
			}
		}
		for id := range p.teams {
			if err := add(d.clubs[clubDay{id, p.day}], Match{ByTeam: true}); err != nil {
				return nil, err
			}
		}
	}
	return found, nil
}

func (d *DuplicateIndex) addMatch(found map[uint]Match, candidate Match) {
	first, second := candidate.PlayerId1, candidate.PlayerId2
	if second <= first || d.distinct[candidate.PlayerPair] {
		return
	}
	if candidate.ByTypo && !oneLetterApart(d.people[first].name, d.people[second].name) {
		return
	}
	previous := found[second]
	candidate.ByName = previous.ByName || candidate.ByName
	candidate.ByTypo = previous.ByTypo || candidate.ByTypo
	candidate.ByTeam = previous.ByTeam || candidate.ByTeam
	found[second] = candidate
}

func oneLetterApart(a, b []rune) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(a) == 0 || len(b)-len(a) > 1 {
		return false
	}
	i := 0
	for i < len(a) && a[i] == b[i] {
		i++
	}
	if i == len(b) || !unicode.IsLetter(b[i]) {
		return false
	}
	if len(a) == len(b) {
		return unicode.IsLetter(a[i]) && slices.Equal(a[i+1:], b[i+1:])
	}
	return slices.Equal(a[i:], b[i+1:])
}
