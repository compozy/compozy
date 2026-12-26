// SPDX-License-Identifier: FSL-1.1-MIT

//go:build integration

package api_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/compozy/compozy/internal/cloud"
	"github.com/compozy/compozy/internal/cloud/billing"
	"github.com/compozy/compozy/internal/cloud/observe"
	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/testutil/remotetest"
)

const (
	revenueCatWebhookPath   = "/v1/billing/revenuecat-webhook"
	storePurchaseIntentPath = "/v1/billing/store-purchase-intent"
	storeSyncPath           = "/v1/billing/store-sync"
	checkoutPath            = "/v1/billing/checkout"
	overlapMailSubject      = "Your Compozy Pro web subscription was canceled"
)

func newStoreBillingFixture(
	t *testing.T, configure func(*cloud.Config),
) (authFixture, *remotetest.StripeFixture, *remotetest.RevenueCatFixture) {
	t.Helper()
	var revenueCat *remotetest.RevenueCatFixture
	f, stripe := newBillingFixture(t, func(cfg *cloud.Config) {
		revenueCat = remotetest.StartRevenueCat(t, cfg.Now, true)
		cfg.RevenueCat = revenueCat.Client
		if configure != nil {
			configure(cfg)
		}
	})
	f.cfg.RevenueCat = revenueCat.Client
	return f, stripe, revenueCat
}

func appStorePurchase(now time.Time) remotetest.RevenueCatPurchase {
	return remotetest.RevenueCatPurchase{
		Store: "app_store", Product: billing.StoreProductMonthly, Expires: now.Add(30 * 24 * time.Hour),
	}
}

func sendRevenueCatEvent(ctx context.Context, f authFixture, authorization string, body []byte) (int, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.replica.Server.URL+revenueCatWebhookPath,
		bytes.NewReader(body))
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Authorization", authorization)
	response, err := f.replica.Server.Client().Do(req)
	if err != nil {
		return 0, "", err
	}
	result, err := io.ReadAll(response.Body)
	return response.StatusCode, string(result), errors.Join(err, response.Body.Close())
}

func deliverRevenueCatEvent(t *testing.T, f authFixture, body []byte) {
	t.Helper()
	status, response, err := sendRevenueCatEvent(t.Context(), f, remotetest.RevenueCatWebhookAuthorization, body)
	if err != nil || status != http.StatusOK || response != "{}" {
		t.Fatalf("RevenueCat event: HTTP %d %s: %v", status, response, err)
	}
}

