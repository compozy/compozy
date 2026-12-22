// SPDX-License-Identifier: FSL-1.1-MIT

package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/compozy/compozy/internal/cloud/plan"
	"github.com/compozy/compozy/internal/cloud/store/sqlcgen"
)

// ErrStoreRowOwned reports a store row write refused because another account owns the row
// or the write is older than the last RevenueCat sync.
var ErrStoreRowOwned = errors.New("store subscription belongs to another account or has a newer sync")

// LockStoreTransaction serializes claims of one store purchase across accounts.
// Callers take it after the account row lock.
func (q *Queries) LockStoreTransaction(ctx context.Context, key string) error {
	if !q.inTx {
		return errors.New("locking a store transaction requires a transaction")
	}
	return q.generated.LockStoreTransaction(ctx, key)
}

// StoreAccountState returns the account state, or ErrNotFound for an unknown account.
func (q *Queries) StoreAccountState(ctx context.Context, accountID string) (string, error) {
	return q.generated.StoreAccountState(ctx, accountID)
}

func (q *Queries) RevenueCatEventApplied(ctx context.Context, eventID string) (bool, error) {
	return q.generated.RevenueCatEventApplied(ctx, eventID)
}

// ApplyRevenueCatEvent records the receipt as applied. It returns false when another
// delivery of the same event applied it first.
func (q *Queries) ApplyRevenueCatEvent(
	ctx context.Context,
	eventID, accountRef, kind string,
	now time.Time,
) (bool, error) {
	count, err := q.generated.ApplyRevenueCatEvent(ctx, sqlcgen.ApplyRevenueCatEventParams{
		EventID: eventID, AccountRef: dbText(accountRef), Type: kind, AsOf: timestamp(now),
	})
	return count == 1, err
}

// StoreSubscriptionByTransaction finds a live row by the plain original transaction ID or an
// orphan tombstone by its hashed form. A live row sorts first.
func (q *Queries) StoreSubscriptionByTransaction(
	ctx context.Context, plain, hashed string,
) (plan.Subscription, bool, error) {
	rows, err := q.generated.StoreSubscriptionByTransaction(ctx, sqlcgen.StoreSubscriptionByTransactionParams{
		Plain: plain, Hashed: hashed,
	})
	if err != nil || len(rows) == 0 {
		return plan.Subscription{}, false, err
	}
	return planSubscription(rows[0]), true, nil
}

func (q *Queries) AccountStoreSubscriptions(ctx context.Context, accountID string) ([]plan.Subscription, error) {
	rows, err := q.generated.AccountStoreSubscriptions(ctx, accountID)
	if err != nil {
		return nil, err
	}
	result := make([]plan.Subscription, 0, len(rows))
	for _, row := range rows {
		result = append(result, planSubscription(row))
	}
	return result, nil
}

// SaveStoreSubscription upserts a store row for its account. It returns ErrStoreRowOwned when the
// row belongs to another account or when the stored sync is newer than s.RevenueCatSyncedAt.
func (q *Queries) SaveStoreSubscription(ctx context.Context, s plan.Subscription, now time.Time) error {
	count, err := q.generated.SaveStoreSubscription(ctx, sqlcgen.SaveStoreSubscriptionParams{
		ID: s.ID, AccountID: s.AccountID, Source: s.Source, Status: s.Status, Interval: dbText(s.Interval),
		CurrentPeriodEnd: timestamp(s.CurrentPeriodEnd), CancelAtPeriodEnd: s.CancelAtPeriodEnd,
		StoreProductID: dbText(s.StoreProductID), StoreOriginalTransactionID: dbText(s.StoreTransactionID),
		StoreEnvironment: dbText(s.StoreEnvironment), StoreStatus: dbText(s.StoreStatus),
		SyncedAt: timestamp(s.RevenueCatSyncedAt), AsOf: timestamp(now),
	})
	if err == nil && count != 1 {
		return ErrStoreRowOwned
	}
	return err
}

// KeyStoreSubscription records the original transaction ID of a live row that has none, so account
// deletion can leave a tombstone. The purchase state of the row does not change.
func (q *Queries) KeyStoreSubscription(ctx context.Context, id, accountID, key string, now time.Time) error {
	return q.generated.KeyStoreSubscription(ctx, sqlcgen.KeyStoreSubscriptionParams{
		TransactionID: key, AsOf: timestamp(now), ID: id, AccountID: accountID,
	})
}

// DeleteStoreTombstone removes an orphan tombstone after its purchase attaches to a live row.
func (q *Queries) DeleteStoreTombstone(ctx context.Context, hashed string) error {
	return q.generated.DeleteStoreTombstone(ctx, dbText(hashed))
}

// TombstoneStoreSubscriptions detaches every store row of a deleting account (Business Rule 14).
// Rows with no transaction ID cannot re-attach, so they are deleted.
func (q *Queries) TombstoneStoreSubscriptions(ctx context.Context, accountID string, now time.Time) (int, error) {
	if err := q.generated.DeleteUnkeyedStoreSubscriptions(ctx, accountID); err != nil {
		return 0, err
	}
	ids, err := q.generated.TombstoneStoreSubscriptions(ctx, sqlcgen.TombstoneStoreSubscriptionsParams{
		AccountID: accountID, AsOf: timestamp(now),
	})
	return len(ids), err
}

