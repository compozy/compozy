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

func planSubscription(s sqlcgen.Subscription) plan.Subscription {
	return plan.Subscription{
		ID: s.ID, AccountID: s.AccountID.String, Source: s.Source, Status: s.Status, PriceID: s.PriceID.String,
		Interval: s.Interval.String, CustomerID: s.StripeCustomerID.String,
		CurrentPeriodEnd: s.CurrentPeriodEnd.Time, CancelAtPeriodEnd: s.CancelAtPeriodEnd,
		LastPaymentAt: s.LastPaymentAt.Time, EndsAt: s.EndsAt.Time,
		LastInvoiceID: s.LastInvoiceID.String, RefundablePayment: s.RefundablePayment,
		StoreProductID: s.StoreProductID.String, StoreTransactionID: s.StoreOriginalTransactionID.String,
		StoreEnvironment: s.StoreEnvironment.String, StoreStatus: s.StoreStatus.String,
		RevenueCatSyncedAt: s.RevenuecatSyncedAt.Time,
	}
}

func (q *Queries) LockStripeSubscription(ctx context.Context, id string) error {
	if !q.inTx {
		return errors.New("locking a Stripe subscription requires a transaction")
	}
	return q.generated.LockStripeSubscription(ctx, id)
}

func (q *Queries) InsertStripeEvent(ctx context.Context, id, kind string, now time.Time) (bool, error) {
	count, err := q.generated.InsertStripeEvent(ctx, sqlcgen.InsertStripeEventParams{
		EventID: id, Type: kind, ReceivedAt: timestamp(now),
	})
	return count == 1, err
}

// StripeEventRecorded lets a repeated event stop before it costs a Stripe request.
func (q *Queries) StripeEventRecorded(ctx context.Context, id string) (bool, error) {
	return q.generated.StripeEventRecorded(ctx, id)
}

func (q *Queries) MarkStripeEventProcessed(ctx context.Context, id string, now time.Time) error {
	return q.generated.MarkStripeEventProcessed(ctx, sqlcgen.MarkStripeEventProcessedParams{
		EventID: id, ProcessedAt: timestamp(now),
	})
}

func (q *Queries) BillingSubscription(ctx context.Context, id string) (plan.Subscription, error) {
	row, err := q.generated.BillingSubscription(ctx, id)
	return planSubscription(row), err
}

// BillingSubscriptionVersion also returns the time of the last change, so a caller that read the row without
// a lock can find a later change.
func (q *Queries) BillingSubscriptionVersion(
	ctx context.Context, id string,
) (plan.Subscription, time.Time, error) {
	row, err := q.generated.BillingSubscription(ctx, id)
	return planSubscription(row), row.UpdatedAt.Time, err
}

func (q *Queries) SaveStripeSubscription(ctx context.Context, s plan.Subscription, now time.Time) error {
	count, err := q.generated.SaveStripeSubscription(ctx, sqlcgen.SaveStripeSubscriptionParams{
		ID: s.ID, AccountID: s.AccountID, StripeCustomerID: dbText(s.CustomerID),
		Status: s.Status, PriceID: dbText(s.PriceID), Interval: dbText(s.Interval),
		CurrentPeriodEnd: timestamp(s.CurrentPeriodEnd), CancelAtPeriodEnd: s.CancelAtPeriodEnd,
		LastPaymentAt: timestamp(s.LastPaymentAt), EndsAt: timestamp(s.EndsAt),
		LastInvoiceID: dbText(s.LastInvoiceID), RefundablePayment: s.RefundablePayment, AsOf: timestamp(now),
	})
	if err == nil && count != 1 {
		return errors.New("stripe subscription already belongs to another entitlement")
	}
	return err
}

func (q *Queries) BillingStripeSubscriptionIDs(ctx context.Context, cutoff time.Time) ([]string, error) {
	return q.generated.BillingStripeSubscriptionIDs(ctx, timestamp(cutoff))
}