func storeTombstone(transaction string) string {
	sum := sha256.Sum256([]byte(transaction))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func TestCloudStoreBilling(t *testing.T) {
	t.Parallel()

	t.Run("Should restore only verifiable grants and end them on account deletion", func(t *testing.T) {
		t.Parallel()
		f, _, _ := newStoreBillingFixture(t, nil)
		owner := newBillingDevice(t, f, "grant-restore@example.test")
		db := f.replica.App.Store
		now := f.clock.Now().Truncate(time.Microsecond)
		point := now.Add(-time.Hour)
		if _, err := db.BeginRestore(t.Context(), point, now); err != nil {
			t.Fatal(err)
		}
		grant := func(id int64, actor string, details map[string]any) store.ArchivedEvent {
			return store.ArchivedEvent{
				ID: id, Type: "complimentary_pro_granted", AccountID: owner.account,
				Actor: actor, Details: details, At: point.Add(time.Duration(id) * time.Second),
			}
		}
		end := now.Add(time.Hour).Format(time.RFC3339Nano)
		const admin = "admin:operator"
		events := []store.ArchivedEvent{
			grant(101, admin, nil),
			grant(102, admin, map[string]any{"ends_at": end}),
			grant(103, admin, map[string]any{"subscription_id": "csub_invalid", "ends_at": "invalid"}),
			grant(104, "system", map[string]any{"subscription_id": "csub_system", "ends_at": end}),
			grant(105, admin, map[string]any{"subscription_id": "csub_valid", "ends_at": end}),
			{ID: 106, Type: "account_deletion_started", AccountID: owner.account, Actor: "system",
				At: point.Add(106 * time.Second)},
			grant(107, admin, map[string]any{"subscription_id": "csub_late", "ends_at": end}),
		}
		for range 2 {
			if err := db.ApplyRestore(t.Context(), point, now, 107, events); err != nil {
				t.Fatal(err)
			}
		}
		assertAuthRow(t, f, "SELECT count(*) FROM subscriptions WHERE source = 'complimentary'", 1)
		assertAuthRow(t, f, "SELECT count(*) FROM security_events WHERE type = 'cloud_restore_grant_skipped'", 4)
		assertAuthRow(t, f, `SELECT count(*) FROM security_events WHERE type = 'cloud_restore_grant_skipped'
			AND details_json = '{"event_id": 101}'::jsonb`, 1)
		var ended time.Time
		err := f.conn.QueryRow(t.Context(), "SELECT ends_at FROM subscriptions WHERE id = 'csub_valid'").Scan(&ended)
		if err != nil || !ended.Equal(events[5].At) {
			t.Fatalf("restored grant ended at %v, want %v (%v)", ended, events[5].At, err)
		}
	})

	t.Run("Should reconcile live archived purchases and report missing accounts in order", func(t *testing.T) {
		t.Parallel()
		f, stripe, revenueCat := newStoreBillingFixture(t, nil)
		live := newBillingDevice(t, f, "archived-live@example.test")
		deleting := newBillingDevice(t, f, "archived-deleting@example.test")
		revenueCat.Put(live.account, appStorePurchase(f.clock.Now()))
		stripe.Put(proStripeSub(f.clock.Now(), "sub_missing", "acc_stripe"))
		const purchase = "store_purchase_activated"
		events := []store.ArchivedEvent{
			{AccountID: live.account, Type: purchase},
			{AccountID: deleting.account, Type: purchase},
			{AccountID: deleting.account, Type: "account_deletion_started"},
			{AccountID: "acc_deleted", Type: "account_deleted"},
			{AccountID: "acc_deleted", Type: purchase},
			{AccountID: "acc_stripe", Type: "device_revoked"},
			{AccountID: "acc_store", Type: purchase},
			{AccountID: "acc_store", Type: "device_revoked"},
			{AccountID: "acc_archive", Type: "device_revoked"},
			{AccountID: "invalid", Type: purchase},
		}
		missing, err := f.replica.App.Billing.ReplayStoreAfterRestore(t.Context(), events)
		want := []store.MissingRestoreAccount{
			{AccountID: "acc_archive", Source: "archive"},
			{AccountID: "acc_store", Source: "store_archive"},
			{AccountID: "acc_stripe", SubscriptionID: "sub_missing", Source: "stripe"},
		}
		if err != nil || !slices.Equal(missing, want) {
			t.Fatalf("missing accounts = %+v, want %+v (%v)", missing, want, err)
		}
		assertAuthRow(t, f, "SELECT count(*) FROM subscriptions WHERE source = 'apple'", 1)
		for _, event := range events {
			wantReads := 0
			if event.AccountID == live.account {
				wantReads = 1
			}
			if reads := revenueCat.Reads(event.AccountID); reads != wantReads {
				t.Fatalf("subscriber reads for %s = %d, want %d", event.AccountID, reads, wantReads)
			}
		}
	})

	t.Run("Should refresh a mobile account after restore without a subscription or intent", func(t *testing.T) {
		t.Parallel()
		f, _, revenueCat := newStoreBillingFixture(t, nil)
		owner := newBillingDevice(t, f, "mobile-restore@example.test")
		f.db.Exec(t, "UPDATE %s.devices SET kind = 'mobile' WHERE id = $1", owner.id)
		revenueCat.Put(owner.account, appStorePurchase(f.clock.Now()))
		revenueCat.Fail(true)
		if _, err := f.replica.App.Billing.ReplayStoreAfterRestore(t.Context(), nil); err == nil {
			t.Fatal("the restore ignored a failed subscriber lookup")
		}
		revenueCat.Fail(false)
		for range 2 {
			if _, err := f.replica.App.Billing.ReplayStoreAfterRestore(t.Context(), nil); err != nil {
				t.Fatal(err)
			}
		}
		assertAuthRow(t, f, "SELECT count(*) FROM subscriptions WHERE source = 'apple'", 1)
		assertAuthRow(t, f, "SELECT count(*) FROM security_events WHERE type = 'store_purchase_activated'", 1)
	})

	t.Run("Should apply a store purchase once after a failed subscriber fetch (UT-020, IT-010)", func(t *testing.T) {
		// Business Rule 10: a failed fetch records nothing, so RevenueCat retries the same event.
		t.Parallel()
		f, _, revenueCat := newStoreBillingFixture(t, nil)
		owner := newBillingDevice(t, f, "store-purchase@example.test")
		purchase := appStorePurchase(f.clock.Now())
		purchase.Product = billing.StoreProductAnnual
		revenueCat.Put(owner.account, purchase)
		body := remotetest.RevenueCatEvent("evt_rc_initial", "INITIAL_PURCHASE", owner.account, "APP_STORE",
			"otid_initial", nil)
		if status, _, err := sendRevenueCatEvent(t.Context(), f, "Bearer wrong", body); err != nil ||
			status != http.StatusUnauthorized {
			t.Fatalf("bad webhook secret: HTTP %d: %v", status, err)
		}
		revenueCat.Fail(true)
		if status, _, err := sendRevenueCatEvent(
			t.Context(),
			f,
			remotetest.RevenueCatWebhookAuthorization,
			body,
		); err != nil ||
			status != http.StatusInternalServerError {
			t.Fatalf("failed subscriber fetch: HTTP %d: %v", status, err)
		}
		assertAuthRow(t, f, "SELECT count(*) FROM revenuecat_events", 0)
		if account := billingAccount(t, f, owner); account.Plan != "free" {
			t.Fatalf("failed fetch changed the plan: %+v", account.AccountPlan)
		}
		revenueCat.Fail(false)
		deliverRevenueCatEvent(t, f, body)
		account := billingAccount(t, f, owner)
		if account.Plan != "pro" || account.Subscription == nil || account.Subscription.Source != "apple" ||
			account.Subscription.Interval == nil || *account.Subscription.Interval != "year" ||
			account.Subscription.Manage != remoteproto.SubscriptionManageStore {
			t.Fatalf("store purchase plan = %+v", account.AccountPlan)
		}
		assertAuthRow(t, f, "SELECT count(*) FROM revenuecat_events WHERE applied_at IS NOT NULL", 1)
		assertAuthRow(t, f, `SELECT count(*) FROM subscriptions
			WHERE source = 'apple' AND store_original_transaction_id = 'otid_initial'`, 1)
		reads := revenueCat.Reads(owner.account)
		deliverRevenueCatEvent(t, f, body)
		if revenueCat.Reads(owner.account) != reads {
			t.Fatal("a repeated applied event fetched the subscriber again")
		}
		assertAuthRow(t, f, "SELECT count(*) FROM subscriptions WHERE source = 'apple'", 1)
	})

	t.Run(
		"Should refuse Stripe checkout during a store intent or store Pro (UT-022, IT-011, IT-027)",
		func(t *testing.T) {
			// Business Rule 11: the intent closes open Stripe checkouts before the store sheet opens.
			t.Parallel()
			f, stripe, revenueCat := newStoreBillingFixture(t, nil)
			owner := newBillingDevice(t, f, "store-intent@example.test")
			remoteCloudRequest(
				t,
				f,
				owner,
				http.MethodPost,
				checkoutPath,
				remoteproto.CheckoutRequest{Interval: "month"},
			).
				expect(t, http.StatusOK, "checkout.stripe.com")
			remoteCloudRequest(t, f, owner, http.MethodPost, storePurchaseIntentPath, map[string]any{}).
				expect(t, http.StatusOK, `"allowed":true`)
			if checkouts := stripe.Checkouts(); len(checkouts) != 1 || checkouts[0].Status != "expired" {
				t.Fatalf("store purchase intent left a payable Stripe checkout: %+v", checkouts)
			}
			remoteCloudRequest(
				t,
				f,
				owner,
				http.MethodPost,
				checkoutPath,
				remoteproto.CheckoutRequest{Interval: "year"},
			).
				expect(t, http.StatusConflict, `"source":"store_pending"`)
			if len(stripe.Checkouts()) != 1 {
				t.Fatal("checkout opened a Stripe session during a store purchase intent")
			}
			revenueCat.Put(owner.account, remotetest.RevenueCatPurchase{
				Store: "play_store", Product: billing.StoreProductMonthly + ":monthly",
				Expires: f.clock.Now().Add(30 * 24 * time.Hour),
			})
			remoteCloudRequest(t, f, owner, http.MethodPost, storeSyncPath, map[string]any{}).
				expect(t, http.StatusOK, `"source":"google_play"`)
			assertAuthRow(t, f, "SELECT count(*) FROM store_purchase_intents", 0)
			remoteCloudRequest(
				t,
				f,
				owner,
				http.MethodPost,
				checkoutPath,
				remoteproto.CheckoutRequest{Interval: "year"},
			).
				expect(t, http.StatusConflict, `"source":"google_play"`)
			remoteCloudRequest(
				t,
				f,
				owner,
				http.MethodPost,
				checkoutPath,
				remoteproto.CheckoutRequest{Interval: "year"},
			).
				expect(t, http.StatusConflict, "You already have Pro through Google Play.")
			reply := remoteCloudRequest(t, f, owner, http.MethodPost, storePurchaseIntentPath, map[string]any{})
			reply.expect(t, http.StatusOK, `"allowed":false`)
			reply.expect(t, http.StatusOK, `"source":"google_play"`)
		},
	)

	t.Run(
		"Should cancel Stripe with a prorated refund when a store purchase overlaps (UT-025, IT-012)",
		func(t *testing.T) {
			// Decision D4: the store stays, and the side effects run once through an idempotent job.
			t.Parallel()
			resend := remotetest.StartResend(t)
			f, stripe, revenueCat := newStoreBillingFixture(t, func(cfg *cloud.Config) { cfg.Email = resend.Client })
			owner := newBillingDevice(t, f, "store-overlap@example.test")
			now := f.clock.Now()
			sub := proStripeSub(now, "sub_overlap", owner.account)
			sub.Invoices = []remotetest.StripeInvoice{
				{ID: "in_overlap", Reason: "subscription_create", Price: sub.Price, PaidAt: now.AddDate(0, 0, -10)},
			}
			stripe.Put(sub)
			deliverStripeEvent(t, f, "evt_overlap_paid", "invoice.paid", sub.ID)
			revenueCat.Put(owner.account, appStorePurchase(now))
			deliverRevenueCatEvent(t, f, remotetest.RevenueCatEvent("evt_overlap_store", "INITIAL_PURCHASE",
				owner.account, "APP_STORE", "otid_overlap", nil))
			if account := billingAccount(t, f, owner); account.Plan != "pro" || account.Subscription.Source != "apple" {
				t.Fatalf("overlap plan = %+v", account.AccountPlan)
			}
			if err := f.replica.App.Billing.ReconcileAccount(t.Context(), owner.account); err != nil {
				t.Fatal(err)
			}
			rows, err := f.replica.App.Store.AccountStoreSubscriptions(t.Context(), owner.account)
			if err != nil || len(rows) != 1 {
				t.Fatalf("store rows = %+v: %v", rows, err)
			}
			assertAuthRow(t, f, fmt.Sprintf(`SELECT count(*) FROM billing_jobs
			WHERE kind = 'stripe_overlap_cancel' AND key = '%s:%s:%s'`, owner.account, sub.ID, rows[0].ID), 1)
			assertAuthRow(t, f, "SELECT count(*) FROM billing_jobs", 1)
			for range 2 {
				if err := f.replica.App.Billing.RunBillingJobs(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			deletes, refunds := stripe.DeletionCalls()
			// The invoice paid 375 days, and 365 are left: 7999 * 365 / 375, rounded down.
			amount := refunds["overlap_refund_sub_overlap_inpay_in_overlap"].Get("amount")
			if len(deletes) != 1 || deletes[0] != sub.ID || len(refunds) != 1 || amount != "7785" {
				t.Fatalf("Stripe calls: cancels %v, refunds %v", deletes, refunds)
			}
			stripeRow, err := f.replica.App.Store.BillingSubscription(t.Context(), sub.ID)
			if err != nil || stripeRow.Status != "canceled" || stripeRow.CancelAtPeriodEnd {
				t.Fatalf("Stripe row after overlap = %+v: %v", stripeRow, err)
			}
			assertAuthRow(t, f, "SELECT count(*) FROM billing_jobs WHERE state = 'done'", 1)
			mails := slices.DeleteFunc(resend.Messages(), func(m remotetest.ResendMessage) bool {
				return m.Subject != "Your Compozy Pro web subscription was canceled"
			})
			if len(mails) != 1 || !slices.Equal(mails[0].Recipients, []string{"store-overlap@example.test"}) {
				t.Fatalf("overlap emails = %+v", mails)
			}
			if account := billingAccount(t, f, owner); account.Plan != "pro" || account.Subscription.Source != "apple" {
				t.Fatalf("plan after overlap = %+v", account.AccountPlan)
			}
		},
	)

	t.Run("Should apply concurrent duplicate Stripe and RevenueCat webhooks once each (IT-026)", func(t *testing.T) {
		// Safety Invariant 15: billing writers serialize on the account row.
		t.Parallel()
		f, stripe, revenueCat := newStoreBillingFixture(t, nil)
		owner := newBillingDevice(t, f, "store-race@example.test")
		now := f.clock.Now()
		sub := proStripeSub(now, "sub_race", owner.account)
		stripe.Put(sub)
		revenueCat.Put(owner.account, appStorePurchase(now))
		stripeBody := stripeEventBody("evt_race_stripe", stripeSubCreated, sub.ID)
		storeBody := remotetest.RevenueCatEvent("evt_race_store", "INITIAL_PURCHASE", owner.account, "APP_STORE",
			"otid_race", nil)
		failures := make(chan error, 4)
		var group sync.WaitGroup
		for range 2 {
			group.Go(func() {
				status, body, err := sendStripeEvent(t.Context(), f.replica, f.clock.Now(), stripeBody)
				if err == nil && status != http.StatusNoContent {
					err = fmt.Errorf("Stripe webhook: HTTP %d %s", status, body)
				}
				failures <- err
			})
			group.Go(func() {
				status, body, err := sendRevenueCatEvent(t.Context(), f, remotetest.RevenueCatWebhookAuthorization,
					storeBody)
				if err == nil && status != http.StatusOK {
					err = fmt.Errorf("RevenueCat webhook: HTTP %d %s", status, body)
				}
				failures <- err
			})
		}
		group.Wait()
		close(failures)
		for err := range failures {
			if err != nil {
				t.Fatal(err)
			}
		}
		assertAuthRow(t, f, "SELECT count(*) FROM revenuecat_events WHERE applied_at IS NOT NULL", 1)
		assertAuthRow(t, f, "SELECT count(*) FROM subscriptions WHERE source = 'apple'", 1)
		assertAuthRow(t, f, "SELECT count(*) FROM billing_jobs WHERE kind = 'stripe_overlap_cancel'", 1)
		if account := billingAccount(t, f, owner); account.Plan != "pro" || account.Subscription.Source != "apple" {
			t.Fatalf("plan after concurrent webhooks = %+v", account.AccountPlan)
		}
	})

	t.Run("Should reach the same plan and one overlap job for every webhook order (IT-026)", func(t *testing.T) {
		t.Parallel()
		for _, storeFirst := range []bool{true, false} {
			t.Run(fmt.Sprintf("Should apply the store webhook first: %v", storeFirst), func(t *testing.T) {
				t.Parallel()
				f, stripe, revenueCat := newStoreBillingFixture(t, nil)
				owner := newBillingDevice(t, f, "store-order@example.test")
				sub := proStripeSub(f.clock.Now(), "sub_order", owner.account)
				stripe.Put(sub)
				revenueCat.Put(owner.account, appStorePurchase(f.clock.Now()))
				deliveries := []func(){
					func() {
						deliverRevenueCatEvent(t, f, remotetest.RevenueCatEvent("evt_order_store", "INITIAL_PURCHASE",
							owner.account, "APP_STORE", "otid_order", nil))
					},
					func() { deliverStripeEvent(t, f, "evt_order_stripe", stripeSubCreated, sub.ID) },
				}
				if !storeFirst {
					slices.Reverse(deliveries)
				}
				for _, deliver := range slices.Concat(deliveries, deliveries) {
					deliver()
				}
				assertAuthRow(t, f, "SELECT count(*) FROM subscriptions", 2)
				assertAuthRow(t, f, "SELECT count(*) FROM billing_jobs WHERE kind = 'stripe_overlap_cancel'", 1)
				if account := billingAccount(t, f, owner); account.Plan != "pro" ||
					account.Subscription.Source != "apple" {
					t.Fatalf("plan = %+v", account.AccountPlan)
				}
			})
		}
	})

	t.Run("Should tombstone a deleted account's store row and re-attach it on restore (UT-026, IT-013, IT-034)",
		func(t *testing.T) {
			// Decision D5 and Safety Invariant 16: one live account owns a store row.
			t.Parallel()
			f, _, revenueCat := newStoreBillingFixture(t, nil)
			const (
				firstAddress = "store-first@example.test"
				transaction  = "1000000652379790"
			)
			first := newBillingDevice(t, f, firstAddress)
			now := f.clock.Now()
			purchase := appStorePurchase(now)
			purchase.Transaction = int64(1000000652379790)
			revenueCat.Put(first.account, purchase)
			deliverRevenueCatEvent(t, f, remotetest.RevenueCatEvent("evt_first_buy", "INITIAL_PURCHASE",
				first.account, "APP_STORE", transaction, nil))
			f.db.Exec(t, `INSERT INTO %s.store_purchase_intents (account_id, created_at, expires_at)
				VALUES ($1, $2, $3)`, first.account, now, now.Add(billing.StorePurchaseIntentTTL))
			reply := remoteCloudRequest(t, f, first, http.MethodDelete, cloudAccountPath,
				remoteproto.AccountDeleteRequest{ConfirmEmail: firstAddress})
			reply.expect(t, http.StatusAccepted, `"store_subscription_active":"apple"`)
			reply.expect(t, http.StatusAccepted, `"subscription_cancelled":false`)
			awaitDeletionSweep(t, f, func() bool { return slices.Contains(revenueCat.Deletes(), first.account) })
			tombstone := storeTombstone(transaction)
			assertAuthRow(t, f, fmt.Sprintf(`SELECT count(*) FROM subscriptions
				WHERE account_id IS NULL AND store_original_transaction_id = '%s'`, tombstone), 1)
			assertAuthRow(t, f, "SELECT count(*) FROM store_purchase_intents", 0)
			deliverRevenueCatEvent(t, f, remotetest.RevenueCatEvent("evt_first_renew", "RENEWAL",
				first.account, "APP_STORE", transaction, nil))
			assertAuthRow(t, f, "SELECT count(*) FROM subscriptions WHERE account_id IS NULL", 1)

			second := newBillingDevice(t, f, "store-second@example.test")
			revenueCat.Put(second.account, purchase)
			remoteCloudRequest(t, f, second, http.MethodPost, storeSyncPath, map[string]any{}).
				expect(t, http.StatusOK, `"source":"apple"`)
			owned := fmt.Sprintf(`SELECT count(*) FROM subscriptions WHERE account_id = '%s'
				AND store_original_transaction_id = '%s' AND store_status = 'active'`, second.account, transaction)
			assertAuthRow(t, f, "SELECT count(*) FROM subscriptions", 1)
			assertAuthRow(t, f, owned, 1)
			deliverRevenueCatEvent(t, f, remotetest.RevenueCatTransfer("evt_restore",
				[]string{first.account}, []string{second.account}))
			assertAuthRow(t, f, "SELECT count(*) FROM subscriptions", 1)
			assertAuthRow(t, f, owned, 1)
			if account := billingAccount(
				t,
				f,
				second,
			); account.Plan != "pro" ||
				account.Subscription.Source != "apple" {
				t.Fatalf("restored plan = %+v", account.AccountPlan)
			}

			third := newBillingDevice(t, f, "store-third@example.test")
			revenueCat.Put(third.account, purchase)
			remoteCloudRequest(t, f, third, http.MethodPost, storeSyncPath, map[string]any{}).
				expect(t, http.StatusOK, `"plan":"free"`)
			assertAuthRow(t, f, "SELECT count(*) FROM subscriptions", 1)
			assertAuthRow(t, f, owned, 1)
		})

	t.Run("Should keep the identity of a purchase that no webhook reported", func(t *testing.T) {
		// Business Rule 14: the owner can delete the account after a sync and before the first webhook.
		t.Parallel()
		for _, tt := range []struct {
			name, source, transaction string
			purchase                  func(now time.Time) remotetest.RevenueCatPurchase
		}{
			{
				name: "Should save the first App Store transaction", source: "apple", transaction: "1000000652379790",
				purchase: func(now time.Time) remotetest.RevenueCatPurchase {
					purchase := appStorePurchase(now)
					purchase.Purchased, purchase.FirstPurchased = now, now
					purchase.Transaction = int64(1000000652379790)
					return purchase
				},
			},
			{
				name: "Should save the order of a Google Play renewal", source: "google_play", transaction: "GPA.6801-7988",
				purchase: func(now time.Time) remotetest.RevenueCatPurchase {
					purchase := appStorePurchase(now)
					purchase.Store, purchase.Transaction = "play_store", "GPA.6801-7988..5"
					return purchase
				},
			},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				f, _, revenueCat := newStoreBillingFixture(t, nil)
				const firstAddress = "store-synced@example.test"
				first, second := newBillingDevice(
					t,
					f,
					firstAddress,
				), newBillingDevice(
					t,
					f,
					"store-again@example.test",
				)
				purchase := tt.purchase(f.clock.Now())
				revenueCat.Put(first.account, purchase)
				remoteCloudRequest(t, f, first, http.MethodPost, storeSyncPath, map[string]any{}).
					expect(t, http.StatusOK, fmt.Sprintf(`"source":%q`, tt.source))
				remoteCloudRequest(t, f, first, http.MethodDelete, cloudAccountPath,
					remoteproto.AccountDeleteRequest{ConfirmEmail: firstAddress}).
					expect(t, http.StatusAccepted, "store_subscription_active")
				awaitDeletionSweep(t, f, func() bool { return slices.Contains(revenueCat.Deletes(), first.account) })
				assertAuthRow(t, f, fmt.Sprintf(`SELECT count(*) FROM subscriptions
					WHERE account_id IS NULL AND store_original_transaction_id = '%s'`, storeTombstone(tt.transaction)), 1)

				revenueCat.Put(second.account, purchase)
				remoteCloudRequest(t, f, second, http.MethodPost, storeSyncPath, map[string]any{}).
					expect(t, http.StatusOK, fmt.Sprintf(`"source":%q`, tt.source))
				assertAuthRow(t, f, "SELECT count(*) FROM subscriptions", 1)
				assertAuthRow(t, f, fmt.Sprintf(`SELECT count(*) FROM subscriptions WHERE account_id = '%s'
					AND store_original_transaction_id = '%s'`, second.account, tt.transaction), 1)
			})
		}
	})

	t.Run("Should keep the transaction the webhook reports over the one a sync derives", func(t *testing.T) {
		// Business Rule 14: the tombstone of the deleted account holds the confirmed transaction.
		t.Parallel()
		f, _, revenueCat := newStoreBillingFixture(t, nil)
		const address = "store-derived@example.test"
		owner := newBillingDevice(t, f, address)
		purchase := appStorePurchase(f.clock.Now())
		purchase.Purchased, purchase.FirstPurchased = f.clock.Now(), f.clock.Now()
		purchase.Transaction = int64(1000000652379790)
		revenueCat.Put(owner.account, purchase)
		remoteCloudRequest(t, f, owner, http.MethodPost, storeSyncPath, map[string]any{}).
			expect(t, http.StatusOK, `"source":"apple"`)
		const saved = "SELECT count(*) FROM subscriptions WHERE store_original_transaction_id = '%s'"
		assertAuthRow(t, f, fmt.Sprintf(saved, "1000000652379790"), 1)
		deliverRevenueCatEvent(t, f, remotetest.RevenueCatEvent("evt_derived", "INITIAL_PURCHASE", owner.account,
			"APP_STORE", "1000000652370000", map[string]any{"expiration_at_ms": purchase.Expires.UnixMilli()}))
		assertAuthRow(t, f, fmt.Sprintf(saved, "1000000652370000"), 1)

		remoteCloudRequest(t, f, owner, http.MethodPost, storeSyncPath, map[string]any{}).
			expect(t, http.StatusOK, `"source":"apple"`)
		assertAuthRow(t, f, fmt.Sprintf(saved, "1000000652370000"), 1)
		assertAuthRow(t, f, "SELECT count(*) FROM subscriptions", 1)

		remoteCloudRequest(t, f, owner, http.MethodDelete, cloudAccountPath,
			remoteproto.AccountDeleteRequest{ConfirmEmail: address}).
			expect(t, http.StatusAccepted, "store_subscription_active")
		awaitDeletionSweep(t, f, func() bool { return slices.Contains(revenueCat.Deletes(), owner.account) })
		assertAuthRow(t, f, fmt.Sprintf(saved, storeTombstone("1000000652370000"))+" AND account_id IS NULL", 1)
		assertAuthRow(t, f, "SELECT count(*) FROM subscriptions", 1)
	})

	t.Run("Should change a confirmed transaction in a sync only for a new purchase", func(t *testing.T) {
		t.Parallel()
		for _, tt := range []struct {
			name, store, confirmed, want string
			first, next                  any
			renewal                      bool
		}{
			{
				name: "Should save a new App Store purchase after an expiry", store: "app_store",
				first: int64(1000000652370000), confirmed: "1000000652370000",
				next: int64(1000000652990000), want: "1000000652990000",
			},
			{
				name: "Should save a new Google Play order after an expiry", store: "play_store",
				first: "GPA.1111-2222", confirmed: "GPA.1111-2222", next: "GPA.3333-4444", want: "GPA.3333-4444",
			},
			{
				name: "Should keep the confirmed order of a Google Play renewal", store: "play_store",
				first: "GPA.5555-6666", confirmed: "GPA.1111-2222", next: "GPA.5555-6666..0", want: "GPA.1111-2222",
				renewal: true,
			},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				f, _, revenueCat := newStoreBillingFixture(t, nil)
				owner := newBillingDevice(t, f, "store-next@example.test")
				started := f.clock.Now()
				purchase := appStorePurchase(started)
				purchase.Store, purchase.Transaction = tt.store, tt.first
				purchase.Purchased, purchase.FirstPurchased = started, started
				revenueCat.Put(owner.account, purchase)
				deliverRevenueCatEvent(t, f, remotetest.RevenueCatEvent("evt_confirmed", "INITIAL_PURCHASE",
					owner.account, strings.ToUpper(tt.store), tt.confirmed,
					map[string]any{"expiration_at_ms": purchase.Expires.UnixMilli()}))
				const saved = `SELECT count(*) FROM subscriptions
					WHERE store_status = 'active' AND store_original_transaction_id = '%s'`
				assertAuthRow(t, f, fmt.Sprintf(saved, tt.confirmed), 1)

				// The first period lasts 30 days.
				later := started.Add(31 * 24 * time.Hour)
				next := appStorePurchase(later)
				next.Store, next.Transaction = tt.store, tt.next
				next.Purchased, next.FirstPurchased = later, later
				if tt.renewal {
					next.FirstPurchased = started
				}
				revenueCat.Put(owner.account, next)
				f.clock.Advance(later.Sub(started))
				if err := f.replica.App.Billing.ReconcileStore(t.Context()); err != nil {
					t.Fatal(err)
				}
				assertAuthRow(t, f, fmt.Sprintf(saved, tt.want), 1)
				assertAuthRow(t, f, "SELECT count(*) FROM subscriptions", 1)
			})
		}
	})

	t.Run("Should count sandbox entitlements and honor the sandbox kill switch (UT-024)", func(t *testing.T) {
		// Decision D3: sandbox purchases entitle any account unless the operator turns the rule off.
		t.Parallel()
		for _, entitles := range []bool{true, false} {
			t.Run(fmt.Sprintf("Should apply sandbox rule %v", entitles), func(t *testing.T) {
				t.Parallel()
				var revenueCat *remotetest.RevenueCatFixture
				f, _ := newBillingFixture(t, func(cfg *cloud.Config) {
					revenueCat = remotetest.StartRevenueCat(t, cfg.Now, entitles)
					cfg.RevenueCat = revenueCat.Client
				})
				owner := newBillingDevice(t, f, "store-sandbox@example.test")
				purchase := appStorePurchase(f.clock.Now())
				purchase.Sandbox = true
				revenueCat.Put(owner.account, purchase)
				remoteCloudRequest(t, f, owner, http.MethodPost, storeSyncPath, map[string]any{}).
					expect(t, http.StatusOK, "plan")
				assertAuthRow(t, f, "SELECT count(*) FROM subscriptions WHERE store_environment = 'sandbox'", 1)
				account := billingAccount(t, f, owner)
				if (account.Plan == "pro") != entitles {
					t.Fatalf("sandbox rule %v: plan = %+v", entitles, account.AccountPlan)
				}
				assertProAccounts(t, f, f.clock.Now(), entitles)
				assertProAccounts(t, f, purchase.Expires, false)
				if entitles {
					assertConversionMetric(t, f, observe.Sample{
						Name: "store_sandbox_entitlements_total", Labels: observe.Labels{"source": "apple"}, Value: 1,
					})
				}
			})
		}
	})
}

