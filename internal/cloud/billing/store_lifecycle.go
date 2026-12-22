// SPDX-License-Identifier: FSL-1.1-MIT

package billing

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/cloud/store"
)

const (
	// StoreReconcileInterval is how often the store reconcile runs. Each run fetches only the
	// accounts whose store rows are older than storeSyncMaxAge, so each account syncs daily.
	StoreReconcileInterval = time.Hour
	storeSyncMaxAge        = 24 * time.Hour
	// StoreLapseInterval is how often ended store periods take the account to its new plan.
	StoreLapseInterval = time.Minute
)

// ReconcileStore fetches the RevenueCat subscriber of every live account with a stale store row,
// an open purchase intent, or a sandbox row that disagrees with the sandbox rule (Business Rule
// 10, Decision D3). A failed fetch leaves the account for the next run.
func (s *Service) ReconcileStore(ctx context.Context) error {
	if s.cfg.RevenueCat == nil {
		return nil
	}
	ids, err := s.db.StoreReconcileAccounts(ctx, s.cfg.Now().Add(-storeSyncMaxAge), s.sandboxEntitles())
	if err != nil {
		return err
	}
	var failures []error
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		subscriber, err := s.fetchSubscriber(ctx, id)
		if err == nil {
			err = s.reconcileStoreAccount(ctx, id, subscriber)
		}
		if err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

// ReconcileStoreLapses ends Pro at once for accounts whose store period ended with no renewal
// (Business Rule 9). It fetches the subscriber first, because a late renewal keeps Pro. When
// RevenueCat does not answer for an account, the stored period end of that account decides, and the
// next store reconcile fetches it again.
func (s *Service) ReconcileStoreLapses(ctx context.Context) error {
	ids, err := s.db.LapsedStoreAccounts(ctx, s.cfg.Now())
	if err != nil {
		return err
	}
	var failures []error
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		if err := s.reconcileLapsedAccount(ctx, id); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

// reconcileLapsedAccount decides from the fetch of one account only. A failed fetch of another
// account says nothing about a late renewal of this one.
func (s *Service) reconcileLapsedAccount(ctx context.Context, accountID string) error {
	if s.cfg.RevenueCat == nil {
		return s.expireLapsedStoreAccount(ctx, accountID)
	}
	subscriber, err := s.fetchSubscriber(ctx, accountID)
	if err != nil {
		return s.expireLapsedStoreAccount(ctx, accountID)
	}
	return s.reconcileStoreAccount(ctx, accountID, subscriber)
}

func (s *Service) reconcileStoreAccount(ctx context.Context, accountID string, subscriber Subscriber) error {
	return s.liveStoreTransaction(ctx, accountID, func(q *store.Queries) error {
		return s.applySubscriberLocked(ctx, q, accountID, subscriber, storeHint{})
	})
}

func (s *Service) expireLapsedStoreAccount(ctx context.Context, accountID string) error {
	return s.liveStoreTransaction(ctx, accountID, func(q *store.Queries) error {
		before, err := q.Subscriptions(ctx, accountID)
		if err != nil {
			return err
		}
		if err := q.ExpireLapsedStoreSubscriptions(ctx, accountID, s.cfg.Now()); err != nil {
			return err
		}
		return s.reconcileLocked(ctx, q, accountID, before)
	})
}

// liveStoreTransaction runs run with the account row locked. It does nothing for an account that
// is gone or is being deleted: the deletion job owns that account's rows.
func (s *Service) liveStoreTransaction(
	ctx context.Context, accountID string, run func(*store.Queries) error,
) error {
	return s.db.Transaction(ctx, func(q *store.Queries) error {
		live, err := lockLiveAccount(ctx, q, accountID)
		if err != nil || !live {
			return err
		}
		return run(q)
	})
}

// lockLiveAccount locks the account row and reports whether the account still exists and is not
// being deleted.
func lockLiveAccount(ctx context.Context, q *store.Queries, accountID string) (bool, error) {
	err := q.LockPlanAccount(ctx, accountID)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	state, err := q.StoreAccountState(ctx, accountID)
	return err == nil && liveAccountState(state), err
}

func liveAccountState(state string) bool {
	return state == "active" || state == "suspended"
}

// CleanupStoreForDeletion is the store part of the account deletion job (control.StoreCleanup).
// It deletes the RevenueCat subscriber, so a restore from a new account is not held by the deleted
// App User ID. It turns the account's store rows into orphan tombstones and removes the open
// purchase intent (Business Rule 14, Decision D5). A retry after a failure is safe.
func (s *Service) CleanupStoreForDeletion(ctx context.Context, accountID string) error {
	if err := s.deleteStoreSubscriber(ctx, accountID); err != nil {
		return err
	}
	return s.db.Transaction(ctx, func(q *store.Queries) error {
		if err := q.LockPlanAccount(ctx, accountID); err != nil {
			return err
		}
		count, err := q.TombstoneStoreSubscriptions(ctx, accountID, s.cfg.Now())
		if err != nil {
			return err
		}
		if count > 0 {
			s.cfg.Logger.InfoContext(ctx, "store.subscription_tombstoned", "account_id", accountID, "rows", count)
		}
		return q.DeleteStorePurchaseIntent(ctx, accountID)
	})
}

func (s *Service) deleteStoreSubscriber(ctx context.Context, accountID string) error {
	if s.cfg.RevenueCat != nil {
		work, cancel := context.WithTimeout(ctx, revenueCatTimeout)
		defer cancel()
		return s.cfg.RevenueCat.deleteSubscriber(work, accountID)
	}
	rows, err := s.db.AccountStoreSubscriptions(ctx, accountID)
	if err != nil {
		return err
	}
	if len(rows) > 0 {
		// The subscriber exists but this replica has no RevenueCat key. The deletion job retries.
		return ErrUnavailable
	}
	return nil
}