func (q *Queries) BillingStripeSubscriptionStale(ctx context.Context, id string, cutoff time.Time) (bool, error) {
	return q.generated.BillingStripeSubscriptionStale(ctx, sqlcgen.BillingStripeSubscriptionStaleParams{
		ID: id, Cutoff: timestamp(cutoff),
	})
}

func (q *Queries) ExpiredComplimentaryAccounts(ctx context.Context, now time.Time) ([]string, error) {
	return q.generated.ExpiredComplimentaryAccounts(ctx, timestamp(now))
}

func (q *Queries) MarkComplimentaryReconciled(ctx context.Context, account string, now time.Time) (bool, error) {
	count, err := q.generated.MarkComplimentaryReconciled(ctx, sqlcgen.MarkComplimentaryReconciledParams{
		AccountID: account, AsOf: timestamp(now),
	})
	return count == 1, err
}

func (q *Queries) EndComplimentarySubscriptions(ctx context.Context, account string, now time.Time) error {
	return q.generated.EndComplimentarySubscriptions(ctx, sqlcgen.EndComplimentarySubscriptionsParams{
		AccountID: account, EndsAt: timestamp(now),
	})
}

type BillingCheckout struct {
	ID, AccountID, Interval, Hostname string
}

func (q *Queries) InsertBillingCheckout(ctx context.Context, c BillingCheckout) error {
	return q.generated.InsertBillingCheckout(ctx, sqlcgen.InsertBillingCheckoutParams{
		ID: c.ID, AccountID: c.AccountID, Interval: c.Interval,
		Hostname: dbText(c.Hostname),
	})
}

func billingCheckout(c sqlcgen.BillingCheckout) BillingCheckout {
	return BillingCheckout{ID: c.ID, AccountID: c.AccountID, Interval: c.Interval, Hostname: c.Hostname.String}
}

func (q *Queries) AccountBillingCheckout(ctx context.Context, account, id string) (BillingCheckout, error) {
	row, err := q.generated.AccountBillingCheckout(
		ctx,
		sqlcgen.AccountBillingCheckoutParams{ID: id, AccountID: account},
	)
	return billingCheckout(row), err
}

func (q *Queries) BillingCheckouts(
	ctx context.Context,
	account string,
	includeExpired bool,
) ([]BillingCheckout, error) {
	rows, err := q.generated.BillingCheckouts(ctx, sqlcgen.BillingCheckoutsParams{
		AccountID: account, IncludeExpired: includeExpired,
	})
	if err != nil {
		return nil, err
	}
	results := make([]BillingCheckout, 0, len(rows))
	for _, c := range rows {
		results = append(results, billingCheckout(c))
	}
	return results, nil
}

func (q *Queries) MarkBillingCheckoutExpired(ctx context.Context, id string, now time.Time) error {
	return q.generated.MarkBillingCheckoutExpired(ctx, sqlcgen.MarkBillingCheckoutExpiredParams{
		ID: id, AsOf: timestamp(now),
	})
}

func (q *Queries) BillingCheckoutInterval(ctx context.Context, id string) (string, error) {
	interval, err := q.generated.BillingCheckoutInterval(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return interval, err
}

func (q *Queries) ClaimBillingPurchase(ctx context.Context, account, id string) (bool, error) {
	count, err := q.generated.ClaimBillingPurchase(
		ctx,
		sqlcgen.ClaimBillingPurchaseParams{AccountID: account, ClaimID: id},
	)
	return count == 1, err
}

func (q *Queries) HoldsBillingPurchase(ctx context.Context, account, id string) (bool, error) {
	return q.generated.HoldsBillingPurchase(ctx, sqlcgen.HoldsBillingPurchaseParams{AccountID: account, ClaimID: id})
}

func (q *Queries) ReleaseBillingPurchase(ctx context.Context, account, id string) error {
	return q.generated.ReleaseBillingPurchase(
		ctx,
		sqlcgen.ReleaseBillingPurchaseParams{AccountID: account, ClaimID: id},
	)
}
