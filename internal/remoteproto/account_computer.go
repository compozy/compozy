package remoteproto

import "time"

// AccountComputer describes a linked computer as advertised by Compozy Cloud.
type AccountComputer struct {
	ID             ComputerID `json:"id"`
	AccountID      string     `json:"account_id"`
	Name           string     `json:"name"`
	Platform       string     `json:"platform"`
	Version        string     `json:"version"`
	TLSRootSHA256  string     `json:"tls_root_sha256"`
	RemoteEnabled  bool       `json:"remote_enabled"`
	PlanLimited    bool       `json:"plan_limited"`
	Online         bool       `json:"online"`
	Endpoints      []string   `json:"endpoints"`
	LinkedAt       time.Time  `json:"linked_at"`
	SigningJWK     *JWK       `json:"signing_jwk,omitempty"`
	SigningKID     string     `json:"signing_kid,omitempty"`
	HostedHostname string     `json:"hosted_hostname,omitempty"`

	// The cloud sets these fields only in the list that a phone reads.
	LastSeenAt time.Time `json:"last_seen_at,omitzero"`
	// Capabilities is what the computer reported on its last control link. An empty list means
	// that the computer cannot take phones yet.
	Capabilities []string `json:"capabilities,omitzero"`
	// PhoneAccessAllowed reports whether the device rules of the computer admit the calling phone.
	PhoneAccessAllowed *bool `json:"phone_access_allowed,omitzero"`
}
