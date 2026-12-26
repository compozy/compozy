// SPDX-License-Identifier: FSL-1.1-MIT

//go:build integration

package api_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/cloud"
	"github.com/compozy/compozy/internal/cloud/auth"
	"github.com/compozy/compozy/internal/cloud/billing"
	"github.com/compozy/compozy/internal/cloud/observe"
	"github.com/compozy/compozy/internal/cloud/store"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/remotetest"
)

const (
	stripeWebhookPath = "/v1/billing/stripe-webhook"
	cloudAccountPath  = "/v1/account"
	stripeSubUpdated  = "customer.subscription.updated"
	stripeSubDeleted  = "customer.subscription.deleted"
	stripeSubCreated  = "customer.subscription.created"
)

func newBillingFixture(t *testing.T, configure func(*cloud.Config)) (authFixture, *remotetest.StripeFixture) {
	t.Helper()
	var stripe *remotetest.StripeFixture
	f := newAuthFixtureWithReplica(
		t,
		func(t *testing.T, cfg cloud.Config, register func(*cloud.App)) *remotetest.Replica {
			stripe = remotetest.StartStripe(t, cfg.Now, false)
			configureBilling(&cfg, stripe)
			if configure != nil {
				configure(&cfg)
			}
			if cfg.Issuer == remoteproto.CloudIssuer {
				return remotetest.StartReplica(t, cfg, register)
			}
			return remotetest.StartLocalReplica(t, cfg, register)
		},
	)
	configureBilling(&f.cfg, stripe)
	return f, stripe
}

func configureBilling(cfg *cloud.Config, stripe *remotetest.StripeFixture) {
	cfg.Stripe = stripe.Client
	cfg.MonthlyPrice, cfg.AnnualPrice = remotetest.StripeMonthly, remotetest.StripeAnnual
	cfg.Auth.MonthlyPriceID, cfg.Auth.AnnualPriceID = cfg.MonthlyPrice, cfg.AnnualPrice
}

func proStripeSub(now time.Time, id, account string) remotetest.StripeSubscription {
	return remotetest.StripeSubscription{ID: id, Account: account, Status: "active",
		Price: remotetest.StripeAnnual, Interval: "year", PeriodEnd: now.Add(365 * 24 * time.Hour)}
}

func newBillingDevice(t *testing.T, f authFixture, email string) remoteTestDevice {
	t.Helper()
	token := newEnrollment(t, f, auth.Google, providerProfile{email: email, subject: email, verified: true}, false)
	key, jwk := newDeviceKey(t)
	result := f.enroll(t, token, key, enrollInput(jwk))
	return remoteTestDevice{key, result.AccessToken, result.DeviceID, token.AccountID}
}

func stripeEventBody(event, kind, id string) []byte {
	switch kind {
	case "invoice.paid", "invoice.payment_failed":
		return fmt.Appendf(
			nil,
			`{"id":%q,"type":%q,"data":{"object":{"parent":{"subscription_details":{"subscription":%q}}}}}`,
			event,
			kind,
			id,
		)
	case "checkout.session.completed":
		return fmt.Appendf(nil, `{"id":%q,"type":%q,"data":{"object":{"subscription":%q}}}`, event, kind, id)
	default:
		return fmt.Appendf(nil, `{"id":%q,"type":%q,"data":{"object":{"id":%q,"status":"active"}}}`, event, kind, id)
	}
}

func sendStripeEvent(
	ctx context.Context, replica *remotetest.Replica, now time.Time, body []byte,
) (int, string, error) {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		replica.Server.URL+stripeWebhookPath,
		bytes.NewReader(body),
	)
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Stripe-Signature", remotetest.StripeSignature(body, now))
	response, err := replica.Server.Client().Do(req)
	if err != nil {
		return 0, "", err
	}
	result, err := io.ReadAll(response.Body)
	return response.StatusCode, string(result), errors.Join(err, response.Body.Close())
}

func deliverStripeEvent(t *testing.T, f authFixture, event, kind, id string) {
	t.Helper()
	status, body, err := sendStripeEvent(t.Context(), f.replica, f.clock.Now(), stripeEventBody(event, kind, id))
	if err != nil || status != http.StatusNoContent || body != "" {
		t.Fatalf("Stripe event %s: HTTP %d %s: %v", event, status, body, err)
	}
}

func billingAccount(t *testing.T, f authFixture, device remoteTestDevice) remoteproto.AccountSummary {
	t.Helper()
	status := remoteCloudRequest(t, f, device, http.MethodGet, cloudAccountPath, nil)
	status.expect(t, http.StatusOK, "plan")
	return authJSON[remoteproto.AccountSummary](t, status)
}

