// SPDX-License-Identifier: FSL-1.1-MIT

package billing

import (
	"context"
	"crypto/rand"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/cloud/observe"
	"github.com/compozy/compozy/internal/cloud/plan"
	"github.com/compozy/compozy/internal/cloud/store"
)

// Billing job kinds mirror billing_jobs.kind. Its third kind, orphan_notice, has no producer.
const (
	jobStripeOverlapCancel = "stripe_overlap_cancel"
	jobStoreOverlapNotice  = "store_overlap_notice"
)

// ReconcileAccount runs the one account reconciliation step (Business Rule 10) with no other write.
func (s *Service) ReconcileAccount(ctx context.Context, accountID string) error {
	return s.db.Transaction(ctx, func(q *store.Queries) error {
		if err := q.LockPlanAccount(ctx, accountID); err != nil {
			return err
		}
		before, err := q.Subscriptions(ctx, accountID)
		if err != nil {
			return err
		}
		return s.reconcileLocked(ctx, q, accountID, before)
	})
}

// reconcileLocked runs with the account row locked (store.LockPlanAccount). before holds the
// account's subscriptions before the caller's writes, so a Pro to Free change starts the lapse.
// Every billing writer ends here or in reconcileFrom: Stripe webhook and checkout completion,
// RevenueCat webhook, store-sync, store reconcile and lapse, overlap jobs, and complimentary Pro.
func (s *Service) reconcileLocked(
	ctx context.Context, q *store.Queries, accountID string, before []plan.Subscription,
) error {
	return s.reconcileFrom(ctx, q, accountID, s.appliedStatus(before, s.cfg.Now()))
}

// appliedStatus is the plan the last reconciliation applied. A store period can end between two
// writes. The row then still has an entitling store status, and the lapse is not applied yet.
func (s *Service) appliedStatus(before []plan.Subscription, now time.Time) plan.Billing {
	applied := slices.Clone(before)
	for i, sub := range applied {
		if sub.IsStore() && plan.StoreStatusEntitles(sub.StoreStatus) && !now.Before(sub.CurrentPeriodEnd) {
			applied[i].CurrentPeriodEnd = now.Add(time.Second)
		}
	}
	return s.status(applied, now)
}

// reconcileFrom schedules the overlap jobs, applies the derived plan, and tells the computers when
// the plan or its source differs from previous. The caller holds the account row lock.
func (s *Service) reconcileFrom(
	ctx context.Context, q *store.Queries, accountID string, previous plan.Billing,
) error {
	now := s.cfg.Now()
	after, err := q.Subscriptions(ctx, accountID)
	if err != nil {
		return err
	}
	if err := s.scheduleOverlapJobs(ctx, q, accountID, after, now); err != nil {
		return err
	}
	current := s.status(after, now)
	if previous.Plan == plan.Pro && current.Plan == plan.Free {
		if err := q.StartProLapse(ctx, accountID, now); err != nil {
			return err
		}
	}
	return q.ApplyAccountPlan(ctx, accountID, current.Plan, now, billingChanged(previous, current))
}

// billingChanged ignores the RevenueCat sync time. A sync that finds the same purchase is no change.
func billingChanged(previous, current plan.Billing) bool {
	previous.Subscription.RevenueCatSyncedAt = time.Time{}
	current.Subscription.RevenueCatSyncedAt = time.Time{}
	return previous != current
}

// scheduleOverlapJobs applies Business Rules 12 and 13. The oldest entitled store row stays.
// Each entitled Stripe row gets one cancel job keyed by account, Stripe subscription, and store
// row (Decision D4). Each newer store row of another store gets one owner notice, unless one of the
// two already stops at its period end.
func (s *Service) scheduleOverlapJobs(
	ctx context.Context, q *store.Queries, accountID string, subscriptions []plan.Subscription, now time.Time,
) error {
	var stripes, stores []plan.Subscription
	for _, sub := range subscriptions {
		if !sub.Entitled(s.cfg.MonthlyPrice, s.cfg.AnnualPrice, now) {
			continue
		}
		switch {
		case sub.Source == stripeSource:
			stripes = append(stripes, sub)
		case sub.IsStore():
			stores = append(stores, sub)
		}
	}
	if len(stores) == 0 {
		return nil
	}
	kept := stores[0]
	for _, stripe := range stripes {
		key := accountID + ":" + stripe.ID + ":" + kept.ID
		if err := s.addBillingJob(ctx, q, accountID, jobStripeOverlapCancel, key, now); err != nil {
			return err
		}
	}
	for _, other := range stores[1:] {
		if other.Source == kept.Source || kept.CancelAtPeriodEnd || other.CancelAtPeriodEnd {
			continue
		}
		key := accountID + ":" + kept.ID + ":" + other.ID
		if err := s.addBillingJob(ctx, q, accountID, jobStoreOverlapNotice, key, now); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) addBillingJob(
	ctx context.Context, q *store.Queries, accountID, kind, key string, now time.Time,
) error {
	added, err := q.InsertBillingJob(ctx, store.BillingJob{
		ID: "bjob_" + rand.Text(), AccountID: accountID, Kind: kind, Key: key,
	}, now)
	if err != nil || !added {
		return err
	}
	s.cfg.Metrics.Count("billing_overlap_total", observe.Labels{"kind": kind})
	s.cfg.Logger.InfoContext(ctx, "billing.overlap", "account_id", accountID, "kind", kind)
	return nil
}
