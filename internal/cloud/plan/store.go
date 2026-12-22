// SPDX-License-Identifier: FSL-1.1-MIT

package plan

import "time"

// Store status values mirror subscriptions.store_status.
const (
	StoreActive       = "active"
	StoreGrace        = "grace"
	StoreBillingRetry = "billing_retry"
	StoreCancelled    = "cancelled" //nolint:misspell // Stored store_status value.
	StoreExpired      = "expired"
	StorePaused       = "paused"
	StoreRefunded     = "refunded"
)

// Store environments mirror subscriptions.store_environment.
const (
	StoreProduction = "production"
	StoreSandbox    = "sandbox"
)

// StatusSandboxBlocked is the generic status of a sandbox store row while
// COMPOZY_CLOUD_STORE_SANDBOX_ENTITLES=false (Decision D3). The row keeps its store status.
const StatusSandboxBlocked = "sandbox_blocked"

// storeEntitled applies Business Rule 8. The store keeps the entitlement on through grace,
// billing retry, and a canceled period. CurrentPeriodEnd holds the end of store access.
func (s Subscription) storeEntitled(now time.Time) bool {
	return s.Status != StatusSandboxBlocked && now.Before(s.CurrentPeriodEnd) && StoreStatusEntitles(s.StoreStatus)
}

// StoreStatusEntitles reports whether a store status keeps the entitlement on before the access end.
func StoreStatusEntitles(status string) bool {
	switch status {
	case StoreActive, StoreGrace, StoreBillingRetry, StoreCancelled:
		return true
	default:
		return false
	}
}
