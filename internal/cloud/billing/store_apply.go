// SPDX-License-Identifier: FSL-1.1-MIT

package billing

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/cloud/observe"
	"github.com/compozy/compozy/internal/cloud/plan"
	"github.com/compozy/compozy/internal/cloud/store"
)

// storeHint is the purchase identity a RevenueCat webhook event reports. Store-sync and the
// reconcile runs have none.
type storeHint struct {
	Source, TransactionID, Environment string
	ExpiresAt                          time.Time
}

func (h storeHint) names(row plan.Subscription) bool {
	return h.TransactionID != "" && h.Source == row.Source &&
		(h.Environment == "" || h.Environment == row.StoreEnvironment)
}

// outdatedFor reports a late event of an older purchase. It must not replace the key of the current one.
func (h storeHint) outdatedFor(row plan.Subscription) bool {
	return row.StoreTransactionID != "" && h.ExpiresAt.Before(row.CurrentPeriodEnd)
}

// ApplySubscriber writes the store rows of one RevenueCat subscriber for a live account. The
// account keeps one row per store. The caller holds the account row lock and calls
// reconcileLocked afterwards.
func (s *Service) ApplySubscriber(
	ctx context.Context, q *store.Queries, accountID string, sub Subscriber, hint storeHint,
) error {
	existing, err := q.AccountStoreSubscriptions(ctx, accountID)
	if err != nil {
		return err
	}
	rows := storeRows(sub, s.sandboxEntitles(), s.cfg.Now())
	if err := lockStorePurchases(ctx, q, rows, hint); err != nil {
		return err
	}
	seen := make(map[string]bool, len(existing))
	for _, listed := range rows {
		old, key, claimed, err := s.claimStoreRow(ctx, q, accountID, listed, hint, existing)
		if err != nil {
			return err
		}
		if !claimed {
			// Invariant 16: a store row stays with the live account that bought it.
			s.cfg.Logger.WarnContext(ctx, "store.subscription_owned_elsewhere",
				"account_id", accountID, "source", listed.Source)
			continue
		}
		row := listed.Subscription
		row.ID, row.AccountID, row.StoreTransactionID = old.ID, accountID, key
		if err := s.saveStoreRow(ctx, q, old, row); err != nil {
			return err
		}
		seen[row.ID] = true
	}
	return s.expireUnlistedStoreRows(ctx, q, existing, seen, sub)
}

// lockStorePurchases serializes claims of the same purchase. Sorted order avoids deadlocks.
func lockStorePurchases(ctx context.Context, q *store.Queries, rows []subscriberRow, hint storeHint) error {
	var keys []string
	if hint.TransactionID != "" {
		keys = append(keys, hint.TransactionID)
	}
	for _, row := range rows {
		keys = append(keys, row.TransactionIDs...)
	}
	slices.Sort(keys)
	for _, key := range slices.Compact(keys) {
		if err := q.LockStoreTransaction(ctx, key); err != nil {
			return err
		}
	}
	return nil
}

