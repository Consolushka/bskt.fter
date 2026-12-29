package players

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestDuplicateNames проверяет порядок слов, сокращения, границы опечаток и календарную дату.
func TestDuplicateNames(t *testing.T) {
	day := time.Date(2000, 5, 6, 0, 0, 0, 0, time.UTC)
	local := time.Date(2000, 5, 6, 0, 30, 0, 0, time.FixedZone("MSK", 3*3600))
	unknown := time.Time{}.Add(12 * time.Hour)
	next := day.AddDate(1, 0, 0)
	for _, tc := range []struct {
		a, b         string
		dateA, dateB time.Time
		name, typo   bool
	}{
		{"  JOHN\t\n Doe ", "Doe John", day, next, true, false},
		{"J. Beringer", "Beringer Joan", unknown, unknown, true, false},
		{"Иванов И.", "Иван Иванов", day, unknown, true, false},
		{"Семён Петров", "Петров С", day, next, true, false},
		{"G. Payton II", "Gary Payton II", next, day, true, false},
		{"G. Payton II", "Gary Payton", day, day, false, false},
		{"Gary Payton II", "Payton Gary II", day, next, false, false},
		{"Иванов И. Петрович", "Иванов Иван Петрович", day, next, true, false},
		{"Иванов И.", "И. Иванов", day, day, true, false},
		{"А. Б.", "Анна Белая", day, day, false, false},
		{"Joan Beringer", "John Beringer", day, next, false, false},
		{"Joan Beringer", "Joan Berringer", day, local, false, true},
		{"МАРИЯ", "Марья", local, day, false, true},
		{"Мария", "Марья", unknown, unknown, false, false},
		{"Лев", "Ле", day, local, false, true},
		{"Ива", "Нива", day, day, false, true},
		{"Анна", "Ана", day, day, false, true},
		{"Анна", "Ира", day, day, false, false},
		{"Иванов И", "Иванов Ил", day, local, true, true},
		{"Олег Петров", "Петров Олеш", day, day, false, false},
		{"Анна-Мария", "Анна Мария", day, day, false, false},
		{"O'Neil", "ONeil", day, day, false, false},
		{"A B", "AB", day, day, false, false},
		{"Маша", "Маш1", day, day, false, false},
		{" ", "", day, day, false, false},
		{"", "Я", day, day, false, false},
	} {
		t.Run(tc.a+" / "+tc.b, func(t *testing.T) {
			rows := []PlayerModel{{Id: 42, FullName: tc.b, BirthDate: tc.dateB}, {Id: 17, FullName: tc.a, BirthDate: tc.dateA}}
			idx, err := NewDuplicateIndex(t.Context(), rows, nil, nil)
			require.NoError(t, err)
			got := duplicates(t, idx)
			if !tc.name && !tc.typo {
				require.Empty(t, got)
				return
			}
			require.Equal(t, []Duplicate{{
				Match: Match{PlayerPair: PlayerPair{17, 42}, ByName: tc.name, ByTypo: tc.typo},
				First: rows[1], Second: rows[0],
			}}, got)
		})
	}
}

