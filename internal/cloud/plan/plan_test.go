// SPDX-License-Identifier: FSL-1.1-MIT

package plan

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

func TestPlan(t *testing.T) {
	t.Parallel()

	t.Run("Should combine enabled computers and active reservations on Free (UT-004)", func(t *testing.T) {
		t.Parallel()
		for _, tt := range []struct {
			name  string
			tier  Plan
			usage Usage
			want  error
		}{
			{name: "Should refuse an enabled computer", tier: Free, usage: Usage{EnabledComputers: 1}, want: ErrLimitReached},
			{name: "Should refuse an active reservation", tier: Free, usage: Usage{ActiveReservations: 1}, want: ErrLimitReached},
			{name: "Should admit Free with no slot in use", tier: Free},
			{name: "Should admit Pro over the Free limit", tier: Pro, usage: Usage{EnabledComputers: 1, ActiveReservations: 1}},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				if err := CanReserve(tt.tier, tt.usage); !errors.Is(err, tt.want) {
					t.Fatalf("CanReserve = %v, want %v", err, tt.want)
				}
			})
		}
	})

	t.Run("Should expose only the granted route kinds for each plan (UT-010)", func(t *testing.T) {
		t.Parallel()
		direct := []remoteproto.RouteKind{remoteproto.RouteDirect, remoteproto.RouteSSH}
		if got := GrantRoutes(Free); !slices.Equal(got, direct) {
			t.Fatalf("Free routes = %v", got)
		}
		if got := GrantRoutes(Pro); !slices.Equal(got, append(direct, remoteproto.RouteCloud)) {
			t.Fatalf("Pro routes = %v", got)
		}
	})

	t.Run("Should derive Pro from any currently entitled subscription", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
		rows := []Subscription{
			{Source: "stripe", PriceID: "yearly", Status: "canceled"},
			{Source: "stripe", PriceID: "other-price", Status: "active"},
			{Source: "complimentary", EndsAt: now},
		}
		if got := Derive(rows, "monthly", "yearly", now); got != Free {
			t.Fatalf("plan = %v, want free", got)
		}
		rows = append(rows, Subscription{Source: "stripe", PriceID: "monthly", Status: "past_due"})
		if got := Derive(rows, "monthly", "yearly", now); got != Pro {
			t.Fatalf("plan = %v, want pro", got)
		}
	})

	t.Run("Should return to Free at the exact complimentary expiry (UT-137)", func(t *testing.T) {
		t.Parallel()
		start := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
		end := start.Add(30 * 24 * time.Hour)
		rows := []Subscription{{Source: "complimentary", Status: "active", EndsAt: end}}
		active := BillingStatus(rows, "monthly", "yearly", end.Add(-time.Nanosecond))
		if view := active.AccountSubscription(); active.Plan != Pro || view == nil ||
			view.CurrentPeriodEnd == nil || !view.CurrentPeriodEnd.Equal(end) || view.RefundEligibleUntil != nil {
			t.Fatalf("active complimentary plan = %+v", active)
		}
		expired := BillingStatus(rows, "monthly", "yearly", end)
		if expired.Plan != Free || expired.AccountSubscription() != nil || expired.PaymentIssue {
			t.Fatalf("expired complimentary plan = %+v", expired)
		}
	})

	t.Run("Should entitle every Pro source (UT-021)", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 12, 12, 18, 0, 0, 0, time.UTC)
		end := now.Add(30 * 24 * time.Hour)
		for _, tt := range []struct {
			name   string
			row    Subscription
			manage string
		}{
			{
				name:   "Should entitle an active Stripe subscription",
				row:    Subscription{Source: SourceStripe, PriceID: "monthly", Status: "active", CurrentPeriodEnd: end},
				manage: remoteproto.SubscriptionManageStripePortal,
			},
			{
				name: "Should entitle an active App Store subscription",
				row: Subscription{Source: SourceApple, Status: StoreActive, StoreStatus: StoreActive,
					CurrentPeriodEnd: end, Interval: "month"},
				manage: remoteproto.SubscriptionManageStore,
			},
			{
				name: "Should entitle a Google Play subscription in grace",
				row: Subscription{Source: SourceGooglePlay, Status: StoreGrace, StoreStatus: StoreGrace,
					CurrentPeriodEnd: end, Interval: "year"},
				manage: remoteproto.SubscriptionManageStore,
			},
			{
				name:   "Should entitle a complimentary grant",
				row:    Subscription{Source: SourceComplimentary, Status: "active", EndsAt: end},
				manage: remoteproto.SubscriptionManageNone,
			},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				if !tt.row.Entitled("monthly", "yearly", now) {
					t.Fatalf("Entitled(%+v) = false", tt.row)
				}
				status := BillingStatus([]Subscription{tt.row}, "monthly", "yearly", now)
				view := status.AccountSubscription()
				if status.Plan != Pro || view == nil || view.Source != tt.row.Source || view.Manage != tt.manage {
					t.Fatalf("billing status = %+v, subscription = %+v", status, view)
				}
			})
		}
	})

	t.Run("Should end store access at the period end and refuse hosted routes on Free (UT-023)", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 12, 12, 18, 0, 0, 0, time.UTC)
		end := now.Add(time.Hour)
		retry := Subscription{Source: SourceGooglePlay, Status: StoreBillingRetry, StoreStatus: StoreBillingRetry,
			CurrentPeriodEnd: end}
		if !retry.Entitled("", "", now) {
			t.Fatal("billing_retry with the store entitlement active was not entitled")
		}
		canceled := Subscription{Source: SourceGooglePlay, Status: StoreCancelled, StoreStatus: StoreCancelled,
			CurrentPeriodEnd: end, CancelAtPeriodEnd: true}
		if !canceled.Entitled("", "", end.Add(-time.Second)) {
			t.Fatal("canceled store subscription lost access before current_period_end")
		}
		if canceled.Entitled("", "", end) {
			t.Fatal("canceled store subscription kept access at current_period_end")
		}
		for _, status := range []string{StoreExpired, StorePaused, StoreRefunded} {
			row := Subscription{Source: SourceGooglePlay, Status: status, StoreStatus: status, CurrentPeriodEnd: end}
			if row.Entitled("", "", now) {
				t.Fatalf("store status %s was entitled", status)
			}
		}
		lapsed := BillingStatus([]Subscription{canceled}, "monthly", "yearly", end)
		if lapsed.Plan != Free || lapsed.AccountSubscription() != nil {
			t.Fatalf("lapsed store plan = %+v", lapsed)
		}
		if slices.Contains(GrantRoutes(lapsed.Plan), remoteproto.RouteCloud) {
			t.Fatal("Free plan still grants hosted routes")
		}
	})

	t.Run("Should keep a sandbox-blocked store row without Pro (UT-024)", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 12, 12, 18, 0, 0, 0, time.UTC)
		row := Subscription{Source: SourceApple, Status: StatusSandboxBlocked, StoreStatus: StoreActive,
			StoreEnvironment: StoreSandbox, CurrentPeriodEnd: now.Add(time.Hour)}
		if row.Entitled("", "", now) || ActiveStoreSource([]Subscription{row}, now) != "" {
			t.Fatal("a sandbox-blocked store row was entitled")
		}
	})
}
