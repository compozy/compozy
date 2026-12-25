// SPDX-License-Identifier: FSL-1.1-MIT

package plan

import (
	"errors"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

type Plan string

const (
	Free Plan = "free"
	Pro  Plan = "pro"
)

var ErrLimitReached = errors.New("plan_limit_reached")

type Usage struct {
	EnabledComputers   int64
	ActiveReservations int64
}

// CanReserve is evaluated with usage read under the account row lock.
func CanReserve(tier Plan, usage Usage) error {
	if tier != Pro && (usage.EnabledComputers > 0 || usage.ActiveReservations > 0) {
		return ErrLimitReached
	}
	return nil
}

func GrantRoutes(tier Plan) []remoteproto.RouteKind {
	routes := []remoteproto.RouteKind{remoteproto.RouteDirect, remoteproto.RouteSSH}
	if tier == Pro {
		routes = append(routes, remoteproto.RouteCloud)
	}
	return routes
}

// Pro sources. An account is entitled when any source is entitled (Business Rule 7).
const (
	SourceStripe        = "stripe"
	SourceComplimentary = "complimentary"
	SourceApple         = "apple"
	SourceGooglePlay    = "google_play"
)

type Subscription struct {
	ID, AccountID, Source, PriceID, Status, Interval, CustomerID string
	LastInvoiceID, CancellationReason                            string
	CurrentPeriodEnd, LastPaymentAt, EndsAt                      time.Time
	CancelAtPeriodEnd, RefundablePayment                         bool
	// Store fields are set for apple and google_play rows only.
	StoreProductID, StoreTransactionID, StoreEnvironment, StoreStatus string
	RevenueCatSyncedAt                                                time.Time
}

func Derive(subscriptions []Subscription, monthlyPrice, annualPrice string, now time.Time) Plan {
	for _, subscription := range subscriptions {
		if subscription.Entitled(monthlyPrice, annualPrice, now) {
			return Pro
		}
	}
	return Free
}

const stripeSource = SourceStripe

func (s Subscription) Entitled(monthlyPrice, annualPrice string, now time.Time) bool {
	switch s.Source {
	case SourceComplimentary:
		return now.Before(s.EndsAt)
	case stripeSource:
		return s.PriceID != "" && (s.PriceID == monthlyPrice || s.PriceID == annualPrice) &&
			(s.Status == "active" || s.Status == "trialing" || s.Status == "past_due")
	case SourceApple, SourceGooglePlay:
		return s.storeEntitled(now)
	default:
		return false
	}
}

// IsStore reports whether the row comes from the App Store or Google Play.
func (s Subscription) IsStore() bool {
	return IsStoreSource(s.Source)
}

func IsStoreSource(source string) bool {
	return source == SourceApple || source == SourceGooglePlay
}

// ActiveStoreSource returns the source of the oldest entitled store row, or "" when none is entitled.
// Rows arrive in display order, so the first entitled store row is the oldest.
func ActiveStoreSource(subscriptions []Subscription, now time.Time) string {
	for _, s := range subscriptions {
		if s.IsStore() && s.storeEntitled(now) {
			return s.Source
		}
	}
	return ""
}
