// SPDX-License-Identifier: FSL-1.1-MIT

package plan

import (
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

type Billing struct {
	Plan         Plan
	Subscription Subscription
	PaymentIssue bool
}

// Subscriptions arrive in display order: store rows oldest first, then Stripe, then complimentary
// grants. A store row wins over Stripe (Decision D4) and the older store row wins (Business Rule 13).
func BillingStatus(subscriptions []Subscription, monthlyPrice, annualPrice string, now time.Time) Billing {
	result := Billing{Plan: Free}
	for _, s := range subscriptions {
		if !s.Entitled(monthlyPrice, annualPrice, now) {
			continue
		}
		if result.Plan == Free {
			result.Plan, result.Subscription = Pro, s
		}
		result.PaymentIssue = result.PaymentIssue || (s.Source == stripeSource && s.Status == "past_due")
	}
	return result
}

func (s Subscription) RefundEligibleUntil() time.Time {
	if s.Source == stripeSource && s.RefundablePayment && !s.LastPaymentAt.IsZero() {
		return s.LastPaymentAt.Add(14 * 24 * time.Hour)
	}
	return time.Time{}
}

func (b Billing) AccountSubscription() *remoteproto.AccountSubscription {
	if b.Plan != Pro {
		return nil
	}
	s := b.Subscription
	end := s.CurrentPeriodEnd
	if s.Source == SourceComplimentary {
		end = s.EndsAt
	}
	result := &remoteproto.AccountSubscription{
		Source: s.Source, CancelAtPeriodEnd: s.CancelAtPeriodEnd, Manage: s.Manage(),
	}
	if s.Interval != "" {
		result.Interval = new(s.Interval)
	}
	if !end.IsZero() {
		result.CurrentPeriodEnd = new(end)
	}
	if until := s.RefundEligibleUntil(); !until.IsZero() {
		result.RefundEligibleUntil = new(until)
	}
	return result
}

// Manage names where the owner manages the subscription. Store rules forbid a purchase link in
// the app, so a Stripe subscription is managed on compozy.com only.
func (s Subscription) Manage() string {
	switch s.Source {
	case stripeSource:
		return remoteproto.SubscriptionManageStripePortal
	case SourceApple, SourceGooglePlay:
		return remoteproto.SubscriptionManageStore
	default:
		return remoteproto.SubscriptionManageNone
	}
}
