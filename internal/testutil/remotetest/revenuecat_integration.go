//go:build integration

package remotetest

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/cloud/api"
	"github.com/compozy/compozy/internal/cloud/billing"
)

const (
	RevenueCatKey = "sk_rc_fixture"
	// RevenueCatWebhookAuthorization is the webhook Authorization value of the fixture project.
	RevenueCatWebhookAuthorization = "Bearer rc_webhook_fixture"
)

// RevenueCatPurchase is one store subscription of a fake RevenueCat customer.
type RevenueCatPurchase struct {
	// Store is "app_store" or "play_store".
	Store, Product string
	Expires        time.Time
	Grace          time.Time
	// Purchased starts the current period, and FirstPurchased starts the first one.
	Purchased, FirstPurchased time.Time
	BillingIssue              bool
	Unsubscribed              bool
	Sandbox                   bool
	// Transaction is store_transaction_id: a string for Google Play, a number for the App Store.
	Transaction any
}

// RevenueCatFixture is a fake RevenueCat REST API v1 for GET and DELETE /v1/subscribers/{id}.
type RevenueCatFixture struct {
	Client *billing.RevenueCat
	Origin string
	now    func() time.Time

	mu          sync.Mutex
	subscribers map[string][]RevenueCatPurchase
	reads       map[string]int
	deletes     []string
	fail        bool
	failFor     string
	onRead      func(appUserID string)
}

// StartRevenueCat starts the fake API. sandboxEntitles sets the Decision D3 rule of the client.
func StartRevenueCat(t Fixture, now func() time.Time, sandboxEntitles bool) *RevenueCatFixture {
	t.Helper()
	f := &RevenueCatFixture{now: now, subscribers: make(map[string][]RevenueCatPurchase), reads: make(map[string]int)}
	server := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(server.Close)
	client, err := billing.NewRevenueCat(billing.RevenueCatConfig{
		APIKey: RevenueCatKey, WebhookAuthorization: RevenueCatWebhookAuthorization,
		Endpoint: server.URL, SandboxEntitles: sandboxEntitles,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.Client, f.Origin = client, server.URL
	return f
}

// Put replaces the purchases of one App User ID.
func (f *RevenueCatFixture) Put(appUserID string, purchases ...RevenueCatPurchase) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.subscribers[appUserID] = slices.Clone(purchases)
}

// Fail makes every subscriber request return HTTP 500.
func (f *RevenueCatFixture) Fail(fail bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = fail
}

// FailFor makes the requests of one App User ID return HTTP 500. An empty ID ends it.
func (f *RevenueCatFixture) FailFor(appUserID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failFor = appUserID
}

// SetOnRead runs afterRead when a subscriber was read and before the response is sent.
func (f *RevenueCatFixture) SetOnRead(afterRead func(appUserID string)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onRead = afterRead
}

func (f *RevenueCatFixture) Reads(appUserID string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reads[appUserID]
}

func (f *RevenueCatFixture) Deletes() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.deletes)
}

func (f *RevenueCatFixture) serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+RevenueCatKey {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	escaped, ok := strings.CutPrefix(r.URL.EscapedPath(), "/v1/subscribers/")
	id, err := url.PathUnescape(escaped)
	if !ok || err != nil || id == "" {
		http.NotFound(w, r)
		return
	}
	f.mu.Lock()
	onRead := f.onRead
	status, body := f.answer(r.Method, id)
	f.mu.Unlock()
	if onRead != nil && r.Method == http.MethodGet {
		onRead(id)
	}
	if body == nil {
		w.WriteHeader(status)
		return
	}
	api.WriteJSON(w, status, body)
}

// answer runs with the fixture lock held.
func (f *RevenueCatFixture) answer(method, id string) (int, map[string]any) {
	if f.fail || id == f.failFor {
		return http.StatusInternalServerError, nil
	}
	switch method {
	case http.MethodDelete:
		f.deletes = append(f.deletes, id)
		if _, ok := f.subscribers[id]; !ok {
			return http.StatusNotFound, nil
		}
		delete(f.subscribers, id)
		return http.StatusOK, map[string]any{"app_user_id": id, "deleted": true}
	case http.MethodGet:
		f.reads[id]++
		return http.StatusOK, f.subscriber(f.subscribers[id])
	default:
		return http.StatusMethodNotAllowed, nil
	}
}

func (f *RevenueCatFixture) subscriber(purchases []RevenueCatPurchase) map[string]any {
	now := f.now()
	subscriptions := make(map[string]any, len(purchases))
	entitlements := make(map[string]any)
	var latest time.Time
	for _, purchase := range purchases {
		sub := map[string]any{
			"expires_date": purchase.Expires.UTC(), "store": purchase.Store,
			"is_sandbox": purchase.Sandbox, "ownership_type": "PURCHASED",
		}
		if !purchase.Purchased.IsZero() {
			sub["purchase_date"] = purchase.Purchased.UTC()
			sub["original_purchase_date"] = purchase.FirstPurchased.UTC()
		}
		if purchase.Transaction != nil {
			sub["store_transaction_id"] = purchase.Transaction
		}
		access := purchase.Expires
		if !purchase.Grace.IsZero() {
			sub["grace_period_expires_date"] = purchase.Grace.UTC()
			if purchase.Grace.After(access) {
				access = purchase.Grace
			}
		}
		if purchase.BillingIssue {
			sub["billing_issues_detected_at"] = now.UTC()
		}
		if purchase.Unsubscribed {
			sub["unsubscribe_detected_at"] = now.UTC()
		}
		subscriptions[purchase.Product] = sub
		if access.After(now) && access.After(latest) {
			latest = access
			entitlement := map[string]any{
				"expires_date": purchase.Expires.UTC(), "product_identifier": purchase.Product,
			}
			if !purchase.Grace.IsZero() {
				entitlement["grace_period_expires_date"] = purchase.Grace.UTC()
			}
			entitlements[billing.RevenueCatEntitlement] = entitlement
		}
	}
	return map[string]any{
		"request_date_ms": now.UnixMilli(),
		"subscriber":      map[string]any{"entitlements": entitlements, "subscriptions": subscriptions},
	}
}

// RevenueCatTransfer is a TRANSFER webhook body. RevenueCat sends it with no app_user_id and no
// transaction.
func RevenueCatTransfer(id string, from, to []string) []byte {
	return encodeRevenueCatEvent(map[string]any{
		"id": id, "type": "TRANSFER", "transferred_from": from, "transferred_to": to,
		"store": "APP_STORE", "environment": "PRODUCTION",
	})
}

// RevenueCatEvent is the webhook body of a monthly Pro purchase. store is "APP_STORE" or
// "PLAY_STORE".
func RevenueCatEvent(id, kind, appUserID, store, originalTransactionID string, extra map[string]any) []byte {
	event := map[string]any{
		"id": id, "type": kind, "app_user_id": appUserID, "store": store,
		"product_id": billing.StoreProductMonthly, "original_transaction_id": originalTransactionID,
		"environment": "PRODUCTION",
	}
	maps.Copy(event, extra)
	return encodeRevenueCatEvent(event)
}

func encodeRevenueCatEvent(event map[string]any) []byte {
	body, err := json.Marshal(map[string]any{"api_version": "1.0", "event": event})
	if err != nil {
		panic(fmt.Sprintf("encode RevenueCat event: %v", err))
	}
	return body
}
