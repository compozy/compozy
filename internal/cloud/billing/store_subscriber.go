// SPDX-License-Identifier: FSL-1.1-MIT

package billing

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/cloud/plan"
)

// Store product identifiers. Google Play reports "<product>:<base plan>".
const (
	StoreProductMonthly = "compozy_pro_monthly"
	StoreProductAnnual  = "compozy_pro_annual"
)

// Subscriber is the RevenueCat REST API v1 customer info (GET /v1/subscribers/{app_user_id}).
type Subscriber struct {
	RequestDateMs int64          `json:"request_date_ms"`
	Subscriber    SubscriberBody `json:"subscriber"`
}

type SubscriberBody struct {
	Entitlements  map[string]SubscriberEntitlement  `json:"entitlements"`
	Subscriptions map[string]SubscriberSubscription `json:"subscriptions"`
}

type SubscriberEntitlement struct {
	ExpiresDate            *time.Time `json:"expires_date"`
	GracePeriodExpiresDate *time.Time `json:"grace_period_expires_date"`
	ProductIdentifier      string     `json:"product_identifier"`
}

type SubscriberSubscription struct {
	PurchaseDate            *time.Time `json:"purchase_date"`
	OriginalPurchaseDate    *time.Time `json:"original_purchase_date"`
	ExpiresDate             *time.Time `json:"expires_date"`
	GracePeriodExpiresDate  *time.Time `json:"grace_period_expires_date"`
	BillingIssuesDetectedAt *time.Time `json:"billing_issues_detected_at"`
	UnsubscribeDetectedAt   *time.Time `json:"unsubscribe_detected_at"`
	RefundedAt              *time.Time `json:"refunded_at"`
	AutoResumeDate          *time.Time `json:"auto_resume_date"`
	IsSandbox               bool       `json:"is_sandbox"`
	Store                   string     `json:"store"`
	OwnershipType           string     `json:"ownership_type"`
	// StoreTransactionID is a JSON string (Google Play) or a JSON number (App Store).
	StoreTransactionID jsontext.Value `json:"store_transaction_id"`
}

// transactionIDs returns the store transaction the subscriber reports. Google Play adds a renewal
// suffix ("GPA.1..5") to the original order ID, so both forms are candidates. The cloud finds rows
// with these IDs. It saves only the ID that originalTransactionID returns.
func (s SubscriberSubscription) transactionIDs() []string {
	var id string
	switch s.StoreTransactionID.Kind() {
	case '"':
		if json.Unmarshal(s.StoreTransactionID, &id) != nil {
			return nil
		}
	case '0':
		id = s.StoreTransactionID.String()
	}
	if id == "" {
		return nil
	}
	if original, _, renewed := strings.Cut(id, ".."); renewed && original != "" {
		return []string{id, original}
	}
	return []string{id}
}

// originalTransactionID returns the original transaction ID when the subscriber shows which one it is,
// so a purchase has its identity before its webhook arrives. A Google Play order ID always contains it.
// An App Store ID is the original one only in the first period: RevenueCat never moves
// original_purchase_date, so it equals purchase_date only there.
func (s SubscriberSubscription) originalTransactionID() string {
	ids := s.transactionIDs()
	if len(ids) == 0 {
		return ""
	}
	switch storeSource(s.Store) {
	case plan.SourceGooglePlay:
		return ids[len(ids)-1]
	case plan.SourceApple:
		if s.PurchaseDate != nil && s.OriginalPurchaseDate != nil && s.PurchaseDate.Equal(*s.OriginalPurchaseDate) {
			return ids[0]
		}
	}
	return ""
}

// startedAt returns when the purchase of originalTransactionID began. A Google Play renewal keeps the date
// of its first period, so it never looks like a new purchase. The time is zero when it is not known.
func (s SubscriberSubscription) startedAt() time.Time {
	start := s.PurchaseDate
	if len(s.transactionIDs()) > 1 {
		start = s.OriginalPurchaseDate
	}
	if start == nil {
		return time.Time{}
	}
	return *start
}

// subscriberRow is one store row a subscriber lists. The row carries no ID or account: claimStoreRow
// resolves those. OriginalID is empty when the subscriber does not show the original transaction.
type subscriberRow struct {
	plan.Subscription
	TransactionIDs []string
	OriginalID     string
	StartedAt      time.Time
}

// startedAfter reports a new purchase: it began when the access of the saved row had already ended.
func (r subscriberRow) startedAfter(saved plan.Subscription) bool {
	return !r.StartedAt.Before(saved.CurrentPeriodEnd)
}

// storeSource maps a RevenueCat store name (webhook APP_STORE or REST app_store) to a Pro source.
func storeSource(store string) string {
	switch strings.ToLower(store) {
	case "app_store":
		return plan.SourceApple
	case "play_store":
		return plan.SourceGooglePlay
	default:
		return ""
	}
}

