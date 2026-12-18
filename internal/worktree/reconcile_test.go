package worktree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
)

type failedRemovalReservation struct{ err error }

func (r failedRemovalReservation) EnterShared(context.Context, string) (func(), error) {
	return nil, fmt.Errorf("reserve worktree: %w", r.err)
}

func TestRecoverRemovalReservation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		err  error
		want error
	}{
		{"Should defer only the unreadable checkout", os.ErrPermission, nil},
		{"Should propagate cancellation", context.Canceled, context.Canceled},
		{"Should propagate a deadline", context.DeadlineExceeded, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newRemovalTestFixture(t)
			fenced, err := f.store.FenceRemoval(t.Context(), f.workspace.ID, f.item.ID, true, f.item.UpdatedAt)
			if err != nil || !fenced {
				t.Fatalf("removal fence = %t, %v", fenced, err)
			}
			WithCheckoutReservations(failedRemovalReservation{tc.err})(f.service)
			if err := f.service.RecoverCreations(t.Context()); !errors.Is(err, tc.want) {
				t.Fatalf("recovery error = %v, want %v", err, tc.want)
			}
			item := f.mustItem(t)
			if item.State != StateRemoving || !item.RemovalKeepsBranch || f.removeCalls.Load() != 0 {
				t.Fatalf("reservation failure changed the removal fence: %+v", item)
			}
			if _, err := os.Stat(item.Path); err != nil {
				t.Fatalf("reservation failure changed the checkout: %v", err)
			}
			if tc.want == nil {
				WithCheckoutReservations(nil)(f.service)
				if err := f.service.RecoverCreations(t.Context()); err != nil || f.mustItem(t).State != StateRemoved {
					t.Fatalf("removal did not resume after the reservation failure: %v", err)
				}
			}
		})
	}
}