// assertProAccounts reads whether the operator metric counts the only account as Pro at a time.
func assertProAccounts(t *testing.T, f authFixture, at time.Time, counted bool) {
	t.Helper()
	gauges, err := f.replica.App.Store.OperationalGauges(
		t.Context(), at, remotetest.StripeMonthly, remotetest.StripeAnnual)
	if err != nil {
		t.Fatal(err)
	}
	for _, gauge := range gauges {
		if gauge.Name == "cloud_subscriptions_active" && gauge.Labels["plan"] == "pro" {
			if (gauge.Value == 1) != counted || gauge.Value > 1 {
				t.Errorf("Pro accounts at %s = %v, want the account counted: %t", at, gauge.Value, counted)
			}
			return
		}
	}
	t.Fatal("the operator metrics have no Pro account count")
}

// awaitPlanLease reads the control link until the computer receives a lease of the plan.
func awaitPlanLease(t *testing.T, f authFixture, link *websocket.Conn, plan string) {
	t.Helper()
	verifier, err := remoteproto.NewJWSVerifier(f.replica.App.Issuer, f.replica.App.Keys.JWKS(), nil)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		message := remotetest.ReadControlMessage(t, link, time.Until(deadline))
		if message.Type != remoteproto.ControlLease {
			continue
		}
		var token string
		if err := json.Unmarshal(message.Data, &token); err != nil {
			t.Fatal(err)
		}
		lease, err := verifier.VerifyLease(t.Context(), token, f.clock.Now())
		if err != nil {
			t.Fatal(err)
		}
		if lease.Plan == plan {
			return
		}
	}
}