// OpenStorePurchaseIntent returns the expiry of an open store purchase intent (Business Rule 11).
func (q *Queries) OpenStorePurchaseIntent(
	ctx context.Context,
	accountID string,
	now time.Time,
) (time.Time, bool, error) {
	expires, err := q.generated.OpenStorePurchaseIntent(ctx, sqlcgen.OpenStorePurchaseIntentParams{
		AccountID: accountID, AsOf: timestamp(now),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	return expires.Time, err == nil, err
}

func (q *Queries) SaveStorePurchaseIntent(ctx context.Context, accountID string, now, expires time.Time) error {
	return q.generated.SaveStorePurchaseIntent(ctx, sqlcgen.SaveStorePurchaseIntentParams{
		AccountID: accountID, AsOf: timestamp(now), ExpiresAt: timestamp(expires),
	})
}

func (q *Queries) DeleteStorePurchaseIntent(ctx context.Context, accountID string) error {
	return q.generated.DeleteStorePurchaseIntent(ctx, accountID)
}

func (q *Queries) DeleteExpiredStorePurchaseIntent(ctx context.Context, accountID string, now time.Time) error {
	return q.generated.DeleteExpiredStorePurchaseIntent(ctx, sqlcgen.DeleteExpiredStorePurchaseIntentParams{
		AccountID: accountID, AsOf: timestamp(now),
	})
}

// StoreReconcileAccounts lists live accounts with a store row synced before cutoff, an entitling
// sandbox row whose blocked state disagrees with the sandbox rule, or a store purchase intent.
func (q *Queries) StoreReconcileAccounts(
	ctx context.Context, cutoff time.Time, sandboxEntitles bool,
) ([]string, error) {
	return q.generated.StoreReconcileAccounts(ctx, sqlcgen.StoreReconcileAccountsParams{
		Cutoff: timestamp(cutoff), SandboxEntitles: sandboxEntitles,
	})
}

// LapsedStoreAccounts lists live accounts with an entitling store row whose access end passed.
func (q *Queries) LapsedStoreAccounts(ctx context.Context, now time.Time) ([]string, error) {
	return q.generated.LapsedStoreAccounts(ctx, timestamp(now))
}

// ExpireLapsedStoreSubscriptions ends the account's store rows whose access end passed, without
// RevenueCat. It clears the sync time, so the next store reconcile fetches the account.
func (q *Queries) ExpireLapsedStoreSubscriptions(ctx context.Context, accountID string, now time.Time) error {
	return q.generated.ExpireLapsedStoreSubscriptions(ctx, sqlcgen.ExpireLapsedStoreSubscriptionsParams{
		AsOf: timestamp(now), AccountID: accountID,
	})
}

// BillingJob is one idempotent billing side effect (Business Rule 12).
type BillingJob struct {
	ID, AccountID, Kind, Key, State string
	Attempts                        int32
}

func billingJob(row sqlcgen.BillingJob) BillingJob {
	return BillingJob{
		ID: row.ID, AccountID: row.AccountID.String, Kind: row.Kind, Key: row.Key, State: row.State,
		Attempts: row.Attempts,
	}
}

// InsertBillingJob adds a job, or starts a skipped job with the same key again. It reports whether
// the job is due. A finished or running job with the same key stays as it is.
func (q *Queries) InsertBillingJob(ctx context.Context, job BillingJob, now time.Time) (bool, error) {
	count, err := q.generated.InsertBillingJob(ctx, sqlcgen.InsertBillingJobParams{
		ID: job.ID, AccountID: dbText(job.AccountID), Kind: job.Kind, Key: job.Key, AsOf: timestamp(now),
	})
	return count == 1, err
}

func (q *Queries) DueBillingJobs(ctx context.Context, now time.Time, limit int32) ([]BillingJob, error) {
	rows, err := q.generated.DueBillingJobs(ctx, sqlcgen.DueBillingJobsParams{AsOf: timestamp(now), MaxJobs: limit})
	if err != nil {
		return nil, err
	}
	result := make([]BillingJob, 0, len(rows))
	for _, row := range rows {
		result = append(result, billingJob(row))
	}
	return result, nil
}

// ClaimBillingJob leases a due job until lease. It returns false when another worker holds it.
func (q *Queries) ClaimBillingJob(ctx context.Context, id string, now, lease time.Time) (BillingJob, bool, error) {
	row, err := q.generated.ClaimBillingJob(ctx, sqlcgen.ClaimBillingJobParams{
		ID: id, AsOf: timestamp(now), Lease: timestamp(lease),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return BillingJob{}, false, nil
	}
	return billingJob(row), err == nil, err
}

// LockBillingJob locks a job row while it is still in state. It returns false when another worker
// moved the job. Callers take it after the Stripe subscription lock and the account row lock.
func (q *Queries) LockBillingJob(ctx context.Context, id, state string) (bool, error) {
	if !q.inTx {
		return false, errors.New("locking a billing job requires a transaction")
	}
	ids, err := q.generated.LockBillingJob(ctx, sqlcgen.LockBillingJobParams{ID: id, State: state})
	return len(ids) == 1, err
}

// AdvanceBillingJob moves a job from state to next. It returns false when another worker moved it.
func (q *Queries) AdvanceBillingJob(ctx context.Context, id, state, next string) (bool, error) {
	count, err := q.generated.AdvanceBillingJob(ctx, sqlcgen.AdvanceBillingJobParams{
		NextState: next, ID: id, State: state,
	})
	return count == 1, err
}

func (q *Queries) RetryBillingJob(ctx context.Context, id string, next time.Time, reason string) error {
	return q.generated.RetryBillingJob(ctx, sqlcgen.RetryBillingJobParams{
		ID: id, NextAttemptAt: timestamp(next), LastError: dbText(reason),
	})
}

// BillingMailContact returns the owner address and locale of a live account.
type BillingMailContact struct {
	Email, Locale, State string
}

func (q *Queries) BillingMailContact(ctx context.Context, accountID string) (BillingMailContact, error) {
	row, err := q.generated.BillingMailContact(ctx, accountID)
	return BillingMailContact{Email: row.Email, Locale: row.Locale.String, State: row.State}, err
}