// TestDuplicateTeams проверяет всю историю команд и объединение оснований независимо от порядка строк.
func TestDuplicateTeams(t *testing.T) {
	day := time.Date(1999, 6, 2, 0, 0, 0, 0, time.UTC)
	unknown := time.Time{}.Add(8 * time.Hour)
	rows := []PlayerModel{
		{Id: 1, FullName: "Иван Петров", BirthDate: day},
		{Id: 2, FullName: "Ivan Petrov", BirthDate: day},
		{Id: 3, FullName: "Иван Петров", BirthDate: unknown},
		{Id: 4, FullName: "Ivan Petrov", BirthDate: unknown},
		{Id: 5, FullName: " ", BirthDate: day},
		{Id: 6, FullName: "Я Ли", BirthDate: day},
		{Id: 7, FullName: "Ян Ли", BirthDate: day},
		{Id: 8, FullName: "Лукин Владислав", BirthDate: day},
		{Id: 9, FullName: "Лукин Владислав", BirthDate: day.AddDate(1, 0, 0)},
	}
	teams := []PlayerTeam{
		{1, 7, "Север"}, {2, 7, "Север"}, {2, 7, "Север"}, {99, 7, "Север"},
		{1, 4, "Юг"}, {2, 4, "Юг"}, {3, 7, "Север"}, {4, 7, "Север"},
		{5, 1, "Юг"}, {6, 1, "Юг"}, {7, 1, "Юг"},
	}
	want := []Match{
		{PlayerPair: PlayerPair{1, 2}, ByTeam: true},
		{PlayerPair: PlayerPair{1, 3}, ByName: true},
		{PlayerPair: PlayerPair{2, 4}, ByName: true},
		{PlayerPair: PlayerPair{5, 6}, ByTeam: true},
		{PlayerPair: PlayerPair{5, 7}, ByTeam: true},
		{PlayerPair: PlayerPair{6, 7}, ByName: true, ByTypo: true, ByTeam: true},
		{PlayerPair: PlayerPair{8, 9}, ByName: true},
	}
	idx, err := NewDuplicateIndex(t.Context(), rows, nil, teams)
	require.NoError(t, err)
	got := duplicates(t, idx)
	require.Len(t, got, len(want))
	for i, m := range want {
		require.Equal(t, m, got[i].Match)
	}
	require.Equal(t, []PlayerTeam{{1, 4, "Юг"}, {1, 7, "Север"}}, got[0].CommonTeams)
	require.Equal(t, []PlayerTeam{{1, 7, "Север"}}, got[1].CommonTeams)
	require.Equal(t, got, duplicates(t, idx))
	slices.Reverse(rows)
	slices.Reverse(teams)
	reversed, err := NewDuplicateIndex(t.Context(), rows, nil, teams)
	require.NoError(t, err)
	require.Equal(t, got, duplicates(t, reversed))
}

// TestDuplicateExclusions проверяет, что отметка скрывает только одну пару, включая все её основания.
func TestDuplicateExclusions(t *testing.T) {
	day := time.Date(1980, 10, 4, 0, 0, 0, 0, time.UTC)
	rows := []PlayerModel{{Id: 17, FullName: "Я Ли", BirthDate: day}, {Id: 42, FullName: "Ян Ли", BirthDate: day}, {Id: 73, FullName: "Ян Ли"}}
	idx, err := NewDuplicateIndex(t.Context(), rows, []PlayerPair{{17, 42}}, []PlayerTeam{{17, 8, "Клуб"}, {42, 8, "Клуб"}})
	require.NoError(t, err)
	got := duplicates(t, idx)
	require.Len(t, got, 2)
	require.Equal(t, PlayerPair{17, 73}, got[0].PlayerPair)
	require.Equal(t, PlayerPair{42, 73}, got[1].PlayerPair)
}

// TestDuplicateCancellation проверяет прерывание обхода внутри группы и отмену до начала поиска.
func TestDuplicateCancellation(t *testing.T) {
	rows := make([]PlayerModel, 600)
	for i := range rows {
		rows[i] = PlayerModel{Id: uint(i + 1), FullName: "Иван Петров"}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	idx, err := NewDuplicateIndex(ctx, rows, nil, nil)
	require.NoError(t, err)
	n := 0
	err = idx.Walk(ctx, func(Match) error {
		n++
		cancel()
		return nil
	})
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, 1, n)
	_, err = NewDuplicateIndex(ctx, rows, nil, nil)
	require.ErrorIs(t, err, context.Canceled)
}

func duplicates(t *testing.T, idx *DuplicateIndex) []Duplicate {
	t.Helper()
	var got []Duplicate
	err := idx.Walk(t.Context(), func(m Match) error {
		got = append(got, idx.Details(m, nil))
		return nil
	})
	require.NoError(t, err)
	return got
}
