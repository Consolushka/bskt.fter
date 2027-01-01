package players

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDistinctPairs проверяет порядок ID и сохранение времени решения при смене участника пары.
func TestDistinctPairs(t *testing.T) {
	for _, ids := range [][2]uint{{1, 1}, {0, 5}, {2, 0}, {1, 1 << 31}} {
		_, err := NewDistinctPair(ids[0], ids[1])
		require.Error(t, err)
	}
	mark, err := NewDistinctPair(42, 17)
	require.NoError(t, err)
	assert.Equal(t, DistinctPlayerModel{PlayerId1: 17, PlayerId2: 42}, mark)
	mark.CreatedAt = time.Now()
	for _, tc := range [][4]uint{{17, 73, 42, 73}, {42, 10, 10, 17}, {17, 30, 30, 42}, {42, 30, 17, 30}} {
		plan := NewMergePlan(PlayerModel{Id: tc[1]}, PlayerModel{Id: tc[0]}, nil, []DistinctPlayerModel{mark})
		assert.Equal(t, []MarkTransfer{{Before: mark, After: DistinctPlayerModel{PlayerId1: tc[2], PlayerId2: tc[3], CreatedAt: mark.CreatedAt}}}, plan.Marks)
	}
}

// TestMergeDates проверяет допустимые даты при первом и повторном слияниях.
func TestMergeDates(t *testing.T) {
	a := time.Date(2000, 5, 10, 0, 0, 0, 0, time.UTC)
	b, c := a.AddDate(0, 0, 1), a.AddDate(0, 0, 2)
	var unknown time.Time
	for _, tc := range []struct {
		name           string
		from, keep     time.Time
		old, next      *time.Time
		loss, conflict bool
	}{
		{"A→B", a, b, nil, &a, false, false},
		{"A→B→A", b, a, &a, &b, false, false},
		{"A→B→B", b, b, &a, &a, false, false},
		{"A→B→C", b, c, &a, nil, false, true},
		{"A→A", a, a, nil, nil, false, false},
		{"same day", a.Add(time.Hour), b, &a, &a, false, false},
		{"known source", unknown, b, &b, nil, false, false},
		{"unknown source", unknown, b, nil, nil, false, false},
		{"unknown dates", unknown, unknown, nil, nil, false, false},
		{"lost birthday", b, unknown, nil, nil, true, false},
		{"lost exception", unknown, unknown, &a, nil, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			link := PlayerExternalIdModel{PlayerId: 17, Scope: "INFOBASKET:reg", ExternalId: "123", ConfirmedSourceBirthDate: tc.old}
			plan := NewMergePlan(PlayerModel{Id: 42, BirthDate: tc.keep}, PlayerModel{Id: 17, BirthDate: tc.from}, []PlayerExternalIdModel{link}, nil)
			assert.Equal(t, tc.loss, plan.DateLoss)
			assert.Equal(t, []LinkTransfer{{PlayerExternalIdModel: link, NextDate: tc.next, Conflict: tc.conflict}}, plan.Links)
			confirm := SourceDateConfirmation{"INFOBASKET:reg", "123", a}
			if tc.next == nil && !tc.loss && !tc.conflict {
				require.NoError(t, plan.Check(nil))
			} else {
				require.Error(t, plan.Check(nil))
			}
			if tc.loss {
				require.ErrorContains(t, plan.Check([]SourceDateConfirmation{confirm}), "будет потеряна дата рождения")
			} else if tc.next != nil {
				confirm.Date = *tc.next
				require.NoError(t, plan.Check([]SourceDateConfirmation{confirm}))
			} else {
				require.Error(t, plan.Check([]SourceDateConfirmation{confirm}))
			}
			require.Error(t, plan.Check([]SourceDateConfirmation{confirm, confirm}))
		})
	}
}