func TestCloudStoreWebhook(t *testing.T) {
	t.Parallel()

	t.Run("Should tell linked computers about a store purchase and its lapse (IT-010)", func(t *testing.T) {
		// Business Rule 9: the computer loses Pro when the store period ends, not at the next daily sync.
		t.Parallel()
		f, _, revenueCat := newStoreBillingFixture(t, func(cfg *cloud.Config) { cfg.Issuer = remoteproto.CloudIssuer })
		owner := newBillingDevice(t, f, "store-lease@example.test")
		computer := remoteproto.ComputerID("cmp_store_lease")
		key := f.db.SeedControlComputer(t, owner.account, computer, f.clock.Now())
		link := remotetest.AuthenticateControlLink(t, t.Context(), f.replica.Server.URL, computer, key)
		snapshot := remotetest.ReadControlMessage(t, link, 2*time.Second)
		if snapshot.Type != remoteproto.ControlSnapshot {
			t.Fatalf("first frame = %s, want snapshot", snapshot.Type)
		}
		remotetest.SendControl(t, link, remoteproto.ControlAck,
			remoteproto.SecurityAck{SecurityEpoch: snapshot.SecurityEpoch})
		awaitPlanLease(t, f, link, "free")

		purchase := appStorePurchase(f.clock.Now())
		purchase.Expires = f.clock.Now().Add(time.Minute)
		revenueCat.Put(owner.account, purchase)
		deliverRevenueCatEvent(t, f, remotetest.RevenueCatEvent("evt_lease_store", "INITIAL_PURCHASE",
			owner.account, "APP_STORE", "otid_lease", nil))
		awaitPlanLease(t, f, link, "pro")

		f.clock.Advance(2 * time.Minute)
		if err := f.replica.App.Billing.ReconcileStoreLapses(t.Context()); err != nil {
			t.Fatal(err)
		}
		awaitPlanLease(t, f, link, "free")
	})

	t.Run("Should record nothing and answer 500 when the apply fails (IT-010)", func(t *testing.T) {
		// Business Rule 10: RevenueCat retries, and the retry applies the event once.
		t.Parallel()
		f, _, revenueCat := newStoreBillingFixture(t, nil)
		owner := newBillingDevice(t, f, "store-apply@example.test")
		revenueCat.Put(owner.account, appStorePurchase(f.clock.Now()))
		body := remotetest.RevenueCatEvent(
			"evt_apply",
			"INITIAL_PURCHASE",
			owner.account,
			"APP_STORE",
			"otid_apply",
			nil,
		)
		f.db.Exec(t, `ALTER TABLE %s.subscriptions ADD CONSTRAINT fail_store_rows CHECK (source <> 'apple')`)
		status, _, err := sendRevenueCatEvent(t.Context(), f, remotetest.RevenueCatWebhookAuthorization, body)
		if err != nil || status != http.StatusInternalServerError {
			t.Fatalf("failed apply: HTTP %d: %v", status, err)
		}
		assertAuthRow(t, f, "SELECT count(*) FROM revenuecat_events", 0)
		f.db.Exec(t, `ALTER TABLE %s.subscriptions DROP CONSTRAINT fail_store_rows`)
		deliverRevenueCatEvent(t, f, body)
		assertAuthRow(t, f, "SELECT count(*) FROM revenuecat_events WHERE applied_at IS NOT NULL", 1)
		assertAuthRow(t, f, "SELECT count(*) FROM subscriptions WHERE store_status = 'active'", 1)
	})

	t.Run("Should change nothing for an account whose deletion starts during the fetch", func(t *testing.T) {
		// Business Rule 14: the deletion job owns the store rows of a deleting account.
		t.Parallel()
		f, _, revenueCat := newStoreBillingFixture(t, nil)
		owner := newBillingDevice(t, f, "store-deleting@example.test")
		revenueCat.Put(owner.account, appStorePurchase(f.clock.Now()))
		revenueCat.SetOnRead(func(accountID string) {
			if _, err := f.db.Pool.Exec(t.Context(), fmt.Sprintf(
				"UPDATE %s.accounts SET state = 'deleting' WHERE id = $1", f.db.Schema), accountID); err != nil {
				t.Errorf("start deletion: %v", err)
			}
		})
		deliverRevenueCatEvent(t, f, remotetest.RevenueCatEvent("evt_deleting", "INITIAL_PURCHASE",
			owner.account, "APP_STORE", "otid_deleting", nil))
		assertAuthRow(t, f, "SELECT count(*) FROM revenuecat_events WHERE applied_at IS NOT NULL", 1)
		assertAuthRow(t, f, "SELECT count(*) FROM subscriptions", 0)
	})
}

