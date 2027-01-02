package remoteproto

import "time"

// Notification event kinds on the computer notification relay.
const (
	PushKindNeedsYou = "needs_you"
	PushKindFinished = "finished"
	PushKindNotice   = "notice"
	PushKindReminder = "reminder"
	PushKindResolved = "resolved"
	PushKindTest     = "test"
)

// Envelope fallback variants. A named fallback shows the computer name; an anonymous one does not.
const (
	PushFallbackNamed     = "named"
	PushFallbackAnonymous = "anonymous"
)

// Per-device relay states returned by the cloud.
const (
	PushStateQueued           = "queued"
	PushStateSending          = "sending"
	PushStateProviderAccepted = "provider_accepted"
	PushStateProviderRejected = "provider_rejected"
	PushStateDropped          = "dropped"
)

// Drop reasons. NotEligible comes from the computer; the others come from the cloud.
const (
	PushReasonNotEligible     = "not_eligible"
	PushReasonDeviceRevoked   = "device_revoked"
	PushReasonNotRegistered   = "not_registered"
	PushReasonKindDisabled    = "kind_disabled"
	PushReasonComputerMuted   = "computer_muted"
	PushReasonNotSameAccount  = "not_same_account"
	PushReasonPlanRequired    = "plan_required"
	PushReasonSuperseded      = "superseded"
	PushReasonResolved        = "resolved"
	PushReasonExpired         = "expired"
	PushReasonDeliveryUnknown = "delivery_unknown"
)

// Push registration platforms and environments.
const (
	PushPlatformAPNs       = "apns"
	PushPlatformFCM        = "fcm"
	PushEnvironmentProd    = "production"
	PushEnvironmentSandbox = "sandbox"
	PushPreviewEncrypted   = "encrypted"
	PushPreviewGeneric     = "generic"
	PushPreviewReasonNoKey = "no_attestation"
	PushPreviewReasonNone  = "preview_none"
	PushPayloadVersion     = 1
	// PushMaxJWEBytes keeps one provider message under the 4 KB APNs and FCM limit with its routing fields.
	PushMaxJWEBytes = 3000
	// PushMaxEnvelopes bounds the phones of one relay request.
	PushMaxEnvelopes = 64
)

// PushDeliveryLifetime caps delivery at the provider independently of cloud payload retention.
const PushDeliveryLifetime = 24 * time.Hour

// PushNoticeRetention bounds the time a computer can reconcile a missing notice receipt.
const PushNoticeRetention = 30 * 24 * time.Hour

// PushRelayRequest is the body of POST /v1/computers/{id}/notifications.
type PushRelayRequest struct {
	ExpiresAt   time.Time      `json:"expires_at,omitzero"`
	EventID     string         `json:"event_id"`
	Kind        string         `json:"kind"`
	SessionID   string         `json:"session_id"`
	WorkspaceID string         `json:"workspace_id"`
	RequestID   string         `json:"request_id,omitempty"`
	GroupKey    string         `json:"group_key"`
	Seq         int64          `json:"seq"`
	Silent      bool           `json:"silent"`
	Envelopes   []PushEnvelope `json:"envelopes"`
}

// PushEnvelope carries exactly one of JWE or Fallback, except for resolved events, which carry neither.
type PushEnvelope struct {
	DeviceID DeviceID `json:"device_id"`
	JWE      string   `json:"jwe,omitempty"`
	Fallback string   `json:"fallback,omitempty"`
}

type PushRelayResult struct {
	Results []PushDeviceResult `json:"results"`
}

// PushDeviceResult returns the stored row state. A repeat maps sending to queued.
type PushDeviceResult struct {
	DeviceID DeviceID `json:"device_id"`
	State    string   `json:"state"`
	Reason   string   `json:"reason,omitempty"`
}

type PushOutcome struct {
	EventID string              `json:"event_id"`
	Results []PushDeviceOutcome `json:"results"`
}

type PushDeviceOutcome struct {
	DeviceID     DeviceID `json:"device_id"`
	State        string   `json:"state"`
	Reason       string   `json:"reason,omitempty"`
	ProviderCode string   `json:"provider_code,omitempty"`
	Platform     string   `json:"platform,omitempty"`
}

// PushPayload is the plaintext sealed in each JWE.
type PushPayload struct {
	NoticeID string `json:"notice_id,omitempty"`
	Count    int    `json:"count,omitzero"`
	V        int    `json:"v"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	TS       int64  `json:"ts"`
}

// PushPrefs are applied by the cloud at relay time. They never change the security epoch.
type PushPrefs struct {
	NeedsYou       bool         `json:"needs_you"`
	Finished       bool         `json:"finished"`
	Notices        bool         `json:"notices,omitzero"`
	MutedComputers []ComputerID `json:"muted_computers"`
}

// PushRegistration is the body of PUT /v1/devices/self/push.
type PushRegistration struct {
	Platform        string     `json:"platform"`
	Environment     string     `json:"environment"`
	Token           string     `json:"token"`
	PushAttestation string     `json:"push_attestation"`
	Prefs           *PushPrefs `json:"prefs,omitempty"`
}

// PushStatus is the push object of GET /api/remote, compozy remote status, and compozy__remote_status.
type PushStatus struct {
	Enabled     bool       `json:"enabled"`
	Preview     string     `json:"preview"`
	Recipients  int        `json:"recipients"`
	Unattested  int        `json:"unattested"`
	Backlog     int        `json:"backlog"`
	LastEventAt *time.Time `json:"last_event_at"`
	LastError   *PushError `json:"last_error"`
	// LastStage and LastPlatform describe the newest stage the computer knows for its last event.
	LastStage    string `json:"last_stage,omitempty"`
	LastPlatform string `json:"last_platform,omitempty"`
}

type PushError struct {
	Code    string    `json:"code"`
	Message string    `json:"message"`
	At      time.Time `json:"at"`
}

// PushTestRequest is the body of POST /api/remote/push/test.
type PushTestRequest struct {
	DeviceID DeviceID `json:"device_id,omitempty"`
}

type PushTestResult struct {
	EventID string            `json:"event_id"`
	Results []PushTestOutcome `json:"results"`
}

// PushTestOutcome is one phone's stage after a test push. Preview is independent of Stage.
type PushTestOutcome struct {
	DeviceID      DeviceID `json:"device_id"`
	Name          string   `json:"name,omitempty"`
	Stage         string   `json:"stage"`
	Reason        string   `json:"reason,omitempty"`
	ProviderCode  string   `json:"provider_code,omitempty"`
	Platform      string   `json:"platform,omitempty"`
	Preview       string   `json:"preview,omitempty"`
	PreviewReason string   `json:"preview_reason,omitempty"`
}

// Accepted reports whether at least one phone reached provider_accepted.
func (r PushTestResult) Accepted() int {
	accepted := 0
	for _, outcome := range r.Results {
		if outcome.Stage == PushStateProviderAccepted {
			accepted++
		}
	}
	return accepted
}
