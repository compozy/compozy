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
	subscription, validID := strings.CutPrefix(id, "csub_")
	admin, validActor := strings.CutPrefix(event.Actor, "admin:")
	if err != nil || !validID || strings.TrimSpace(subscription) == "" || !validActor ||
		strings.TrimSpace(admin) == "" {
		// Older archives can lack grant details. Retain the receipt without granting access.
		return false, q.AppendSecurityEvent(ctx, SecurityEvent{
			AccountID: account.ID, Type: "cloud_restore_grant_skipped", Actor: systemActor, At: now,
			Details: map[string]any{"event_id": event.ID},
		})
	}
	if !end.After(now) {
		return false, nil
	}
	if err := q.InsertComplimentaryGrant(ctx, id, account.ID, event.Actor, event.At, end); err != nil {
		return false, err
	}
	return true, q.ApplyAccountPlan(ctx, account.ID, plan.Pro, now, true)
}