func TestCloudStoreReconcile(t *testing.T) {
	t.Parallel()

	t.Run("Should end Pro at the period end while RevenueCat is down, then restore a late renewal", func(t *testing.T) {
		// Business Rules 9 and 10.
		t.Parallel()
		f, _, revenueCat := newStoreBillingFixture(t, nil)
		owner := newBillingDevice(t, f, "store-lapse@example.test")
		revenueCat.Put(owner.account, appStorePurchase(f.clock.Now()))
		remoteCloudRequest(t, f, owner, http.MethodPost, storeSyncPath, map[string]any{}).
			expect(t, http.StatusOK, `"plan":"pro"`)
		f.clock.Advance(31 * 24 * time.Hour)
		revenueCat.Fail(true)
		if err := f.replica.App.Billing.ReconcileStoreLapses(t.Context()); err != nil {
			t.Fatal(err)
		}
		const lapsed = "SELECT count(*) FROM accounts WHERE pro_ended_at IS NOT NULL"
		assertAuthRow(t, f, lapsed, 1)
		assertAuthRow(t, f, "SELECT count(*) FROM subscriptions WHERE store_status = 'expired'", 1)

		revenueCat.Fail(false)
		revenueCat.Put(owner.account, appStorePurchase(f.clock.Now()))
		if err := f.replica.App.Billing.ReconcileStore(t.Context()); err != nil {
			t.Fatal(err)
		}
		assertAuthRow(t, f, lapsed, 0)
		assertAuthRow(t, f, "SELECT count(*) FROM subscriptions WHERE store_status = 'active'", 1)
	})

	t.Run("Should keep Pro when the renewal reached RevenueCat but its webhook did not", func(t *testing.T) {
		t.Parallel()
		f, _, revenueCat := newStoreBillingFixture(t, nil)
		owner := newBillingDevice(t, f, "store-renewal@example.test")
		revenueCat.Put(owner.account, appStorePurchase(f.clock.Now()))
		remoteCloudRequest(t, f, owner, http.MethodPost, storeSyncPath, map[string]any{}).
			expect(t, http.StatusOK, `"plan":"pro"`)
		f.clock.Advance(31 * 24 * time.Hour)
		revenueCat.Put(owner.account, appStorePurchase(f.clock.Now()))
		if err := f.replica.App.Billing.ReconcileStoreLapses(t.Context()); err != nil {
			t.Fatal(err)
		}
		assertAuthRow(t, f, "SELECT count(*) FROM accounts WHERE pro_ended_at IS NOT NULL", 0)
		assertAuthRow(t, f, "SELECT count(*) FROM subscriptions WHERE store_status = 'active'", 1)
	})

	t.Run("Should keep a late renewal when the fetch of another account fails", func(t *testing.T) {
		// Business Rule 9: only the failed account falls back to its stored period end.
		t.Parallel()
		f, _, revenueCat := newStoreBillingFixture(t, nil)
		owners := []remoteTestDevice{
			newBillingDevice(t, f, "store-failed@example.test"), newBillingDevice(t, f, "store-renewed@example.test"),
		}
		for _, owner := range owners {
			revenueCat.Put(owner.account, appStorePurchase(f.clock.Now()))
			remoteCloudRequest(t, f, owner, http.MethodPost, storeSyncPath, map[string]any{}).
				expect(t, http.StatusOK, `"plan":"pro"`)
		}
		f.clock.Advance(31 * 24 * time.Hour)
		for _, owner := range owners {
			revenueCat.Put(owner.account, appStorePurchase(f.clock.Now()))
		}
		// The run visits the accounts in ID order, so the failed one must come first.
		var failed string
		if err := f.conn.QueryRow(t.Context(), "SELECT min(id) FROM accounts").Scan(&failed); err != nil {
			t.Fatal(err)
		}
		revenueCat.FailFor(failed)
		if err := f.replica.App.Billing.ReconcileStoreLapses(t.Context()); err != nil {
			t.Fatal(err)
		}
		const joined = "SELECT count(*) FROM subscriptions s JOIN accounts a ON a.id = s.account_id WHERE "
		assertAuthRow(
			t,
			f,
			joined+"a.id = '"+failed+"' AND s.store_status = 'expired' AND a.pro_ended_at IS NOT NULL",
			1,
		)
		assertAuthRow(t, f, joined+"a.id <> '"+failed+"' AND s.store_status = 'active' AND a.pro_ended_at IS NULL", 1)
	})

	t.Run(
		"Should block an existing sandbox purchase after the operator turns the rule off (UT-024)",
		func(t *testing.T) {
			// Decision D3: the switch also applies to rows saved before it changed.
			t.Parallel()
			f, _, revenueCat := newStoreBillingFixture(t, nil)
			owner := newBillingDevice(t, f, "store-switch@example.test")
			purchase := appStorePurchase(f.clock.Now())
			purchase.Sandbox = true
			revenueCat.Put(owner.account, purchase)
			remoteCloudRequest(t, f, owner, http.MethodPost, storeSyncPath, map[string]any{}).
				expect(t, http.StatusOK, `"plan":"pro"`)
			strict := remotetest.StartRevenueCat(t, f.clock.Now, false)
			strict.Put(owner.account, purchase)
			service := billing.New(f.replica.App.Store, billing.Config{RevenueCat: strict.Client, Now: f.clock.Now})
			for range 2 {
				if err := service.ReconcileStore(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			if reads := strict.Reads(owner.account); reads != 1 {
				t.Fatalf("subscriber reads = %d, want 1: a blocked row must not sync each run", reads)
			}
			assertAuthRow(t, f, "SELECT count(*) FROM subscriptions WHERE status = 'sandbox_blocked'", 1)
			if account := billingAccount(t, f, owner); account.Plan != "free" {
				t.Fatalf("plan with the sandbox rule off = %+v", account.AccountPlan)
			}
		},
	)
}

// startStripeOverlap leaves an account with a paid Stripe subscription, a new App Store purchase,
// and one pending overlap job.
func startStripeOverlap(
	t *testing.T, email string, change func(*remotetest.StripeSubscription),
) (authFixture, *remotetest.StripeFixture, *remotetest.ResendFixture, remotetest.StripeSubscription) {
	t.Helper()
	resend := remotetest.StartResend(t)
	f, stripe, revenueCat := newStoreBillingFixture(t, func(cfg *cloud.Config) { cfg.Email = resend.Client })
	owner := newBillingDevice(t, f, email)
	now := f.clock.Now()
	sub := proStripeSub(now, "sub_overlap", owner.account)
	sub.Invoices = []remotetest.StripeInvoice{
		{ID: "in_overlap", Reason: "subscription_create", Price: sub.Price, PaidAt: now.AddDate(0, 0, -10)},
	}
	if change != nil {
		change(&sub)
	}
	stripe.Put(sub)
	deliverStripeEvent(t, f, "evt_overlap_paid", "invoice.paid", sub.ID)
	revenueCat.Put(owner.account, appStorePurchase(now))
	remoteCloudRequest(t, f, owner, http.MethodPost, storeSyncPath, map[string]any{}).
		expect(t, http.StatusOK, `"source":"apple"`)
	assertAuthRow(t, f, "SELECT count(*) FROM billing_jobs WHERE state = 'pending'", 1)
	return f, stripe, resend, sub
}

func countMails(resend *remotetest.ResendFixture, subject string) int {
	count := 0
	for _, message := range resend.Messages() {
		if message.Subject == subject {
			count++
		}
	}
	return count
}

// expectOverlapMail checks the one overlap email and what it says about the refund.
func expectOverlapMail(t *testing.T, resend *remotetest.ResendFixture, text string) {
	t.Helper()
	var bodies []string
	for _, message := range resend.Messages() {
		if message.Subject == overlapMailSubject {
			bodies = append(bodies, message.Text)
		}
	}
	if len(bodies) != 1 || !strings.Contains(bodies[0], text) {
		t.Fatalf("overlap emails = %q, want one with %q", bodies, text)
	}
}

func TestCloudStoreOverlapJobs(t *testing.T) {
	t.Parallel()
	const refunded = "refunded the unused part of your last payment"
	const jobDone = "SELECT count(*) FROM billing_jobs WHERE state = 'done'"

	t.Run(
		"Should finish the refund and email after a crash behind the Stripe cancellation (IT-012)",
		func(t *testing.T) {
			// Business Rule 12: Stripe already canceled for this job, but the job never recorded it.
			t.Parallel()
			f, stripe, resend, sub := startStripeOverlap(t, "overlap-crash@example.test", nil)
			f.db.Exec(t, "UPDATE %s.billing_jobs SET state = 'canceling'")
			sub.Status, sub.EndedAt = "canceled", f.clock.Now()
			stripe.Put(sub)
			deliverStripeEvent(t, f, "evt_overlap_deleted", stripeSubDeleted, sub.ID)
			if err := f.replica.App.Billing.RunBillingJobs(t.Context()); err != nil {
				t.Fatal(err)
			}
			deletes, refunds := stripe.DeletionCalls()
			amount := refunds["overlap_refund_sub_overlap_inpay_in_overlap"].Get("amount")
			if len(deletes) != 0 || len(refunds) != 1 || amount != "7785" {
				t.Fatalf("Stripe calls: cancels %v, refunds %v", deletes, refunds)
			}
			assertAuthRow(t, f, jobDone, 1)
			expectOverlapMail(t, resend, refunded)
		},
	)

	t.Run("Should retry a failed refund with the same amount (IT-012)", func(t *testing.T) {
		// Stripe refuses a reused idempotency key with another amount.
		t.Parallel()
		f, stripe, resend, sub := startStripeOverlap(t, "overlap-retry@example.test", nil)
		stripe.FailRefund(true)
		if err := f.replica.App.Billing.RunBillingJobs(t.Context()); err == nil {
			t.Fatal("a refused refund reported success")
		}
		assertAuthRow(t, f, "SELECT count(*) FROM billing_jobs WHERE state = 'canceled' AND last_error IS NOT NULL", 1)
		stripe.FailRefund(false)
		f.clock.Advance(3 * time.Hour)
		deliverStripeEvent(t, f, "evt_overlap_late", stripeSubDeleted, sub.ID)
		if err := f.replica.App.Billing.RunBillingJobs(t.Context()); err != nil {
			t.Fatal(err)
		}
		deletes, refunds := stripe.DeletionCalls()
		amount := refunds["overlap_refund_sub_overlap_inpay_in_overlap"].Get("amount")
		if len(deletes) != 1 || len(refunds) != 1 || amount != "7785" {
			t.Fatalf("Stripe calls: cancels %v, refunds %v", deletes, refunds)
		}
		assertAuthRow(t, f, jobDone, 1)
		expectOverlapMail(t, resend, refunded)
	})

	t.Run("Should refund nothing for a past-due period the owner never paid", func(t *testing.T) {
		t.Parallel()
		f, stripe, resend, _ := startStripeOverlap(t, "overlap-past-due@example.test",
			func(sub *remotetest.StripeSubscription) {
				sub.Status = "past_due"
				sub.Invoices[0].PeriodEnd = sub.Invoices[0].PaidAt.AddDate(0, 0, 9)
			})
		if err := f.replica.App.Billing.RunBillingJobs(t.Context()); err != nil {
			t.Fatal(err)
		}
		if deletes, refunds := stripe.DeletionCalls(); len(deletes) != 1 || len(refunds) != 0 {
			t.Fatalf("Stripe calls: cancels %v, refunds %v", deletes, refunds)
		}
		assertAuthRow(t, f, jobDone, 1)
		expectOverlapMail(t, resend, "there is no refund")
	})

	t.Run("Should keep Stripe when the store purchase ended before the job ran", func(t *testing.T) {
		t.Parallel()
		f, stripe, resend, _ := startStripeOverlap(t, "overlap-ended@example.test", nil)
		f.db.Exec(
			t,
			"UPDATE %s.subscriptions SET store_status = 'refunded', status = 'refunded' WHERE source = 'apple'",
		)
		if err := f.replica.App.Billing.RunBillingJobs(t.Context()); err != nil {
			t.Fatal(err)
		}
		if deletes, refunds := stripe.DeletionCalls(); len(deletes) != 0 || len(refunds) != 0 {
			t.Fatalf("Stripe calls: cancels %v, refunds %v", deletes, refunds)
		}
		assertAuthRow(t, f, "SELECT count(*) FROM billing_jobs WHERE state = 'skipped'", 1)
		if mails := countMails(resend, overlapMailSubject); mails != 0 {
			t.Fatalf("overlap emails = %d, want 0", mails)
		}
	})

	t.Run("Should email once about two renewing store subscriptions and keep both", func(t *testing.T) {
		// Business Rule 13.
		t.Parallel()
		for _, tt := range []struct {
			name         string
			unsubscribed bool
			mails        int
		}{
			{name: "Should email the owner while both renew", mails: 1},
			{name: "Should stay silent when the second one already stops", unsubscribed: true},
		} {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				resend := remotetest.StartResend(t)
				f, _, revenueCat := newStoreBillingFixture(t, func(cfg *cloud.Config) { cfg.Email = resend.Client })
				owner := newBillingDevice(t, f, "two-stores@example.test")
				apple := appStorePurchase(f.clock.Now())
				revenueCat.Put(owner.account, apple)
				remoteCloudRequest(t, f, owner, http.MethodPost, storeSyncPath, map[string]any{}).
					expect(t, http.StatusOK, `"source":"apple"`)
				f.clock.Advance(time.Minute)
				google := apple
				google.Store, google.Product = "play_store", billing.StoreProductAnnual+":annual"
				google.Unsubscribed = tt.unsubscribed
				revenueCat.Put(owner.account, apple, google)
				for range 2 {
					remoteCloudRequest(t, f, owner, http.MethodPost, storeSyncPath, map[string]any{}).
						expect(t, http.StatusOK, `"source":"apple"`)
					if err := f.replica.App.Billing.RunBillingJobs(t.Context()); err != nil {
						t.Fatal(err)
					}
				}
				if mails := countMails(resend, "You have two Compozy Pro subscriptions"); mails != tt.mails {
					t.Fatalf("two-store emails = %d, want %d", mails, tt.mails)
				}
				assertAuthRow(t, f, "SELECT count(*) FROM subscriptions WHERE store_status <> 'expired'", 2)
			})
		}
	})
}