func TestCloudSubscriptionRefresh(t *testing.T) {
	t.Parallel()

	t.Run("Should acknowledge other products and customers without writing billing state", func(t *testing.T) {
		t.Parallel()
		f, stripe := newBillingFixture(t, nil)
		owner := newBillingDevice(t, f, "shared-stripe@example.test")
		now := f.clock.Now()
		current := proStripeSub(now, "sub_compozy", owner.account)
		current.Status = "past_due"
		stripe.Put(current)
		deliverStripeEvent(t, f, "evt_compozy", stripeSubCreated, current.ID)

		foreign := proStripeSub(now, "sub_foreign", owner.account)
		foreign.Price = "price_foreign"
		stripe.Put(foreign)
		for i, kind := range []string{
			stripeSubCreated, stripeSubUpdated, stripeSubDeleted,
			"invoice.paid", "invoice.payment_failed", "checkout.session.completed",
		} {
			deliverStripeEvent(t, f, fmt.Sprintf("evt_foreign_%d", i), kind, foreign.ID)
		}
		deliverStripeEvent(t, f, "evt_foreign_expiry", "checkout.session.expired", "cs_foreign")
		deliverStripeEvent(t, f, "evt_foreign_missing", "invoice.paid", "sub_missing")

		current.Status = "active"
		stripe.Put(current)
		wrongCustomer := fmt.Appendf(nil, `{"id":"evt_foreign_customer","type":"invoice.paid","data":{"object":
			{"subscription":%q,"customer":"cus_foreign"}}}`, current.ID)
		status, body, err := sendStripeEvent(t.Context(), f.replica, now, wrongCustomer)
		if err != nil || status != http.StatusNoContent || body != "" {
			t.Fatalf("foreign customer event: HTTP %d: %v", status, err)
		}
		account := billingAccount(t, f, owner)
		if account.Plan != "pro" || !account.PaymentIssue {
			t.Fatalf("foreign Stripe events altered the Compozy subscription: %+v", account.AccountPlan)
		}
		assertAuthRow(t, f, "SELECT count(*) FROM subscriptions", 1)
		assertAuthRow(t, f, "SELECT count(*) FROM stripe_events", 1)
	})

	for _, test := range []struct {
		name      string
		reconcile bool
	}{
		{"Should retire a known Stripe subscription that leaves Pro pricing on a lifecycle update", false},
		{"Should retire a known Stripe subscription that leaves Pro pricing during reconciliation", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			f, stripe := newBillingFixture(t, nil)
			owner := newBillingDevice(t, f, "reconcile-price@example.test")
			now := f.clock.Now()
			sub := proStripeSub(now, "sub_repriced", owner.account)
			stripe.Put(sub)
			deliverStripeEvent(t, f, "evt_original_price", stripeSubCreated, sub.ID)
			if account := billingAccount(t, f, owner); account.Plan != "pro" {
				t.Fatalf("original subscription did not grant Pro: %+v", account.AccountPlan)
			}

			sub.Price = "price_foreign"
			stripe.Put(sub)
			deliverStripeEvent(t, f, "evt_repriced_invoice", "invoice.paid", sub.ID)
			if account := billingAccount(t, f, owner); account.Plan != "pro" {
				t.Fatalf("invoice outside the Pro prices changed entitlement: %+v", account.AccountPlan)
			}
			assertAuthRow(t, f, "SELECT count(*) FROM stripe_events", 1)

			if test.reconcile {
				f.db.Exec(t, "UPDATE %s.subscriptions SET stripe_synced_at = $1 WHERE id = $2",
					now.Add(-2*billing.ReconcileInterval), sub.ID)
				if err := f.replica.App.Billing.Reconcile(t.Context()); err != nil {
					t.Fatal(err)
				}
			} else {
				deliverStripeEvent(t, f, "evt_price_changed", stripeSubUpdated, sub.ID)
			}
			if account := billingAccount(t, f, owner); account.Plan != "free" || account.Subscription != nil {
				t.Fatalf("the subscription still grants Pro: %+v", account.AccountPlan)
			}
		})
	}

	t.Run("Should reconcile only stale subscriptions that can still affect billing", func(t *testing.T) {
		// RC-14: Fresh webhook state and long-ended Stripe rows do not trigger redundant provider reads.
		t.Parallel()
		f, stripe := newBillingFixture(t, nil)
		owner := newBillingDevice(t, f, "reconcile-window@example.test")
		now := f.clock.Now()
		stale := proStripeSub(now, "sub_stale", owner.account)
		fresh := proStripeSub(now, "sub_fresh", owner.account)
		ended := proStripeSub(now, "sub_ended", owner.account)
		ended.Status, ended.EndedAt = "canceled", now.Add(-2*billing.ReconcileInterval)
		for _, sub := range []remotetest.StripeSubscription{stale, fresh, ended} {
			stripe.Put(sub)
			deliverStripeEvent(t, f, "evt_"+sub.ID, stripeSubUpdated, sub.ID)
		}
		f.db.Exec(t, "UPDATE %s.subscriptions SET stripe_synced_at = $1 WHERE id IN ('sub_stale', 'sub_ended')",
			now.Add(-2*billing.ReconcileInterval))
		for range 2 {
			if err := f.replica.App.Billing.Reconcile(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		for id, want := range map[string]int{stale.ID: 2, fresh.ID: 1, ended.ID: 1} {
			if got := stripe.Reads(id); got != want {
				t.Errorf("Stripe reads for %s = %d, want %d", id, got, want)
			}
		}
	})

	t.Run(
		"Should derive Pro from the current signed webhook trigger and deduplicate it (UT-060, UT-062)",
		func(t *testing.T) {
			// Safety Invariant 8. The same event is fetched and committed once, only after signature verification.
			t.Parallel()
			f, stripe := newBillingFixture(t, nil)
			owner := newBillingDevice(t, f, "billing@example.test")
			sub := proStripeSub(f.clock.Now(), "sub_first", owner.account)
			stripe.Put(sub)
			body := stripeEventBody("evt_create", stripeSubCreated, sub.ID)
			status, errorBody, err := sendStripeEvent(t.Context(), f.replica, f.clock.Now().Add(-6*time.Minute), body)
			if err != nil || status != http.StatusBadRequest ||
				!strings.Contains(errorBody, "stripe_signature_invalid") {
				t.Fatalf("stale signature: HTTP %d %s: %v", status, errorBody, err)
			}
			for range 2 {
				deliverStripeEvent(t, f, "evt_create", stripeSubCreated, sub.ID)
			}
			account := billingAccount(t, f, owner)
			if account.Plan != "pro" || account.Subscription == nil ||
				account.Subscription.CurrentPeriodEnd == nil || !account.Subscription.CurrentPeriodEnd.Equal(sub.PeriodEnd) ||
				stripe.Reads(sub.ID) != 1 {
				t.Fatalf(
					"billing after two deliveries: %+v, subscription reads %d",
					account.AccountPlan,
					stripe.Reads(sub.ID),
				)
			}
			assertAuthRow(t, f, "SELECT count(*) FROM stripe_events WHERE event_id = 'evt_create'", 1)
		},
	)

	t.Run("Should apply an event again when the save fails after the Stripe read", func(t *testing.T) {
		// Safety Invariant 8. A failure between the two steps records nothing, and a replay costs no Stripe read.
		t.Parallel()
		f, stripe := newBillingFixture(t, nil)
		owner := newBillingDevice(t, f, "save-failure@example.test")
		sub := proStripeSub(f.clock.Now(), "sub_save_failure", owner.account)
		stripe.Put(sub)
		f.db.Exec(t, "ALTER TABLE %s.subscriptions ADD CONSTRAINT refuse_save CHECK (source <> 'stripe')")
		status, body, err := sendStripeEvent(
			t.Context(), f.replica, f.clock.Now(), stripeEventBody("evt_save", stripeSubCreated, sub.ID),
		)
		if err != nil || status < http.StatusInternalServerError || stripe.Reads(sub.ID) != 1 {
			t.Fatalf("failed save: HTTP %d %s, %d reads: %v", status, body, stripe.Reads(sub.ID), err)
		}
		assertAuthRow(t, f, "SELECT count(*) FROM stripe_events", 0)
		f.db.Exec(t, "ALTER TABLE %s.subscriptions DROP CONSTRAINT refuse_save")
		for range 2 {
			deliverStripeEvent(t, f, "evt_save", stripeSubCreated, sub.ID)
		}
		if account := billingAccount(t, f, owner); account.Plan != "pro" || stripe.Reads(sub.ID) != 2 {
			t.Fatalf("plan after the retry = %s, %d reads", account.Plan, stripe.Reads(sub.ID))
		}
		assertAuthRow(t, f, "SELECT count(*) FROM stripe_events", 1)
	})

	t.Run(
		"Should retain Pro during dunning and clear it after final cancellation (UT-061, IT-065)",
		func(t *testing.T) {
			// Safety Invariant 8. A payment webhook supplies only the subscription reference.
			t.Parallel()
			f, stripe := newBillingFixture(t, nil)
			owner := newBillingDevice(t, f, "dunning@example.test")
			sub := proStripeSub(f.clock.Now(), "sub_dunning", owner.account)
			for _, step := range []struct {
				status, kind, plan string
				paymentIssue       bool
			}{
				{"past_due", "invoice.payment_failed", "pro", true},
				{"active", "invoice.paid", "pro", false},
				{"past_due", "invoice.payment_failed", "pro", true},
				{"canceled", stripeSubDeleted, "free", false},
			} {
				sub.Status = step.status
				stripe.Put(sub)
				deliverStripeEvent(t, f, fmt.Sprintf("evt_%d", stripe.Reads(sub.ID)), step.kind, sub.ID)
				account := billingAccount(t, f, owner)
				if account.Plan != step.plan || account.PaymentIssue != step.paymentIssue {
					t.Fatalf("%s => %+v", step.status, account.AccountPlan)
				}
			}
		},
	)

	t.Run(
		"Should use the shorter current period and preserve entitlement from a second row (UT-063, UT-113)",
		func(t *testing.T) {
			// Safety Invariant 8. An old active event cannot revive an ended subscription or cancel its replacement.
			t.Parallel()
			f, stripe := newBillingFixture(t, nil)
			owner := newBillingDevice(t, f, "renew@example.test")
			first := proStripeSub(f.clock.Now(), "sub_old", owner.account)
			stripe.Put(first)
			deliverStripeEvent(t, f, "evt_initial", stripeSubCreated, first.ID)
			first.PeriodEnd = first.PeriodEnd.Add(-6 * time.Hour)
			stripe.Put(first)
			deliverStripeEvent(t, f, "evt_refund", stripeSubUpdated, first.ID)
			account := billingAccount(t, f, owner)
			if account.Subscription == nil || account.Subscription.CurrentPeriodEnd == nil ||
				!account.Subscription.CurrentPeriodEnd.Equal(first.PeriodEnd) {
				t.Fatalf("shortened subscription was not applied: %+v", account.Subscription)
			}
			first.Status = "canceled"
			stripe.Put(first)
			deliverStripeEvent(t, f, "evt_end", stripeSubDeleted, first.ID)
			deliverStripeEvent(t, f, "evt_old", stripeSubUpdated, first.ID)
			if account := billingAccount(t, f, owner); account.Plan != "free" || account.Subscription != nil {
				t.Fatalf("an old event restored the canceled subscription: %+v", account.AccountPlan)
			}
			second := proStripeSub(f.clock.Now(), "sub_replacement", owner.account)
			stripe.Put(second)
			deliverStripeEvent(t, f, "evt_replacement", stripeSubCreated, second.ID)
			deliverStripeEvent(t, f, "evt_older", stripeSubUpdated, first.ID)
			if account := billingAccount(t, f, owner); account.Plan != "pro" {
				t.Fatalf("replacement did not preserve Pro: %+v", account.AccountPlan)
			}
			second.Status = "canceled"
			stripe.Put(second)
			deliverStripeEvent(t, f, "evt_end_replacement", stripeSubDeleted, second.ID)
			if account := billingAccount(t, f, owner); account.Plan != "free" {
				t.Fatalf("both subscriptions ended: %+v", account.AccountPlan)
			}
		},
	)
}

func TestCloudBillingCheckout(t *testing.T) {
	t.Parallel()

	t.Run("Should localize the plan prices without changing payment intervals", func(t *testing.T) {
		t.Parallel()
		f, _ := newBillingFixture(t, nil)
		headers := map[string]string{"Accept-Language": "pt-BR"}
		page := callAuth(t, f.replica, http.MethodGet, "/billing/upgrade?interval=month", nil, nil, headers)
		page.expect(t, http.StatusOK, "US$ 9,99/mês")
		page.expect(t, http.StatusOK, `value="month"`)
		page.expect(t, http.StatusOK, `value="year"`)
		f.request(t, http.MethodGet, "/billing/upgrade?interval=month", nil).expect(t, http.StatusOK, "USD 9.99/month")
	})

	t.Run("Should serve the purchase and success artwork in both viewport sizes", func(t *testing.T) {
		t.Parallel()
		f, _ := newBillingFixture(t, nil)
		for _, file := range []string{
			"cone-1280.jpg", "cone-portrait-1280.jpg", "converge-1280.jpg", "converge-portrait-1280.jpg",
		} {
			res := f.request(t, http.MethodGet, "/brand/visuals/"+file, nil)
			contentType := http.DetectContentType(res.body)
			if res.StatusCode != http.StatusOK || contentType != "image/jpeg" {
				t.Errorf("%s: got HTTP %d with content type %q, want HTTP 200 with a JPEG", file,
					res.StatusCode, contentType)
			}
		}
	})

	t.Run(
		"Should release the account during Stripe calls and reject a late result after suspension",
		func(t *testing.T) {
			t.Parallel()
			f, stripe := newBillingFixture(t, nil)
			owner := newBillingDevice(t, f, "late-checkout@example.test")
			const path = "/v1/billing/checkout"
			input := remoteproto.CheckoutRequest{Interval: "year"}
			remoteCloudRequest(
				t,
				f,
				owner,
				http.MethodPost,
				path,
				input,
			).expect(t, http.StatusOK, "checkout.stripe.com")

			// NOWAIT fails deterministically if the application holds the account lock across either call.
			lock := func(suspend bool) {
				err := f.conn.QueryRow(t.Context(), "SELECT id FROM accounts WHERE id = $1 FOR UPDATE NOWAIT", owner.account).
					Scan(new(string))
				if err != nil {
					t.Errorf("Stripe call held the account lock: %v", err)
					return
				}
				if suspend {
					_, err = f.conn.Exec(
						t.Context(),
						"UPDATE accounts SET state = 'suspended', suspended_at = now() WHERE id = $1",
						owner.account,
					)
					if err != nil {
						t.Errorf("suspend account: %v", err)
					}
				}
			}
			stripe.SetBeforeExpire(func(string) { lock(false) })
			stripe.SetBeforeCreate(func() { lock(true) })
			remoteCloudRequest(
				t,
				f,
				owner,
				http.MethodPost,
				path,
				input,
			).expect(t, http.StatusForbidden, "account_suspended")
			sessions := stripe.Checkouts()
			if len(sessions) != 2 || sessions[0].Status != "expired" || sessions[1].Status != "expired" {
				t.Fatalf("Stripe sessions after suspension = %+v", sessions)
			}
		},
	)

	t.Run("Should pass server-owned prices and leave an expired checkout Free (UT-137, IT-061)", func(t *testing.T) {
		// Safety Invariant 34. A suspended account cannot issue a new Stripe checkout.
		t.Parallel()
		f, stripe := newBillingFixture(t, nil)
		owner := newBillingDevice(t, f, "checkout@example.test")
		path := "/v1/billing/checkout"
		for _, interval := range []string{"month", "year"} {
			response := remoteCloudRequest(
				t,
				f,
				owner,
				http.MethodPost,
				path,
				remoteproto.CheckoutRequest{Interval: interval},
			)
			response.expect(t, http.StatusOK, "checkout.stripe.com")
		}
		checkouts := stripe.Checkouts()
		if len(checkouts) != 2 {
			t.Fatalf("checkouts = %d", len(checkouts))
		}
		for i, price := range []string{remotetest.StripeMonthly, remotetest.StripeAnnual} {
			form := checkouts[i].Form
			if form.Get("line_items[0][price]") != price || form.Get("client_reference_id") != owner.account ||
				form.Get("managed_payments[enabled]") != "true" || form.Get("allow_promotion_codes") != "true" {
				t.Fatalf("invalid account or price on Stripe checkout %d", i)
			}
			stripe.Expire(checkouts[i].ID)
		}
		remoteCloudRequest(
			t,
			f,
			owner,
			http.MethodPost,
			path,
			map[string]string{"interval": "year", "price_id": "wrong"},
		).
			expect(t, http.StatusBadRequest, "invalid_request")
		status := billingAccount(t, f, owner)
		if status.Plan != "free" || status.Subscription != nil {
			t.Fatalf("expiry produced an entitlement: %+v", status.AccountPlan)
		}
		f.db.Exec(t, "UPDATE %s.accounts SET state = 'suspended' WHERE id = $1", owner.account)
		remoteCloudRequest(t, f, owner, http.MethodPost, path, remoteproto.CheckoutRequest{Interval: "year"}).
			expect(t, http.StatusForbidden, "account_suspended")
		if len(stripe.Checkouts()) != 2 {
			t.Fatal("invalid or suspended account created a checkout")
		}
	})
	t.Run("Should count conversion events at their owning transitions (UT-141)", func(t *testing.T) {
		t.Parallel()
		testCloudConversions(t)
	})

	t.Run("Should leave one payable Checkout after concurrent account purchases", func(t *testing.T) {
		// AST-001 and RC-15: Cloud replicas serialize competing Stripe Checkout sessions for one account.
		t.Parallel()
		f, stripe := newBillingFixture(t, nil)
		owner := newBillingDevice(t, f, "competing-checkouts@example.test")
		second := f
		second.cfg.Postgres = f.db.Config(t, "checkout-replica")
		second.cfg.Issuer = f.replica.App.Issuer
		second.replica = remotetest.StartReplica(t, second.cfg, nil)
		t.Run("Should request both Checkout intervals", func(t *testing.T) {
			for _, purchase := range []struct {
				fixture  authFixture
				interval string
			}{{f, "month"}, {second, "year"}} {
				t.Run("Should open "+purchase.interval+" checkout", func(t *testing.T) {
					t.Parallel()
					remoteCloudRequest(t, purchase.fixture, owner, http.MethodPost, "/v1/billing/checkout",
						remoteproto.CheckoutRequest{Interval: purchase.interval}).
						expect(t, http.StatusOK, "checkout.stripe.com")
				})
			}
		})
		checkouts := stripe.Checkouts()
		if len(checkouts) != 2 || checkouts[0].Status != "expired" || checkouts[1].Status != "open" {
			t.Fatalf("competing checkouts were not replaced: %+v", checkouts)
		}
		if retired := stripe.Complete(checkouts[0].ID); retired.Sub != "" {
			t.Fatal("the superseded Checkout still accepted payment")
		}
		if paid := stripe.Complete(checkouts[1].ID); paid.Sub == "" {
			t.Fatal("the replacement Checkout did not accept payment")
		}
	})

	t.Run("Should honor a payment completing during Stripe Checkout expiry", func(t *testing.T) {
		// AST-001 and RC-15: The provider can win the race before any Stripe webhook arrives.
		t.Parallel()
		f, stripe := newBillingFixture(t, nil)
		owner := newBillingDevice(t, f, "checkout-expiry-race@example.test")
		const path = "/v1/billing/checkout"
		remoteCloudRequest(t, f, owner, http.MethodPost, path, remoteproto.CheckoutRequest{Interval: "month"}).
			expect(t, http.StatusOK, "checkout.stripe.com")
		stripe.SetBeforeExpire(func(id string) { stripe.Complete(id) })
		remoteCloudRequest(t, f, owner, http.MethodPost, path, remoteproto.CheckoutRequest{Interval: "year"}).
			expect(t, http.StatusConflict, "already_pro")
		checkouts := stripe.Checkouts()
		if len(checkouts) != 1 || checkouts[0].Status != "complete" || billingAccount(t, f, owner).Plan != "pro" {
			t.Fatalf("payment was not recognized before replacement: %+v", checkouts)
		}
	})
}

func TestStripeReplicaOrdering(t *testing.T) {
	t.Parallel()
	for _, second := range []string{"webhook", "reconciliation"} {
		t.Run("Should keep the newer state when a later "+second+" overtakes a slow Stripe read (IT-066)",
			func(t *testing.T) {
				// Safety Invariant 8. A slow Stripe read holds no lock, and its old answer never replaces a newer one.
				t.Parallel()
				f, stripe := newBillingFixture(t, nil)
				owner := newBillingDevice(t, f, "replica@example.test")
				sub := proStripeSub(f.clock.Now(), "sub_ordered", owner.account)
				stripe.Put(sub)
				deliverStripeEvent(t, f, "evt_seed", stripeSubCreated, sub.ID)
				secondConfig := f.cfg
				secondConfig.Postgres = f.db.Config(t, "billing2")
				if second == "reconciliation" {
					// Keep the subscription overdue in the second replica's reconciliation window.
					secondConfig.Now = func() time.Time { return f.clock.Now().Add(2 * billing.ReconcileInterval) }
				}
				replica := remotetest.StartLocalReplica(t, secondConfig, nil)
				fetched, release := make(chan struct{}), make(chan struct{})
				unblock := sync.OnceFunc(func() { close(release) })
				defer unblock()
				stripe.SetReadBarrier(func(r *http.Request, snapshot remotetest.StripeSubscription) {
					if snapshot.Status == "active" {
						close(fetched)
						select {
						case <-release:
						case <-r.Context().Done():
						}
					}
				})
				ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
				defer cancel()
				first := make(chan error, 1)
				go func() {
					status, body, err := sendStripeEvent(
						ctx, f.replica, f.clock.Now(), stripeEventBody("evt_a", stripeSubUpdated, sub.ID),
					)
					if err == nil && status != http.StatusNoContent {
						err = fmt.Errorf("HTTP %d %s", status, body)
					}
					first <- err
				}()
				select {
				case <-fetched:
				case <-ctx.Done():
					t.Fatal("first Stripe fetch did not start")
				}
				sub.Status = "canceled"
				stripe.Put(sub)
				var err error
				if second == "webhook" {
					var status int
					var body string
					status, body, err = sendStripeEvent(
						ctx, replica, f.clock.Now(), stripeEventBody("evt_b", stripeSubUpdated, sub.ID),
					)
					if err == nil && status != http.StatusNoContent {
						err = fmt.Errorf("HTTP %d %s", status, body)
					}
				} else {
					err = replica.App.Billing.Reconcile(ctx)
				}
				if err != nil {
					t.Fatalf("second replica did not finish during the first Stripe read: %v", err)
				}
				if account := billingAccount(t, f, owner); account.Plan != "free" {
					t.Fatalf("plan after the second replica = %s", account.Plan)
				}
				unblock()
				select {
				case err := <-first:
					if err != nil {
						t.Fatal(err)
					}
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
				if account := billingAccount(t, f, owner); account.Plan != "free" {
					t.Fatalf("final checkout plan = %s", account.Plan)
				}
				// The first replica reads again, because its answer was older than the saved state.
				if reads := stripe.Reads(sub.ID); reads != 4 {
					t.Fatalf("Stripe reads = %d, want 4", reads)
				}
				assertAuthRow(t, f, "SELECT count(*) FROM stripe_events WHERE event_id = 'evt_a'", 1)
			},
		)
	}
}

func TestStripeLeaseUpdate(t *testing.T) {
	t.Parallel()
	t.Run("Should push a cloud lease as soon as the checkout changes plan (IT-060)", func(t *testing.T) {
		// Safety Invariants 4, 6 and 8. A signed lease changes only after an entitled row is committed.
		t.Parallel()
		f, stripe := newBillingFixture(t, func(cfg *cloud.Config) { cfg.Issuer = remoteproto.CloudIssuer })
		owner := newBillingDevice(t, f, "lease@example.test")
		computer := remoteproto.ComputerID("cmp_billing_lease")
		key := f.db.SeedControlComputer(t, owner.account, computer, f.clock.Now())
		link := remotetest.AuthenticateControlLink(t, t.Context(), f.replica.Server.URL, computer, key)
		snapshot := remotetest.ReadControlMessage(t, link, 2*time.Second)
		if snapshot.Type != remoteproto.ControlSnapshot {
			t.Fatalf("first frame = %s, want snapshot", snapshot.Type)
		}
		remotetest.SendControl(
			t,
			link,
			remoteproto.ControlAck,
			remoteproto.SecurityAck{SecurityEpoch: snapshot.SecurityEpoch},
		)
		first := remotetest.ReadControlMessage(t, link, 2*time.Second)
		if first.Type != remoteproto.ControlLease {
			t.Fatalf("first lease frame = %s", first.Type)
		}
		sub := proStripeSub(f.clock.Now(), "sub_lease", owner.account)
		stripe.Put(sub)
		deliverStripeEvent(t, f, "evt_lease", stripeSubCreated, sub.ID)
		deadline := time.Now().Add(time.Second)
		for {
			message := remotetest.ReadControlMessage(t, link, time.Until(deadline))
			if message.Type != remoteproto.ControlLease {
				continue
			}
			var token string
			if err := json.Unmarshal(message.Data, &token); err != nil {
				t.Fatal(err)
			}
			verifier, err := remoteproto.NewJWSVerifier(f.replica.App.Issuer, f.replica.App.Keys.JWKS(), nil)
			if err != nil {
				t.Fatal(err)
			}
			lease, err := verifier.VerifyLease(t.Context(), token, f.clock.Now())
			if err != nil || lease.Plan != "pro" || !slices.Contains(lease.AllowedRoutes, remoteproto.RouteCloud) {
				t.Fatalf("new lease = %+v: %v", lease, err)
			}
			break
		}
		if account := billingAccount(t, f, owner); account.Plan != "pro" {
			t.Fatalf("post-webhook account = %s", account.Plan)
		}
	})
}

func TestStripePlanLapse(t *testing.T) {
	t.Parallel()
	for _, tie := range []bool{false, true} {
		label := "Should rank the last successful session before any heartbeat (UT-064, UT-065)"
		if tie {
			label = "Should break activity ties by earliest link and then ID (UT-064)"
		}
		t.Run(label, func(t *testing.T) {
			// Safety Invariants 4 and 7. Entitlement, the selected Free slot and retained tunnels share the account lock.
			t.Parallel()
			f, stripe := newBillingFixture(t, nil)
			owner := newBillingDevice(t, f, "lapse@example.test")
			now := f.clock.Now()
			a, b, c := remoteproto.ComputerID("cmp_a"), remoteproto.ComputerID("cmp_b"), remoteproto.ComputerID("cmp_c")
			sub := proStripeSub(now, "sub_rank", owner.account)
			stripe.Put(sub)
			deliverStripeEvent(t, f, "evt_rank_start", stripeSubCreated, sub.ID)
			remoteCloudRequest(t, f, owner, http.MethodPost, "/v1/computers/reservations", nil).
				expect(t, http.StatusCreated, "reservation_id")
			for _, id := range []remoteproto.ComputerID{b, a, c} {
				f.db.SeedControlComputer(t, owner.account, id, now)
				f.db.Exec(t, `INSERT INTO %s.tunnels (computer_id, hostname, state, created_at)
					VALUES ($1, $1 || '.compozy.run', 'active', $2)`, string(id), now)
			}
			f.db.Exec(t, "UPDATE %s.computers SET linked_at = $2, last_session_at = $3 WHERE id = $1",
				string(b), now.Add(-time.Hour), now)
			aSession := now.Add(-time.Minute)
			if tie {
				aSession = now
			}
			f.db.Exec(t, "UPDATE %s.computers SET last_session_at = $2, last_control_at = $3 WHERE id = $1",
				string(a), aSession, now.Add(time.Second))
			sub.Status = "canceled"
			stripe.Put(sub)
			deliverStripeEvent(t, f, "evt_rank_end", stripeSubDeleted, sub.ID)
			assertAuthRow(t, f, "SELECT count(*) FROM slot_reservations WHERE released_at IS NULL", 0)
			assertBillingPlanLimited(t, f, map[remoteproto.ComputerID]bool{a: true, b: false, c: true})
			for _, id := range []remoteproto.ComputerID{a, b, c} {
				var deadline time.Time
				if err := f.conn.QueryRow(t.Context(), "SELECT delete_after FROM tunnels WHERE computer_id = $1", id).
					Scan(&deadline); err != nil || !deadline.Equal(now.Add(7*24*time.Hour)) {
					t.Fatalf("tunnel %s deadline = %v: %v", id, deadline, err)
				}
			}
			remoteCloudRequest(t, f, owner, http.MethodDelete, "/v1/computers/"+string(b), nil).
				expect(t, http.StatusNoContent, "")
			assertBillingPlanLimited(t, f, map[remoteproto.ComputerID]bool{a: false, c: true})
			remoteCloudRequest(t, f, owner, http.MethodPost, "/v1/computers/reservations", nil).
				expect(t, http.StatusPaymentRequired, "plan_limit_reached")
		})
	}
}

func assertBillingPlanLimited(t *testing.T, f authFixture, want map[remoteproto.ComputerID]bool) {
	t.Helper()
	for id, limited := range want {
		computer, err := f.replica.App.Store.ControlComputer(t.Context(), id)
		if err != nil || computer.PlanLimited != limited {
			t.Fatalf("%s plan-limited = %v, want %v: %v", id, computer.PlanLimited, limited, err)
		}
	}
}

func testCloudConversions(t *testing.T) {
	t.Helper()
	f, stripe := newBillingFixture(t, nil)
	owner := newBillingDevice(t, f, "conversion@example.test")
	computer := remoteproto.ComputerID("cmp_conversion")
	f.db.SeedControlComputer(t, owner.account, computer, f.clock.Now())
	remoteCloudRequest(t, f, owner, http.MethodPost, "/v1/computers/reservations", map[string]any{}).
		expect(t, http.StatusPaymentRequired, "plan_limit_reached")
	remoteCloudRequest(
		t,
		f,
		owner,
		http.MethodPost,
		"/v1/computers/cmp_conversion/grants",
		map[string]remoteproto.RouteKind{
			"route": remoteproto.RouteCloud,
		},
	).expect(t, http.StatusPaymentRequired, "plan_required")
	for _, interval := range []string{"year", "month"} {
		remoteCloudRequest(
			t,
			f,
			owner,
			http.MethodPost,
			"/v1/billing/checkout",
			remoteproto.CheckoutRequest{Interval: interval},
		).
			expect(t, http.StatusOK, "checkout.stripe.com")
	}
	checkouts := stripe.Checkouts()
	if len(checkouts) != 2 {
		t.Fatalf("expected two Stripe checkouts, got %d", len(checkouts))
	}
	annual, monthly := checkouts[0], checkouts[1]
	if annual.Status != "expired" {
		t.Fatalf("the replaced annual Checkout has status %q", annual.Status)
	}
	completed := stripe.Complete(monthly.ID)
	if completed.Sub == "" {
		t.Fatal("the monthly Checkout did not accept payment")
	}
	conversionCheckoutEvent(t, f, "evt_conversion_complete", "completed", completed.ID, completed.Sub)
	conversionCheckoutEvent(t, f, "evt_conversion_complete", "completed", completed.ID, completed.Sub)
	conversionCheckoutEvent(t, f, "evt_conversion_expired", "expired", annual.ID, "")
	stripe.Put(remotetest.StripeSubscription{
		ID: completed.Sub, Account: owner.account, Status: "canceled", Price: remotetest.StripeMonthly,
		Interval: "month", PeriodEnd: f.clock.Now(), CancellationReason: "cancellation_requested",
	})
	deliverStripeEvent(t, f, "evt_conversion_cancel", stripeSubDeleted, completed.Sub)
	wanted := []observe.Sample{
		{Name: "cloud_paywall_hits_total", Labels: observe.Labels{"reason": "plan_limit_reached"}, Value: 1},
		{Name: "cloud_paywall_hits_total", Labels: observe.Labels{"reason": "plan_required"}, Value: 1},
		{
			Name:   "cloud_checkout_sessions_total",
			Labels: observe.Labels{"interval": "month", "result": "created"},
			Value:  1,
		},
		{
			Name:   "cloud_checkout_sessions_total",
			Labels: observe.Labels{"interval": "year", "result": "created"},
			Value:  1,
		},
		{
			Name:   "cloud_checkout_sessions_total",
			Labels: observe.Labels{"interval": "month", "result": "completed"},
			Value:  1,
		},
		{
			Name:   "cloud_checkout_sessions_total",
			Labels: observe.Labels{"interval": "year", "result": "expired"},
			Value:  1,
		},
		{Name: "cloud_subscription_ends_total", Labels: observe.Labels{"reason": "cancellation_requested"}, Value: 1},
	}
	for _, metric := range wanted {
		assertConversionMetric(t, f, metric)
	}

	profile := providerProfile{subject: "42", email: "github-conversion@example.test", verified: true}
	enrollment := newEnrollment(t, f, auth.GitHub, profile, false)
	key, jwk := newDeviceKey(t)
	device := f.enroll(t, enrollment, key, enrollInput(jwk))
	assertConversionMetric(t, f, observe.Sample{
		Name: "cloud_new_accounts_total", Labels: observe.Labels{"provider": "github"}, Value: 1,
	})
	assertActivation(t, f, "github", 0)
	assertActivation(t, f, "google", 0)

	githubComputer := remoteproto.ComputerID("cmp_githubmint")
	hostKey := f.db.SeedControlComputer(t, enrollment.AccountID, githubComputer, f.clock.Now())
	link := remotetest.AuthenticateControl(t, f.replica, githubComputer, hostKey)
	if frame := remotetest.ReadControlMessage(t, link, 5*time.Second); frame.Type != remoteproto.ControlSnapshot {
		t.Fatalf("expected computer snapshot, got %s", frame.Type)
	}
	thumbprint, err := jwk.Thumbprint()
	if err != nil {
		t.Fatal(err)
	}
	remotetest.SendControl(t, link, remoteproto.ControlSessionMinted, remoteproto.SessionMinted{
		DeviceID: device.DeviceID, JKT: thumbprint, At: f.clock.Now().Unix(),
	})
	testutil.Eventually(t, "GitHub account activates on the reported mint", 5*time.Second, func() bool {
		funnel, err := f.replica.App.Store.ActivationFunnel(
			t.Context(),
			f.clock.Now().Add(-7*24*time.Hour),
			f.clock.Now(),
		)
		return err == nil && slices.Contains(funnel, store.Activation{Provider: "github", Accounts: 1, Activated: 1})
	})
	f.clock.Advance(24 * time.Hour)
	newBillingDevice(t, f, "conversion@example.test")
	assertActivation(t, f, "google", 1)
}

func conversionCheckoutEvent(t *testing.T, f authFixture, event, result, id, subscription string) {
	t.Helper()
	body := fmt.Appendf(nil, `{"id":%q,"type":%q,"data":{"object":{"id":%q,"subscription":%q}}}`,
		event, "checkout.session."+result, id, subscription)
	status, response, err := sendStripeEvent(t.Context(), f.replica, f.clock.Now(), body)
	if err != nil || status != http.StatusNoContent || response != "" {
		t.Fatalf("checkout event %s: HTTP %d %q: %v", event, status, response, err)
	}
}

func assertConversionMetric(t *testing.T, f authFixture, want observe.Sample) {
	t.Helper()
	for _, sample := range f.replica.App.Metrics.Samples() {
		if sample.Name == want.Name && maps.Equal(sample.Labels, want.Labels) && sample.Value == want.Value {
			return
		}
	}
	t.Fatalf("missing conversion sample %+v", want)
}

func assertActivation(t *testing.T, f authFixture, provider string, expected int64) {
	t.Helper()
	rows, err := f.replica.App.Store.ActivationFunnel(t.Context(), f.clock.Now().Add(-7*24*time.Hour), f.clock.Now())
	want := store.Activation{Provider: provider, Accounts: 1, Activated: expected}
	if err != nil || !slices.Contains(rows, want) {
		t.Fatalf("activation funnel got %v, want %+v: %v", rows, want, err)
	}
}
