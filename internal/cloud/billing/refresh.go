// SPDX-License-Identifier: FSL-1.1-MIT

package billing

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/cloud/observe"
	"github.com/compozy/compozy/internal/cloud/plan"
	"github.com/compozy/compozy/internal/cloud/store"
)

// refreshAttempts limits the Stripe reads of one refresh. Stripe sends about four events for one purchase
// at the same time, and each saved event can make the others read again.
const refreshAttempts = 5

var errSubscriptionChanged = errors.New("Stripe subscription changed during its refresh")

// subscriptionRefresh reads one subscription at Stripe and saves it. An event without a subscription only
// records the event.
type subscriptionRefresh struct {
	id, expectedAccount string
	event               stripeEvent
	// cutoff stops the refresh of a subscription that was synchronized after it.
	cutoff time.Time
}

type refreshOutcome struct {
	ended, interval string
}

// fetchedSubscription is the answer of Stripe with the row that was stored before the request.
type fetchedSubscription struct {
	stored, current plan.Subscription
	storedAt        time.Time
}

func (s *Service) refreshSubscription(ctx context.Context, id string, event stripeEvent, expectedAccount string) error {
	return s.applySubscriptionRefresh(ctx, subscriptionRefresh{id: id, event: event, expectedAccount: expectedAccount})
}

func (s *Service) applySubscriptionRefresh(ctx context.Context, refresh subscriptionRefresh) error {
	if refresh.id != "" && !validStripeID(refresh.id, "sub_") {
		return ErrInvalidRequest
	}
	var outcome refreshOutcome
	var err error
	for range refreshAttempts {
		outcome, err = s.refreshOnce(ctx, refresh)
		if !errors.Is(err, errSubscriptionChanged) {
			break
		}
	}
	// Ignored events roll back their tentative receipt along with the transaction.
	if errors.Is(err, errUnrelatedStripeEvent) {
		if refresh.expectedAccount != "" {
			return ErrInvalidRequest
		}
		return nil
	}
	if err != nil {
		return err
	}
	if outcome.ended != "" {
		s.cfg.Metrics.Count("cloud_subscription_ends_total", observe.Labels{"reason": outcome.ended})
	}
	if outcome.interval != "" {
		s.countCheckout(outcome.interval, strings.TrimPrefix(refresh.event.Type, "checkout.session."))
	}
	return nil
}

// refreshOnce reads Stripe with no open transaction, so a slow Stripe holds no connection and no lock. The
// transaction then saves the answer only when no other refresh saved a different one after the read began.
func (s *Service) refreshOnce(ctx context.Context, refresh subscriptionRefresh) (refreshOutcome, error) {
	receivedAt := s.cfg.Now()
	due, err := refreshDue(ctx, s.db.Queries, refresh)
	if err != nil || !due {
		return refreshOutcome{}, err
	}
	var fetched fetchedSubscription
	if refresh.id != "" {
		fetched, err = s.fetchSubscription(ctx, refresh)
		if err != nil {
			return refreshOutcome{}, err
		}
	}
	var outcome refreshOutcome
	err = s.db.Transaction(ctx, func(q *store.Queries) error {
		if refresh.id != "" {
			if err := q.LockStripeSubscription(ctx, refresh.id); err != nil {
				return err
			}
		}
		due, err := refreshDue(ctx, q, refresh)
		if err != nil || !due {
			return err
		}
		if refresh.event.ID != "" {
			added, err := q.InsertStripeEvent(ctx, refresh.event.ID, refresh.event.Type, receivedAt)
			if err != nil || !added {
				return err
			}
		}
		if refresh.id != "" {
			outcome.ended, err = s.saveFetchedSubscription(ctx, q, refresh, &fetched)
			if err != nil {
				return err
			}
		}
		outcome.interval, err = s.finishStripeEvent(ctx, q, refresh.event)
		return err
	})
	return outcome, err
}

// refreshDue reports false for a repeated event and for a subscription that another replica synchronized.
func refreshDue(ctx context.Context, q *store.Queries, refresh subscriptionRefresh) (bool, error) {
	if !refresh.cutoff.IsZero() {
		stale, err := q.BillingStripeSubscriptionStale(ctx, refresh.id, refresh.cutoff)
		if err != nil || !stale {
			return false, err
		}
	}
	if refresh.event.ID == "" {
		return true, nil
	}
	recorded, err := q.StripeEventRecorded(ctx, refresh.event.ID)
	return err == nil && !recorded, err
}