func TestStorePendingPurchasePage(t *testing.T) {
	t.Parallel()
	t.Run("Should explain a purchase that runs in the app on the web checkout (UT-022)", func(t *testing.T) {
		// The account is not Pro yet, so a redirect to the upgrade page would only show the same button.
		t.Parallel()
		f, stripe, _ := newStoreBillingFixture(t, nil)
		const address = "store-web@example.test"
		owner := newBillingDevice(t, f, address)
		remoteCloudRequest(t, f, owner, http.MethodPost, storePurchaseIntentPath, map[string]any{}).
			expect(t, http.StatusOK, `"allowed":true`)
		session := purchaseWebSession(t, f, providerProfile{email: address, subject: address, verified: true})
		browser := f.request(t, http.MethodGet, "/billing/upgrade", nil, session).cookie(t, activationCookie)
		form := url.Values{"interval": {"year"}, "csrf": {browser.Value}}
		for locale, message := range map[string]string{
			"en":    "A purchase in the CompozyOS app is in progress.",
			"pt-BR": "Há uma compra em andamento no app do CompozyOS.",
		} {
			callAuth(t, f.replica, http.MethodPost, "/billing/upgrade/checkout", form,
				[]*http.Cookie{browser, session}, map[string]string{"Accept-Language": locale}).
				expect(t, http.StatusConflict, message)
		}
		if checkouts := stripe.Checkouts(); len(checkouts) != 0 {
			t.Fatalf("the web page opened a Stripe session: %+v", checkouts)
		}
	})
}
