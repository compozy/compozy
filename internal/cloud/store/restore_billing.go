// SPDX-License-Identifier: FSL-1.1-MIT

package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/cloud/plan"
)

type MissingRestoreAccount struct {
	AccountID, Source, SubscriptionID string
}

type RestoreBillingAccount struct {
	ID, State      string
	StoreCandidate bool
}

// RestoreBillingAccounts includes mobile devices even when a later store purchase was absent from the backup.
func (s *Store) RestoreBillingAccounts(ctx context.Context) ([]RestoreBillingAccount, error) {
	rows, err := s.generated.RestoreBillingAccounts(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]RestoreBillingAccount, len(rows))
	for i, row := range rows {
		result[i] = RestoreBillingAccount{ID: row.ID, State: row.State, StoreCandidate: row.StoreCandidate}
	}
	return result, nil
}

func (q *Queries) restoreComplimentaryGrant(ctx context.Context, event ArchivedEvent, now time.Time) (bool, error) {
	account, err := q.LockAuthAccount(ctx, event.AccountID)
	if errors.Is(err, ErrAuthNotFound) || (err == nil && account.State == accountStateDeleting) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	id := restoredDetail[string](event, "subscription_id")
	end, err := time.Parse(time.RFC3339Nano, restoredDetail[string](event, "ends_at"))
	if err != nil || !strings.HasPrefix(id, "csub_") || !strings.HasPrefix(event.Actor, "admin:") {
		return false, errors.New("invalid archived complimentary grant")
	}
	if !end.After(now) {
		return false, nil
	}
	if err := q.InsertComplimentaryGrant(ctx, id, account.ID, event.Actor, event.At, end); err != nil {
		return false, err
	}
	return true, q.ApplyAccountPlan(ctx, account.ID, plan.Pro, now, true)
}