func (s *Service) fetchSubscription(ctx context.Context, refresh subscriptionRefresh) (fetchedSubscription, error) {
	stored, storedAt, err := s.db.BillingSubscriptionVersion(ctx, refresh.id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return fetchedSubscription{}, err
	}
	if stored.Source == plan.SourceComplimentary {
		return fetchedSubscription{}, errUnrelatedStripeEvent
	}
	fetch, cancel := context.WithTimeout(ctx, stripeTimeout)
	defer cancel()
	allowRetirement := refresh.expectedAccount == "" &&
		(refresh.event.ID == "" || refresh.event.Type == subscriptionUpdated || refresh.event.Type == subscriptionDeleted)
	current, hasInvoices, err := s.fetchOwnedSubscription(fetch, refresh.id, stored, refresh.event, allowRetirement)
	if err != nil {
		return fetchedSubscription{}, err
	}
	if err := bindSubscriptionAccount(&current, stored.AccountID, refresh.expectedAccount); err != nil {
		return fetchedSubscription{}, err
	}
	if current.AccountID == "" {
		return fetchedSubscription{}, errUnrelatedStripeEvent
	}
	if hasInvoices && current.PriceID != "" {
		if err := s.cfg.Stripe.readLastPayment(fetch, &current, s.cfg.AnnualPrice); err != nil {
			return fetchedSubscription{}, err
		}
	}
	return fetchedSubscription{stored: stored, current: current, storedAt: storedAt}, nil
}

func (s *Service) fetchOwnedSubscription(
	ctx context.Context, id string, old plan.Subscription, event stripeEvent, allowRetirement bool,
) (plan.Subscription, bool, error) {
	current, hasInvoices, err := s.cfg.Stripe.subscription(ctx, id, s.cfg.MonthlyPrice, s.cfg.AnnualPrice)
	if err != nil {
		if f, ok := errors.AsType[*stripeFailure](err); ok && f.Status == http.StatusNotFound &&
			old.ID == "" && event.ID != "" {
			err = errUnrelatedStripeEvent
		}
		return plan.Subscription{}, false, err
	}
	// A lifecycle update can remove an entitlement already bound to this subscription and customer.
	if current.PriceID == "" && (!allowRetirement || old.PriceID == "" || old.CustomerID == "") {
		return plan.Subscription{}, false, errUnrelatedStripeEvent
	}
	if current.CustomerID == "" || (old.CustomerID != "" && current.CustomerID != old.CustomerID) ||
		(event.Data.Object.Customer != "" && current.CustomerID != event.Data.Object.Customer) {
		return plan.Subscription{}, false, errUnrelatedStripeEvent
	}
	return current, hasInvoices, nil
}

func bindSubscriptionAccount(current *plan.Subscription, previous, expected string) error {
	if previous != "" {
		if current.AccountID != "" && current.AccountID != previous {
			return errors.New("Stripe subscription account changed")
		}
		current.AccountID = previous
	}
	if expected != "" && current.AccountID != expected {
		return ErrInvalidRequest
	}
	return nil
}

// saveFetchedSubscription runs with the lock of the subscription. It returns errSubscriptionChanged when the
// row changed after the read began, because the answer can be older than that change.
func (s *Service) saveFetchedSubscription(
	ctx context.Context, q *store.Queries, refresh subscriptionRefresh, fetched *fetchedSubscription,
) (ended string, err error) {
	old, savedAt, err := q.BillingSubscriptionVersion(ctx, refresh.id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	unchanged := savedAt.Equal(fetched.storedAt) && sameSubscription(old, fetched.stored)
	if !unchanged && !sameSubscription(old, fetched.current) {
		return "", errSubscriptionChanged
	}
	if err := q.LockPlanAccount(ctx, fetched.current.AccountID); err != nil {
		if errors.Is(err, store.ErrNotFound) && refresh.expectedAccount == "" {
			return "", errUnrelatedStripeEvent
		}
		return "", err
	}
	return s.saveSubscriptionPlan(ctx, q, old, fetched.current)
}

// sameSubscription compares the stored fields. Postgres returns local times and Stripe returns UTC, and the
// cancellation reason is not stored.
func sameSubscription(a, b plan.Subscription) bool {
	return comparableSubscription(a) == comparableSubscription(b)
}

func comparableSubscription(sub plan.Subscription) plan.Subscription {
	sub.CancellationReason = ""
	sub.CurrentPeriodEnd = sub.CurrentPeriodEnd.UTC()
	sub.LastPaymentAt = sub.LastPaymentAt.UTC()
	sub.EndsAt = sub.EndsAt.UTC()
	sub.RevenueCatSyncedAt = sub.RevenueCatSyncedAt.UTC()
	return sub
}

func (s *Service) saveSubscriptionPlan(
	ctx context.Context, q *store.Queries, old, current plan.Subscription,
) (ended string, err error) {
	now := s.cfg.Now()
	previous, err := q.Subscriptions(ctx, current.AccountID)
	if err != nil {
		return "", err
	}
	if err := q.SaveStripeSubscription(ctx, current, now); err != nil {
		return "", err
	}
	if current.Status == stripeStatusCanceled && old.Status != stripeStatusCanceled && current.PriceID != "" {
		ended = current.CancellationReason
		if ended == "" {
			ended = "unknown"
		}
	}
	return ended, s.reconcileLocked(ctx, q, current.AccountID, previous)
}
