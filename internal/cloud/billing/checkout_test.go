// SPDX-License-Identifier: FSL-1.1-MIT

package billing

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestPurchaseClaim(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		claim func(context.Context) (bool, error)
	}{
		{"between transactions", func(context.Context) (bool, error) { return false, nil }},
		{"during a transaction", func(ctx context.Context) (bool, error) {
			<-ctx.Done()
			return false, ctx.Err()
		}},
	} {
		t.Run("Should report unavailability if the claim expires "+tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				err := waitForPurchase(t.Context(), tc.claim)
				if !errors.Is(err, ErrUnavailable) || time.Since(start) != 25*time.Second {
					t.Fatalf("purchase claim after %s: %v", time.Since(start), err)
				}
			})
		})
	}
	t.Run("Should preserve the caller's earlier deadline", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			err := waitForPurchase(ctx, func(context.Context) (bool, error) { return false, nil })
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("caller deadline = %v", err)
			}
		})
	})
	t.Run("Should keep a transaction refusal distinct from a timeout", func(t *testing.T) {
		t.Parallel()
		err := waitForPurchase(t.Context(), func(context.Context) (bool, error) { return true, ErrAlreadyPro })
		if !errors.Is(err, ErrAlreadyPro) {
			t.Fatalf("purchase refusal = %v", err)
		}
	})
}
