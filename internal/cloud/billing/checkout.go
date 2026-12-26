// SPDX-License-Identifier: FSL-1.1-MIT

package billing

import (
	"context"
	"crypto/rand"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/cloud/plan"
	"github.com/compozy/compozy/internal/cloud/store"
)

func (s *Service) Checkout(ctx context.Context, accountID string, target Target, authorize Authorize) (string, error) {
	if !s.validTarget(target) {
		return "", ErrInvalidRequest
	}
	price := s.cfg.AnnualPrice
	if target.Interval == intervalMonth {
		price = s.cfg.MonthlyPrice
	}
	if s.cfg.Stripe == nil || price == "" {
		return "", ErrUnavailable
	}
	purchase, err := s.claimPurchase(ctx, accountID, authorize, &target)
	if err != nil {
		return "", err
	}
	defer purchase.release(ctx)
	if err := purchase.closePrevious(ctx); err != nil {
		return "", err
	}
	if err := purchase.transaction(ctx, nil); err != nil {
		return "", err
	}
	checkout, err := s.cfg.Stripe.createCheckout(ctx, stripeCheckoutRequest{
		AccountID: accountID, Email: purchase.email, CustomerID: purchase.customer, PriceID: price,
		SuccessURL: s.cfg.Issuer + SuccessPath + "?session_id={CHECKOUT_SESSION_ID}",
		CancelURL:  s.cfg.Issuer + target.URL() + "&checkout=" + CheckoutCancelled,
		Key:        purchase.id,
	})
	if err != nil {
		return "", err
	}
	err = purchase.transaction(ctx, func(q *store.Queries) error {
		return q.InsertBillingCheckout(ctx, store.BillingCheckout{
			ID: checkout.ID, AccountID: accountID, Interval: target.Interval, Hostname: target.Hostname,
		})
	})
	if err != nil {
		// Never publish a session after a revocation, a payment, or a lost claim.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), stripeTimeout)
		defer cancel()
		if _, closeErr := s.cfg.Stripe.closeCheckout(cleanup, checkout.ID); closeErr != nil {
			s.cfg.Logger.WarnContext(ctx, "Failed to expire an unpublished Stripe checkout", "checkout_id", checkout.ID)
		}
		return "", err
	}
	s.countCheckout(target.Interval, "created")
	return checkout.URL, nil
}

// A purchase claim serializes store intents and Stripe checkout on all replicas.
// It expires in one minute on the database clock if a replica stops.
type purchaseClaim struct {
	service         *Service
	account, id     string
	authorize       Authorize
	target          *Target
	email, customer string
	previous        map[string]struct{}
}

func (s *Service) claimPurchase(
	ctx context.Context,
	account string,
	authorize Authorize,
	target *Target,
) (*purchaseClaim, error) {
	p := &purchaseClaim{
		service:   s,
		account:   account,
		authorize: authorize,
		target:    target,
		id:        "checkout_" + rand.Text(),
	}
	err := waitForPurchase(ctx, func(wait context.Context) (bool, error) {
		var acquired bool
		err := s.accountTransaction(wait, account, authorize, func(q *store.Queries, a store.AuthAccount) error {
			var err error
			acquired, err = q.ClaimBillingPurchase(wait, account, p.id)
			if err != nil || !acquired {
				return err
			}
			return p.validate(wait, q, a)
		})
		return acquired, err
	})
	if err != nil {
		return nil, err
	}
	return p, nil
}

func waitForPurchase(ctx context.Context, claim func(context.Context) (bool, error)) error {
	wait, cancel := context.WithTimeoutCause(ctx, 25*time.Second, ErrUnavailable)
	defer cancel()
	for {
		acquired, err := claim(wait)
		if err != nil && wait.Err() != nil && errors.Is(err, wait.Err()) {
			return context.Cause(wait)
		}
		if err != nil || acquired {
			return err
		}
		// Wait outside the transaction. A competing checkout can still finish or expire.
		select {
		case <-wait.Done():
			return context.Cause(wait)
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (p *purchaseClaim) release(ctx context.Context) {
	release, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := p.service.db.ReleaseBillingPurchase(release, p.account, p.id); err != nil {
		p.service.cfg.Logger.WarnContext(ctx, "Failed to release a purchase claim", "account_id", p.account)
	}
}

func (p *purchaseClaim) transaction(ctx context.Context, save func(*store.Queries) error) error {
	return p.service.accountTransaction(
		ctx,
		p.account,
		p.authorize,
		func(q *store.Queries, account store.AuthAccount) error {
			held, err := q.HoldsBillingPurchase(ctx, p.account, p.id)
			if err != nil {
				return err
			}
			if !held {
				return ErrUnavailable
			}
			if err := p.validate(ctx, q, account); err != nil || save == nil {
				return err
			}
			return save(q)
		},
	)
}

func (p *purchaseClaim) validate(ctx context.Context, q *store.Queries, account store.AuthAccount) error {
	s := p.service
	subscriptions, err := q.Subscriptions(ctx, p.account)
	if err != nil {
		return err
	}
	if p.target != nil {
		if _, err := s.ownedHostedComputer(ctx, q, p.account, p.target.Hostname); err != nil {
			return err
		}
		if err := s.refuseSecondPurchase(ctx, q, p.account, subscriptions); err != nil {
			return err
		}
		customer := billingCustomer(subscriptions)
		if p.previous != nil && (p.email != account.Email || p.customer != customer) {
			return ErrUnavailable
		}
		p.email, p.customer = account.Email, customer
	} else if status := s.status(subscriptions, s.cfg.Now()); status.Plan == plan.Pro {
		return alreadyPro(status.Subscription.Source)
	}
	checkouts, err := q.BillingCheckouts(ctx, p.account, false)
	if err != nil {
		return err
	}
	if p.previous == nil {
		p.previous = make(map[string]struct{}, len(checkouts))
		for _, checkout := range checkouts {
			p.previous[checkout.ID] = struct{}{}
		}
	} else {
		// An older replica can still write without a claim during a rolling deploy.
		for _, checkout := range checkouts {
			if _, known := p.previous[checkout.ID]; !known {
				return ErrUnavailable
			}
		}
	}
	return nil
}

func (p *purchaseClaim) closePrevious(ctx context.Context) error {
	s := p.service
	for id := range p.previous {
		if s.cfg.Stripe == nil {
			return ErrUnavailable
		}
		current, err := s.cfg.Stripe.closeCheckout(ctx, id)
		if err != nil {
			return err
		}
		switch current.Status {
		case stripeCheckoutExpired:
			if err := s.db.MarkBillingCheckoutExpired(ctx, id, s.cfg.Now()); err != nil {
				return err
			}
		case stripeCheckoutComplete:
			if current.ClientReference != p.account || current.Subscription == "" {
				return ErrUnavailable
			}
			sub, err := s.db.BillingSubscription(ctx, current.Subscription)
			if errors.Is(err, store.ErrNotFound) {
				// A payment won the race with expiry. Refresh before the next purchase decision.
				if err := s.refreshSubscription(ctx, current.Subscription, stripeEvent{}, p.account); err != nil {
					return err
				}
				sub, err = s.db.BillingSubscription(ctx, current.Subscription)
			}
			if err != nil {
				return err
			}
			if sub.AccountID != p.account {
				return ErrUnavailable
			}
			if sub.Status != stripeStatusCanceled && sub.Status != "incomplete_expired" {
				if err := p.transaction(ctx, nil); err != nil {
					return err
				}
				return ErrUnavailable
			}
		default:
			return ErrUnavailable
		}
	}
	return nil
}
