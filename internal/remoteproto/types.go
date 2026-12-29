package remoteproto

import (
	"context"
	"encoding/json/jsontext"
	"slices"
	"time"
)

type ComputerID string
type DeviceID string

type RouteKind string

const (
	RouteDirect RouteKind = "direct"
	RouteSSH    RouteKind = "ssh"
	RouteCloud  RouteKind = "cloud"
	RouteRelay  RouteKind = "relay" // Reserved.
)

const (
	CloudIssuer = "https://cloud.compozy.com"
	GrantTTL    = 60 * time.Second
	LeaseTTL    = 15 * time.Minute
	GrantLeeway = 30 * time.Second
)

const (
	DescriptorPath = "/remote/v1/descriptor"
	TunnelPath     = "/remote/v1/tunnel"
	SessionPath    = "/remote/v1/session"
	TunnelHost     = "compozy-remote"
)

type ProtocolRange struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

var CurrentProtocol = ProtocolRange{Min: 1, Max: 1}

func (r ProtocolRange) Overlap(peer ProtocolRange) (ProtocolRange, bool) {
	common := ProtocolRange{Min: max(r.Min, peer.Min), Max: min(r.Max, peer.Max)}
	return common, r.Min > 0 && peer.Min > 0 && common.Min <= common.Max
}

func (r RouteKind) Grantable() bool {
	return r == RouteDirect || r == RouteSSH || r == RouteCloud
}

type Descriptor struct {
	DeviceKind    string        `json:"device_kind,omitempty"`
	Model         string        `json:"model,omitempty"`
	ComputerID    ComputerID    `json:"computer_id"`
	Name          string        `json:"name"`
	Version       string        `json:"version"`
	Platform      string        `json:"platform"`
	Protocol      ProtocolRange `json:"protocol"`
	TLSRootSHA256 string        `json:"tls_root_sha256"`
	BrowserSignIn bool          `json:"browser_sign_in"`
}

type Scope string

const (
	ScopeSessions Scope = "sessions:operate"
	ScopeTerminal Scope = "terminal:operate"
	ScopeBrowserR Scope = "browsers:read"
	ScopeBrowserW Scope = "browsers:operate"
	ScopeFilesR   Scope = "files:read"
	ScopeFilesW   Scope = "files:write"
	ScopeTasks    Scope = "tasks:operate"
	ScopeSettings Scope = "settings:write"
	ScopeAdmin    Scope = "remote:admin"
)

// HostScopes excludes new grants until an authenticated host advertises support.
func HostScopes(admin, browserScopes bool) []Scope {
	scopes := []Scope{ScopeSessions, ScopeTerminal, ScopeFilesR, ScopeFilesW, ScopeTasks, ScopeSettings}
	if browserScopes {
		scopes = append(scopes, ScopeBrowserR, ScopeBrowserW)
	}
	if admin {
		scopes = append(scopes, ScopeAdmin)
	}
	return scopes
}

func (s Scope) Valid() bool {
	switch s {
	case ScopeSessions, ScopeTerminal, ScopeFilesR, ScopeFilesW, ScopeTasks, ScopeSettings, ScopeAdmin,
		ScopeBrowserR, ScopeBrowserW:
		return true
	default:
		return false
	}
}

type Confirmation struct {
	JKT string `json:"jkt"`
}

type GrantClaims struct {
	SigningKeyID  string       `json:"-"`
	Issuer        string       `json:"iss"`
	Audience      ComputerID   `json:"aud"`
	Subject       DeviceID     `json:"sub"`
	AccountID     string       `json:"acc"`
	Cnf           Confirmation `json:"cnf"`
	Route         RouteKind    `json:"route"`
	Scopes        []Scope      `json:"scp"`
	JTI           string       `json:"jti"`
	IssuedAt      int64        `json:"iat"`
	ExpiresAt     int64        `json:"exp"`
	Browser       bool         `json:"brw,omitzero"`
	SecurityEpoch uint64       `json:"sep"`
	// Kind records the device kind for audit only. The computer gate reads the snapshot kind.
	Kind DeviceKind `json:"dk,omitzero"`
}

type MintRequest struct {
	Grant string `json:"grant"`
	DPoP  string `json:"dpop"`
}

type MintResponse struct {
	SessionID  string  `json:"session_id"`
	Credential string  `json:"credential"`
	ExpiresAt  int64   `json:"expires_at"`
	Scopes     []Scope `json:"scopes"`
}

type EntitlementLease struct {
	ComputerID    ComputerID  `json:"computer_id"`
	AccountID     string      `json:"account_id"`
	Plan          string      `json:"plan"`
	PlanLimited   bool        `json:"plan_limited"`
	AllowedRoutes []RouteKind `json:"allowed_routes"`
	ValidUntil    int64       `json:"valid_until"`
	Sequence      uint64      `json:"seq"`
	SecurityEpoch uint64      `json:"security_epoch"`
}

func (l EntitlementLease) Allows(route RouteKind, now time.Time) bool {
	return !l.PlanLimited && now.Unix() < l.ValidUntil && slices.Contains(l.AllowedRoutes, route)
}