// claimStoreRow finds the row that a listed purchase updates and the original transaction ID to
// save. The webhook ID wins over the one the subscriber shows, and an empty key keeps the stored
// one. The ID the subscriber shows replaces a stored one only for a new purchase. A purchase of a
// deleted account re-attaches its orphan tombstone (Decision D5). It returns false when another live
// account owns the purchase.
func (s *Service) claimStoreRow(
	ctx context.Context, q *store.Queries, accountID string, listed subscriberRow, hint storeHint,
	existing []plan.Subscription,
) (old plan.Subscription, key string, claimed bool, err error) {
	var own plan.Subscription
	for _, row := range existing {
		if row.Source == listed.Source {
			own = row
			break
		}
	}
	lookup := listed.TransactionIDs
	var hinted string
	if hint.names(listed.Subscription) {
		hinted = hint.TransactionID
		lookup = append([]string{hinted}, lookup...)
	}
	for _, id := range lookup {
		found, ok, err := q.StoreSubscriptionByTransaction(ctx, id, hashTransaction(id))
		if err != nil {
			return plan.Subscription{}, "", false, err
		}
		switch {
		case !ok:
			continue
		case found.AccountID == accountID:
			if id != hinted && !hint.outdatedFor(found) {
				// No row has the webhook ID, so it replaces the ID that a sync derived before.
				return found, hinted, true, nil
			}
			return found, "", true, nil
		case found.AccountID != "":
			return plan.Subscription{}, "", false, nil
		}
		s.cfg.Logger.InfoContext(ctx, "store.subscription_reattached", "account_id", accountID, "source", listed.Source)
		if own.ID == "" {
			return found, id, true, nil
		}
		// The account already has a row for this store, for example from a sync before the webhook.
		return own, id, true, q.DeleteStoreTombstone(ctx, hashTransaction(id))
	}
	if own.ID == "" {
		return plan.Subscription{ID: newStoreRowID(s.cfg.Now().UnixMilli())},
			cmp.Or(hinted, listed.OriginalID), true, nil
	}
	if hint.outdatedFor(own) {
		hinted = ""
	}
	if hinted == "" && (own.StoreTransactionID == "" || listed.startedAfter(own)) {
		return own, listed.OriginalID, true, nil
	}
	return own, hinted, true, nil
}

// newStoreRowID sorts by creation time, so the older store row shows first (Business Rule 13).
func newStoreRowID(unixMilli int64) string {
	return fmt.Sprintf("ssub_%013x_%s", unixMilli, strings.ToLower(rand.Text()[:12]))
}

func (s *Service) saveStoreRow(ctx context.Context, q *store.Queries, old, row plan.Subscription) error {
	err := q.SaveStoreSubscription(ctx, row, s.cfg.Now())
	if errors.Is(err, store.ErrStoreRowOwned) {
		// An older RevenueCat response lost a race with a newer sync. The newer state stays, and a
		// row with no transaction ID still takes the one this event reports.
		if row.StoreTransactionID == "" {
			return nil
		}
		return q.KeyStoreSubscription(ctx, row.ID, row.AccountID, row.StoreTransactionID, s.cfg.Now())
	}
	if err != nil {
		return err
	}
	if old.StoreStatus != row.StoreStatus || old.Status != row.Status || old.AccountID != row.AccountID {
		s.cfg.Logger.InfoContext(ctx, "store.subscription_changed", "account_id", row.AccountID,
			"source", row.Source, "store_status", row.StoreStatus, "environment", row.StoreEnvironment)
	}
	if row.StoreEnvironment == plan.StoreSandbox && row.Entitled("", "", s.cfg.Now()) &&
		(old.AccountID != row.AccountID || !old.Entitled("", "", s.cfg.Now())) {
		// Decision D3: log and count every sandbox entitlement.
		s.cfg.Metrics.Count("store_sandbox_entitlements_total", observe.Labels{"source": row.Source})
		s.cfg.Logger.InfoContext(ctx, "store.sandbox_entitled", "account_id", row.AccountID, "source", row.Source)
	}
	return nil
}

// expireUnlistedStoreRows ends rows the subscriber no longer lists, for example after RevenueCat
// moved the purchase to another App User ID.
func (s *Service) expireUnlistedStoreRows(
	ctx context.Context, q *store.Queries, existing []plan.Subscription, seen map[string]bool, sub Subscriber,
) error {
	for _, old := range existing {
		if seen[old.ID] || old.StoreStatus == plan.StoreExpired || old.StoreStatus == plan.StoreRefunded {
			continue
		}
		row := old
		row.Status, row.StoreStatus, row.CancelAtPeriodEnd = plan.StoreExpired, plan.StoreExpired, false
		row.RevenueCatSyncedAt = sub.syncedAt()
		if err := s.saveStoreRow(ctx, q, old, row); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) sandboxEntitles() bool {
	return s.cfg.RevenueCat != nil && s.cfg.RevenueCat.config.SandboxEntitles
}
