package remoteproto

import "time"

// StorePurchaseIntent answers POST /v1/billing/store-purchase-intent. Allowed is true with an
// expiry when the app may open the store sheet. Otherwise Reason is "already_pro" and Source names
// the Pro source.
type StorePurchaseIntent struct {
	Allowed   bool       `json:"allowed"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	Reason    string     `json:"reason,omitempty"`
	Source    string     `json:"source,omitempty"`
}
