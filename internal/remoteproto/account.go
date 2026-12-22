package remoteproto

import "time"

type AccountDevice struct {
	ID         DeviceID  `json:"id"`
	Name       string    `json:"name"`
	Kind       string    `json:"kind"`
	Admin      bool      `json:"admin"`
	LastSeenAt time.Time `json:"last_seen_at"`
	ThisDevice bool      `json:"this_device"`
	// Platform is "ios" or "android" for a mobile device.
	Platform string `json:"platform,omitzero"`
	Model    string `json:"model,omitzero"`
}

type AccountDevicePatch struct {
	Name   *string                `json:"name,omitempty"`
	Admin  *bool                  `json:"admin,omitempty"`
	Scopes map[ComputerID][]Scope `json:"scopes,omitempty"`
}

const RemoteDevicesPath = "/api/remote/devices"

// RemoteDeviceMutation relays a device's request through the linked computer.
type RemoteDeviceMutation struct {
	DeviceID       DeviceID `json:"device_id"`
	Scopes         *[]Scope `json:"scopes,omitempty"`
	CallerJKT      string   `json:"caller_jkt"`
	DPoP           string   `json:"dpop"`
	CredentialHash string   `json:"credential_hash,omitempty"`
}

type AccountPlan struct {
	Plan                 string               `json:"plan"`
	RemoteComputersUsed  int64                `json:"remote_computers_used"`
	RemoteComputersLimit *int64               `json:"remote_computers_limit"`
	CloudRoutesUsed      int64                `json:"cloud_routes_used"`
	CloudRoutesLimit     int64                `json:"cloud_routes_limit"`
	PaymentIssue         bool                 `json:"payment_issue"`
	Subscription         *AccountSubscription `json:"subscription"`
}

type AccountSubscription struct {
	Source              string     `json:"source"`
	Interval            *string    `json:"interval"`
	CurrentPeriodEnd    *time.Time `json:"current_period_end"`
	CancelAtPeriodEnd   bool       `json:"cancel_at_period_end"`
	RefundEligibleUntil *time.Time `json:"refund_eligible_until"`
	// Manage names where the owner manages the subscription: stripe_portal, store, or none.
	Manage string `json:"manage,omitzero"`
}

const (
	SubscriptionManageStripePortal = "stripe_portal"
	SubscriptionManageStore        = "store"
	SubscriptionManageNone         = "none"
)

type CheckoutRequest struct {
	Interval string `json:"interval"`
}

type BillingURL struct {
	URL string `json:"url"`
}

const SignInNoticeTTL = 7 * 24 * time.Hour

type AccountSignInNotice struct {
	DeviceID DeviceID  `json:"device_id"`
	Name     string    `json:"name"`
	Kind     string    `json:"kind"`
	Location string    `json:"location"`
	At       time.Time `json:"at"`
}

type AccountEmailPatch struct {
	MarketingOptIn *bool  `json:"marketing_opt_in"`
	Source         string `json:"source,omitempty"`
}

type AccountDeleteRequest struct {
	ConfirmEmail string `json:"confirm_email"`
}

type AccountDeleteResponse struct {
	State                 string `json:"state"`
	SubscriptionCancelled bool   `json:"subscription_cancelled"` //nolint:misspell // Account deletion wire field.
	Refund                string `json:"refund"`
	// StoreSubscriptionActive is "apple" or "google_play" while a store keeps billing the owner.
	StoreSubscriptionActive string `json:"store_subscription_active,omitzero"`
}

type AccountSummary struct {
	AccountPlan
	Email          string                `json:"email"`
	Name           string                `json:"name"`
	Provider       string                `json:"provider"`
	Device         AccountDevice         `json:"device"`
	MarketingOptIn bool                  `json:"marketing_opt_in"`
	RecentSignIns  []AccountSignInNotice `json:"recent_sign_ins"`
}

type AccountApproval struct {
	ID             string     `json:"id"`
	ComputerID     ComputerID `json:"computer_id"`
	DeviceName     string     `json:"device_name"`
	KeyFingerprint string     `json:"key_fingerprint"`
	CreatedAt      time.Time  `json:"created_at"`
	State          string     `json:"state"`
	AppliedResult  *string    `json:"applied_result"`
	CanDecide      bool       `json:"can_decide"`
}

type AccountApprovalDetails struct {
	AccountApproval
	DeviceID DeviceID `json:"device_id"`
}

type ApprovalDelivery struct {
	ApprovalID string `json:"approval_id"`
	State      string `json:"state"`
}

type CloudAccountEvent struct {
	ComputerID    ComputerID `json:"computer_id,omitempty"`
	DeviceID      DeviceID   `json:"device_id,omitempty"`
	SecurityEpoch uint64     `json:"security_epoch,omitzero"`
	ApprovalID    string     `json:"approval_id,omitempty"`
	Result        string     `json:"result,omitempty"`
}