type SecuritySnapshot struct {
	AccountID     string           `json:"account_id"`
	SecurityEpoch uint64           `json:"security_epoch"`
	Linked        bool             `json:"linked"`
	Devices       []SnapshotDevice `json:"devices"`
}

// SnapshotDevice fields added after the first release are omitzero. Released computers ignore them.
type SnapshotDevice struct {
	DeviceID DeviceID `json:"device_id"`
	JKTs     []string `json:"jkts"`
	Admin    bool     `json:"admin"`
	Scopes   []Scope  `json:"scopes"`
	// Kind is empty for devices of a released cloud. The computer treats an empty kind as mobile.
	Kind DeviceKind `json:"kind,omitzero"`
	// PushAttestation is the compact JWS that binds the phone's push key to its device key.
	PushAttestation string `json:"push_attestation,omitzero"`
}

type HostedPeer struct {
	ComputerID ComputerID `json:"computer_id"`
	Name       string     `json:"name"`
	HostedURL  string     `json:"hosted_url"`
}

type Verifier interface {
	VerifyGrant(ctx context.Context, jws string, now time.Time) (GrantClaims, error)
	VerifyLease(ctx context.Context, jws string, now time.Time) (EntitlementLease, error)
}

type ControlType string

const (
	ControlSnapshot         ControlType = "snapshot"
	ControlLease            ControlType = "lease"
	ControlRevokeDevice     ControlType = "revoke_device"
	ControlScopesChanged    ControlType = "scopes_changed"
	ControlUnlink           ControlType = "unlink"
	ControlJWKS             ControlType = "jwks"
	ControlApprovalDecided  ControlType = "approval_decided"
	ControlPeers            ControlType = "peers"
	ControlGoingAway        ControlType = "going_away"
	ControlAck              ControlType = "ack"
	ControlSnapshotRequest  ControlType = "snapshot_request"
	ControlSessionMinted    ControlType = "session_minted"
	ControlApprovalPending  ControlType = "approval_pending"
	ControlApprovalApplied  ControlType = "approval_applied"
	ControlApprovedKeys     ControlType = "approved_keys"
	ControlChallenge        ControlType = "challenge"
	ControlAuthenticate     ControlType = "authenticate"
	ControlDevicesChanged   ControlType = "devices_changed"
	ControlConsentChanged   ControlType = "consent_changed"
	ControlComputersChanged ControlType = "computers_changed"
	ControlPlanChanged      ControlType = "plan_changed"
	ControlLinkReplaced     ControlType = "link_replaced"
)

// Snapshot and lease data contain compact JWS strings.
type ControlMessage struct {
	Type          ControlType    `json:"type"`
	SecurityEpoch uint64         `json:"security_epoch,omitzero"`
	Data          jsontext.Value `json:"data"`
}

type RevokeDevice struct {
	DeviceID DeviceID `json:"device_id"`
}

type ScopesChanged struct {
	DeviceID DeviceID `json:"device_id"`
	Scopes   []Scope  `json:"scopes"`
}

type SecurityAck struct {
	SecurityEpoch uint64 `json:"security_epoch"`
}

type SnapshotRequest struct {
	AppliedEpoch uint64 `json:"applied_epoch"`
}

type SessionMinted struct {
	DeviceID DeviceID `json:"device_id"`
	JKT      string   `json:"jkt"`
	At       int64    `json:"at"`
}

type ApprovalPending struct {
	ApprovalID string   `json:"approval_id"`
	DeviceID   DeviceID `json:"device_id"`
	JKT        string   `json:"jkt"`
}

type ApprovalDecided struct {
	DecisionJWS string `json:"decision_jws"`
}

type ApprovalApplied struct {
	ApprovalID string `json:"approval_id"`
	Result     string `json:"result"`
}

type ApprovedKeys struct {
	JKTs []string `json:"jkts"`
}

type ComputerChallenge struct {
	Nonce string `json:"nonce"`
}

// HasBrowserScopes distinguishes an upgraded device snapshot from a legacy one.
func (s SecuritySnapshot) HasBrowserScopes() bool {
	return slices.ContainsFunc(s.Devices, func(d SnapshotDevice) bool {
		return slices.Contains(d.Scopes, ScopeBrowserR) || slices.Contains(d.Scopes, ScopeBrowserW)
	})
}

// ComputerAuthentication is the computer's first control link frame (the control hello).
// Version and Capabilities are stored on every connect. Released clouds ignore them.
type ComputerAuthentication struct {
	LegacySnapshotEpoch uint64   `json:"legacy_snapshot_epoch,omitzero"`
	BrowserScopes       bool     `json:"browser_scopes,omitempty"`
	Signature           string   `json:"signature"`
	Version             string   `json:"version,omitzero"`
	Capabilities        []string `json:"capabilities,omitzero"`
}

// HasCapability reports whether the hello lists capability.
func (a ComputerAuthentication) HasCapability(capability string) bool {
	return slices.Contains(a.Capabilities, capability)
}
