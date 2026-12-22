// SPDX-License-Identifier: FSL-1.1-MIT

package billing

import (
	"encoding/json/jsontext"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/cloud/plan"
)

func TestStoreRows(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 12, 18, 0, 0, 0, time.UTC)
	expires := now.Add(365 * 24 * time.Hour)
	subscriber := func(item SubscriberSubscription, product string) Subscriber {
		return Subscriber{RequestDateMs: now.UnixMilli(), Subscriber: SubscriberBody{
			Entitlements: map[string]SubscriberEntitlement{
				RevenueCatEntitlement: {ExpiresDate: &expires, ProductIdentifier: product},
			},
			Subscriptions: map[string]SubscriberSubscription{product: item},
		}}
	}

	t.Run("Should map an App Store annual purchase to an entitled apple row (UT-020)", func(t *testing.T) {
		t.Parallel()
		sub := subscriber(SubscriberSubscription{ExpiresDate: &expires, Store: "app_store"}, StoreProductAnnual)
		rows := storeRows(sub, true, now)
		if len(rows) != 1 {
			t.Fatalf("rows = %+v, want one apple row", rows)
		}
		row := rows[0]
		if row.Source != plan.SourceApple || row.Interval != "year" || row.StoreStatus != plan.StoreActive ||
			row.StoreEnvironment != plan.StoreProduction || !row.CurrentPeriodEnd.Equal(expires) ||
			!row.RevenueCatSyncedAt.Equal(now) || !row.Entitled("", "", now) {
			t.Fatalf("apple row = %+v", row)
		}
	})

	t.Run("Should map a Google Play base plan product to its interval", func(t *testing.T) {
		t.Parallel()
		product := StoreProductMonthly + ":monthly-base"
		sub := subscriber(SubscriberSubscription{ExpiresDate: &expires, Store: "play_store"}, product)
		rows := storeRows(sub, true, now)
		if len(rows) != 1 || rows[0].Source != plan.SourceGooglePlay || rows[0].Interval != "month" {
			t.Fatalf("rows = %+v, want one monthly google_play row", rows)
		}
	})

	t.Run("Should entitle a sandbox purchase only while the sandbox rule is on (UT-024)", func(t *testing.T) {
		t.Parallel()
		sub := subscriber(SubscriberSubscription{ExpiresDate: &expires, Store: "app_store", IsSandbox: true},
			StoreProductMonthly)
		on := storeRows(sub, true, now)
		if len(on) != 1 || on[0].StoreEnvironment != plan.StoreSandbox || !on[0].Entitled("", "", now) {
			t.Fatalf("sandbox rule on: rows = %+v", on)
		}
		off := storeRows(sub, false, now)
		if len(off) != 1 || off[0].Status != plan.StatusSandboxBlocked || off[0].StoreStatus != plan.StoreActive ||
			off[0].Entitled("", "", now) {
			t.Fatalf("sandbox rule off: rows = %+v", off)
		}
	})

	t.Run("Should expire a store row when RevenueCat removed the Pro entitlement", func(t *testing.T) {
		t.Parallel()
		sub := subscriber(SubscriberSubscription{ExpiresDate: &expires, Store: "app_store"}, StoreProductMonthly)
		sub.Subscriber.Entitlements = nil
		rows := storeRows(sub, true, now)
		if len(rows) != 1 || rows[0].StoreStatus != plan.StoreExpired || rows[0].Entitled("", "", now) {
			t.Fatalf("rows = %+v, want one expired row", rows)
		}
	})

	t.Run("Should keep a scheduled Google Play pause entitled until the paid period ends", func(t *testing.T) {
		t.Parallel()
		resume := expires.Add(30 * 24 * time.Hour)
		sub := subscriber(SubscriberSubscription{
			ExpiresDate: &expires, AutoResumeDate: &resume, Store: "play_store",
		}, StoreProductMonthly)
		before := storeRows(sub, true, now)
		if len(before) != 1 || before[0].StoreStatus != plan.StoreActive || !before[0].Entitled("", "", now) {
			t.Fatalf("before the pause: rows = %+v", before)
		}
		paused := storeRows(sub, true, expires)
		if len(paused) != 1 || paused[0].StoreStatus != plan.StorePaused || paused[0].Entitled("", "", expires) {
			t.Fatalf("during the pause: rows = %+v", paused)
		}
	})

	t.Run("Should read the store transaction of both stores as a lookup key (UT-026)", func(t *testing.T) {
		t.Parallel()
		for _, tt := range []struct {
			name, raw string
			want      []string
		}{
			{name: "Should read an App Store number", raw: `1000000652379790`, want: []string{"1000000652379790"}},
			{name: "Should read a first Google Play order", raw: `"GPA.6801-7988"`, want: []string{"GPA.6801-7988"}},
			{
				name: "Should add the original order of a Google Play renewal", raw: `"GPA.6801-7988..5"`,
				want: []string{"GPA.6801-7988..5", "GPA.6801-7988"},
			},
			{name: "Should ignore null", raw: `null`},
			{name: "Should ignore a missing value"},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				item := SubscriberSubscription{StoreTransactionID: jsontext.Value(tt.raw)}
				if got := item.transactionIDs(); !slices.Equal(got, tt.want) {
					t.Fatalf("transaction IDs = %q, want %q", got, tt.want)
				}
			})
		}
	})

	t.Run("Should read the original transaction only when the subscriber shows it (UT-026)", func(t *testing.T) {
		t.Parallel()
		first, renewed := now, now.Add(30*24*time.Hour)
		for _, tt := range []struct {
			name, store, raw, want string
			purchased              *time.Time
		}{
			{
				name: "Should read the first App Store period", store: "app_store", raw: `1000000652379790`,
				purchased: &first, want: "1000000652379790",
			},
			{
				name: "Should skip an App Store renewal", store: "app_store", raw: `1000000652379791`,
				purchased: &renewed,
			},
			{name: "Should skip an App Store period with no dates", store: "app_store", raw: `1000000652379790`},
			{
				name: "Should read the order of a Google Play renewal", store: "play_store", raw: `"GPA.6801-7988..5"`,
				purchased: &renewed, want: "GPA.6801-7988",
			},
			{name: "Should ignore a missing transaction", store: "play_store", purchased: &first},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				item := SubscriberSubscription{
					Store: tt.store, StoreTransactionID: jsontext.Value(tt.raw),
					PurchaseDate: tt.purchased, OriginalPurchaseDate: &first,
				}
				if got := item.originalTransactionID(); got != tt.want {
					t.Fatalf("original transaction ID = %q, want %q", got, tt.want)
				}
			})
		}
	})

	t.Run("Should skip family-shared and unknown products", func(t *testing.T) {
		t.Parallel()
		shared := subscriber(SubscriberSubscription{
			ExpiresDate: &expires, Store: "app_store", OwnershipType: "FAMILY_SHARED",
		}, StoreProductMonthly)
		unknown := subscriber(SubscriberSubscription{ExpiresDate: &expires, Store: "app_store"}, "other_product")
		for name, sub := range map[string]Subscriber{"shared": shared, "unknown": unknown} {
			if rows := storeRows(sub, true, now); len(rows) != 0 {
				t.Fatalf("%s rows = %+v, want none", name, rows)
			}
		}
	})
}