func storeProductInterval(product string) string {
	base, _, _ := strings.Cut(product, ":")
	switch base {
	case StoreProductMonthly:
		return intervalMonth
	case StoreProductAnnual:
		return intervalYear
	default:
		return ""
	}
}

// hashTransaction is the tombstone form of an original transaction ID (Business Rule 14).
// It matches the SQL in TombstoneStoreSubscriptions.
func hashTransaction(id string) string {
	sum := sha256.Sum256([]byte(id))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func (s Subscriber) syncedAt() time.Time {
	return time.UnixMilli(s.RequestDateMs).UTC()
}

// proActive reports whether RevenueCat keeps the Pro entitlement on at now.
func (s Subscriber) proActive(now time.Time) bool {
	entitlement, ok := s.Subscriber.Entitlements[RevenueCatEntitlement]
	if !ok {
		return false
	}
	if entitlement.ExpiresDate == nil {
		return true
	}
	return now.Before(laterOf(*entitlement.ExpiresDate, entitlement.GracePeriodExpiresDate))
}

func laterOf(at time.Time, other *time.Time) time.Time {
	if other != nil && other.After(at) {
		return *other
	}
	return at
}

// storeRows maps a subscriber to at most one store row per source. The row for a source is the
// entitled one, else the one with the latest access end.
func storeRows(sub Subscriber, sandboxEntitles bool, now time.Time) []subscriberRow {
	proActive := sub.proActive(now)
	best := make(map[string]subscriberRow)
	for product, item := range sub.Subscriber.Subscriptions {
		source, interval := storeSource(item.Store), storeProductInterval(product)
		if source == "" || interval == "" || item.ExpiresDate == nil || item.OwnershipType == "FAMILY_SHARED" {
			continue
		}
		row := storeRow(item, product, interval, source, proActive, sandboxEntitles, now)
		row.RevenueCatSyncedAt = sub.syncedAt()
		current, ok := best[source]
		if !ok || betterStoreRow(row, current.Subscription, now) {
			best[source] = subscriberRow{
				Subscription: row, TransactionIDs: item.transactionIDs(), OriginalID: item.originalTransactionID(),
				StartedAt: item.startedAt(),
			}
		}
	}
	rows := make([]subscriberRow, 0, len(best))
	for _, source := range []string{plan.SourceApple, plan.SourceGooglePlay} {
		if row, ok := best[source]; ok {
			rows = append(rows, row)
		}
	}
	return rows
}

func storeRow(
	item SubscriberSubscription, product, interval, source string, proActive, sandboxEntitles bool, now time.Time,
) plan.Subscription {
	end := laterOf(*item.ExpiresDate, item.GracePeriodExpiresDate)
	status := storeStatus(item, end, now)
	if plan.StoreStatusEntitles(status) && !proActive {
		status = plan.StoreExpired
	}
	environment := plan.StoreProduction
	if item.IsSandbox {
		environment = plan.StoreSandbox
	}
	generic := status
	if environment == plan.StoreSandbox && !sandboxEntitles {
		generic = plan.StatusSandboxBlocked
	}
	return plan.Subscription{
		Source: source, Status: generic, Interval: interval, CurrentPeriodEnd: end.UTC(),
		CancelAtPeriodEnd: status == plan.StoreCancelled, StoreProductID: product,
		StoreEnvironment: environment, StoreStatus: status,
	}
}

// storeStatus maps RevenueCat subscription facts to subscriptions.store_status.
func storeStatus(item SubscriberSubscription, end, now time.Time) string {
	switch {
	case item.RefundedAt != nil:
		return plan.StoreRefunded
	case !now.Before(end) && item.AutoResumeDate != nil && now.Before(*item.AutoResumeDate):
		// Google Play reports a scheduled pause before it starts. The paid period stays entitled.
		return plan.StorePaused
	case !now.Before(end):
		return plan.StoreExpired
	case item.BillingIssuesDetectedAt != nil && item.GracePeriodExpiresDate != nil &&
		now.Before(*item.GracePeriodExpiresDate):
		return plan.StoreGrace
	case item.BillingIssuesDetectedAt != nil:
		return plan.StoreBillingRetry
	case item.UnsubscribeDetectedAt != nil:
		return plan.StoreCancelled
	default:
		return plan.StoreActive
	}
}

func betterStoreRow(candidate, current plan.Subscription, now time.Time) bool {
	a, b := candidate.Entitled("", "", now), current.Entitled("", "", now)
	if a != b {
		return a
	}
	if !candidate.CurrentPeriodEnd.Equal(current.CurrentPeriodEnd) {
		return candidate.CurrentPeriodEnd.After(current.CurrentPeriodEnd)
	}
	return cmp.Compare(candidate.StoreProductID, current.StoreProductID) < 0
}
