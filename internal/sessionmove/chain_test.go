package sessionmove

import (
	"context"
	"strconv"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
)

// UT-044. The controller stops at a repeated endpoint or eight verified forwards.
func TestFollowMoveChain(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		next []int
		hops int
		last bool
	}{
		{"Should stop at the live copy", []int{1, 2, -1}, 2, false},
		{"Should stop before revisiting a session", []int{1, 0}, 1, true},
		{"Should report the last verified location at the limit", []int{1, 2, 3, 4, 5, 6, 7, 8, 9, -1}, 8, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			calls := 0
			location := func(i int) contract.ComputerMoveParty {
				return contract.ComputerMoveParty{ComputerID: strconv.Itoa(i % 3), SessionID: strconv.Itoa(i)}
			}
			result, err := followMoveChain(
				t.Context(),
				location(0),
				func(_ context.Context, at contract.ComputerMoveParty) (ChainLocation, error) {
					index, err := strconv.Atoi(at.SessionID)
					if err != nil {
						return ChainLocation{}, err
					}
					calls++
					if next := tc.next[index]; next >= 0 {
						pointer := location(next)
						return ChainLocation{Next: &pointer}, nil
					}
					return ChainLocation{}, nil
				},
			)
			if err != nil || result.Hops != tc.hops || result.LastSeen != tc.last ||
				result.Location != location(tc.hops) ||
				calls != tc.hops+1 {
				t.Fatalf(
					"resolved %+v in %d reads (%v), want hop %d and last seen %t",
					result,
					calls,
					err,
					tc.hops,
					tc.last,
				)
			}
		})
	}
}
