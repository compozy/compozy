// SPDX-License-Identifier: FSL-1.1-MIT

package billing

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/compozy/compozy/internal/cloud/plan"
	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/remoteproto"
)

// StorePurchaseIntentTTL keeps Stripe checkout closed while a store purchase runs (Business Rule 11).
const StorePurchaseIntentTTL = 15 * time.Minute

// SourceStorePending is the already_pro source while a store purchase intent is open.
const SourceStorePending = "store_pending"

var errStoreSync = newFailure(http.StatusInternalServerError, "store_sync_failed",
	"We couldn't confirm the store purchase. Try again.")

// alreadyPro returns the released already_pro refusal with the source that holds Pro.
func alreadyPro(source string) *Failure {
	message := ErrAlreadyPro.Message
	switch source {
	case plan.SourceApple:
		message = "You already have Pro through the App Store."
	case plan.SourceGooglePlay:
		message = "You already have Pro through Google Play."
	case SourceStorePending:
		message = "A purchase in the CompozyOS app is in progress. Try again in 15 minutes."
	}
	return &Failure{Status: ErrAlreadyPro.Status, Code: ErrAlreadyPro.Code, Message: message, Source: source}
}

// refuseSecondPurchase refuses Stripe checkout while any source is entitled or a store purchase
// intent is open (Business Rule 11). The caller holds the account row lock.
func (s *Service) refuseSecondPurchase(
	ctx context.Context, q *store.Queries, accountID string, subscriptions []plan.Subscription,
) error {
	now := s.cfg.Now()
	if status := s.status(subscriptions, now); status.Plan == plan.Pro {
		return alreadyPro(status.Subscription.Source)
	}
	_, open, err := q.OpenStorePurchaseIntent(ctx, accountID, now)
	if err != nil {
		return err
	}
	if open {
		return alreadyPro(SourceStorePending)
	}
	return nil
}

// StorePurchaseIntent runs before the app opens the store sheet. It refuses while the account is
// Pro, expires every open Stripe checkout session, and records a 15-minute intent.
func (s *Service) StorePurchaseIntent(
	ctx context.Context, accountID string, authorize Authorize,
) (remoteproto.StorePurchaseIntent, error) {
	var result remoteproto.StorePurchaseIntent
	purchase, err := s.claimPurchase(ctx, accountID, authorize, nil)
	if err == nil {
		defer purchase.release(ctx)
		err = purchase.closePrevious(ctx)
	}
	if err == nil {
		err = purchase.transaction(ctx, func(q *store.Queries) error {
			now := s.cfg.Now()
			expires := now.Add(StorePurchaseIntentTTL)
			if err := q.SaveStorePurchaseIntent(ctx, accountID, now, expires); err != nil {
				return err
			}
			result = remoteproto.StorePurchaseIntent{Allowed: true, ExpiresAt: &expires}
			return nil
		})
	}
	if failure, ok := errors.AsType[*Failure](err); ok && errors.Is(failure, ErrAlreadyPro) {
		return remoteproto.StorePurchaseIntent{Reason: ErrAlreadyPro.Code, Source: failure.Source}, nil
	}
	if err != nil {
		return remoteproto.StorePurchaseIntent{}, err
	}
	return result, nil
}

// StoreSync fetches the caller's RevenueCat subscriber and reconciles the account. The app calls
// it after a purchase or a restore, before the RevenueCat webhook arrives.
func (s *Service) StoreSync(ctx context.Context, accountID string, authorize Authorize) error {
	if s.cfg.RevenueCat == nil {
		return ErrUnavailable
	}
	// Check the account first: RevenueCat creates a customer for an unknown App User ID.
	if err := s.accountTransaction(ctx, accountID, authorize, func(*store.Queries, store.AuthAccount) error {
		return nil
	}); err != nil {
		return err
	}
	subscriber, err := s.fetchSubscriber(ctx, accountID)
	if err != nil {
		return err
	}
	return s.accountTransaction(ctx, accountID, authorize, func(q *store.Queries, _ store.AuthAccount) error {
		return s.applySubscriberLocked(ctx, q, accountID, subscriber, storeHint{})
	})
}

func (s *Service) fetchSubscriber(ctx context.Context, accountID string) (Subscriber, error) {
	fetch, cancel := context.WithTimeout(ctx, revenueCatTimeout)
	defer cancel()
	subscriber, err := s.cfg.RevenueCat.subscriber(fetch, accountID)
	if err != nil {
		s.cfg.Metrics.Count("store_sync_failures_total", nil)
		s.cfg.Logger.WarnContext(ctx, "store.sync_failed", "account_id", accountID)
		return Subscriber{}, errStoreSync
	}
	return subscriber, nil
}

// applySubscriberLocked writes the subscriber and runs the reconciliation step. The caller holds
// the account row lock. An entitled store row closes the purchase intent.
func (s *Service) applySubscriberLocked(
	ctx context.Context, q *store.Queries, accountID string, subscriber Subscriber, hint storeHint,
) error {
	before, err := q.Subscriptions(ctx, accountID)
	if err != nil {
		return err
	}
	if err := s.ApplySubscriber(ctx, q, accountID, subscriber, hint); err != nil {
		return err
	}
	if err := s.reconcileLocked(ctx, q, accountID, before); err != nil {
		return err
	}
	after, err := q.Subscriptions(ctx, accountID)
	if err != nil {
		return err
	}
	if source := plan.ActiveStoreSource(after, s.cfg.Now()); source != "" {
		if source != plan.ActiveStoreSource(before, s.cfg.Now()) {
			if err := q.AppendSecurityEvent(ctx, store.SecurityEvent{
				Type: "store_purchase_activated", Actor: "system", AccountID: accountID, At: s.cfg.Now(),
				Details: map[string]any{"source": source},
			}); err != nil {
				return err
			}
		}
		return q.DeleteStorePurchaseIntent(ctx, accountID)
	}
	return q.DeleteExpiredStorePurchaseIntent(ctx, accountID, s.cfg.Now())
}
