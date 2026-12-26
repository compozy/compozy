package contract

import (
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

const CapabilityCredentials = "credentials.v1"

type CredentialVault struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Items int    `json:"items"`
}

type CredentialSource struct {
	Revision      string            `json:"revision"`
	Kind          string            `json:"kind"`
	Vaults        []CredentialVault `json:"vaults"`
	ConnectedAt   time.Time         `json:"connected_at"`
	CheckedAt     time.Time         `json:"checked_at"`
	LastReadAt    *time.Time        `json:"last_read_at"`
	LastErrorCode string            `json:"last_error_code"`
}

type CredentialSourceResponse struct {
	Source          *CredentialSource `json:"source"`
	Admission       string            `json:"admission"`
	ActiveApprovers int               `json:"active_approvers"`
}

type PutCredentialSourceRequest struct {
	Token          string `json:"token"`
	ResetApprovers bool   `json:"reset_approvers,omitzero"`
}

type PutCredentialSourceResponse struct {
	Source   CredentialSource `json:"source"`
	Warnings []string         `json:"warnings"`
}

type CheckCredentialSourceResponse struct {
	Source CredentialSource `json:"source"`
}

type CredentialItem struct {
	VaultID string `json:"vault_id"`
	Vault   string `json:"vault"`
	ItemID  string `json:"item_id"`
	Item    string `json:"item"`
	Ref     string `json:"ref"`
}

type CredentialField struct {
	FieldID   string `json:"field_id"`
	SectionID string `json:"section_id"`
	Label     string `json:"label"`
	Kind      string `json:"kind"`
	Ref       string `json:"ref"`
}

type CredentialItemsResponse struct {
	Items []CredentialItem `json:"items"`
}

type CredentialFieldsResponse struct {
	Fields []CredentialField `json:"fields"`
}

type CredentialRef struct {
	Ref string `json:"ref"`
}

type CredentialBinding struct {
	Ref    string `json:"ref"`
	Env    string `json:"env,omitempty"`
	Stdin  bool   `json:"stdin,omitzero"`
	Prompt bool   `json:"prompt,omitzero"`
}

type CreateCredentialRequest struct {
	Credentials     []CredentialBinding `json:"credentials"`
	Purpose         string              `json:"purpose"`
	DurationSeconds int64               `json:"duration_seconds,omitzero"`
	Command         string              `json:"command,omitempty"`
	Args            []string            `json:"args,omitempty"`
	Cwd             string              `json:"cwd,omitempty"`
	Worktree        string              `json:"worktree,omitempty"`
	Env             map[string]string   `json:"env,omitempty"`
	Visible         bool                `json:"visible,omitzero"`
	TerminalID      string              `json:"terminal_id,omitempty"`
}

type CredentialDecider struct {
	Kind     string `json:"kind"`
	KeyID    string `json:"key_id"`
	DeviceID string `json:"device_id"`
	Name     string `json:"name"`
}

type CredentialGrantField struct {
	Item  string `json:"item"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
}

type CredentialGrant struct {
	GrantID   string                 `json:"grant_id"`
	RequestID string                 `json:"request_id"`
	SessionID string                 `json:"session_id"`
	Profile   string                 `json:"profile"`
	Scope     string                 `json:"scope"`
	State     string                 `json:"state"`
	Fields    []CredentialGrantField `json:"fields"`
	Uses      int64                  `json:"uses"`
	CreatedAt time.Time              `json:"created_at"`
	ExpiresAt time.Time              `json:"expires_at"`
}

type CredentialUse struct {
	UseID       string                 `json:"use_id"`
	GrantID     string                 `json:"grant_id"`
	SessionID   string                 `json:"session_id"`
	Fields      []CredentialGrantField `json:"fields"`
	Destination string                 `json:"destination"`
	ApprovedBy  CredentialDecider      `json:"approved_by"`
	Result      string                 `json:"result"`
	ErrorCode   string                 `json:"error_code"`
	UsedAt      time.Time              `json:"used_at"`
}

type CredentialRequest struct {
	RequestID       string             `json:"request_id"`
	SessionID       string             `json:"session_id"`
	ParentSessionID string             `json:"parent_session_id"`
	WorkspaceID     string             `json:"workspace_id"`
	Profile         string             `json:"profile"`
	Agent           string             `json:"agent"`
	Status          string             `json:"status"`
	Reason          string             `json:"reason"`
	CreatedAt       time.Time          `json:"created_at"`
	ExpiresAt       time.Time          `json:"expires_at"`
	DecidedAt       *time.Time         `json:"decided_at"`
	DecidedBy       *CredentialDecider `json:"decided_by"`
	Subject         string             `json:"subject,omitempty"`
	OfferedSeconds  *[]int64           `json:"offered_seconds,omitzero"`
	Grant           *CredentialGrant   `json:"grant"`
}

type CreateCredentialResponse struct {
	Request *CredentialRequest `json:"request,omitzero"`
	Status  string             `json:"status,omitempty"`
	Grant   *CredentialGrant   `json:"grant,omitzero"`
}

type CredentialRequestResponse struct {
	Request CredentialRequest `json:"request"`
}

type CredentialRequestsResponse struct {
	Requests   []CredentialRequest `json:"requests"`
	Recent     []CredentialRequest `json:"recent"`
	NextCursor string              `json:"next_cursor"`
}

type ApproveCredentialRequest struct {
	Proof remoteproto.ApprovalProof `json:"proof"`
}

type CredentialGrantsResponse struct {
	Grants     []CredentialGrant `json:"grants"`
	NextCursor string            `json:"next_cursor"`
}

type CredentialUsesResponse struct {
	Uses       []CredentialUse `json:"uses"`
	NextCursor string          `json:"next_cursor"`
}

type CredentialApprover struct {
	KeyID       string     `json:"key_id"`
	DeviceID    string     `json:"device_id"`
	Name        string     `json:"name"`
	Kind        string     `json:"kind"`
	State       string     `json:"state"`
	ThisDevice  bool       `json:"this_device"`
	Code        string     `json:"code,omitempty"`
	Subject     string     `json:"subject,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   *time.Time `json:"expires_at,omitzero"`
	ConfirmedAt *time.Time `json:"confirmed_at"`
	LastUsedAt  *time.Time `json:"last_used_at"`
	ConfirmedBy string     `json:"confirmed_by,omitempty"`
}

type CredentialApproversResponse struct {
	Approvers []CredentialApprover `json:"approvers"`
}

type CredentialApproverResponse struct {
	Approver CredentialApprover `json:"approver"`
}

type CredentialSigningKey struct {
	KeyID        string `json:"key_id"`
	Kind         string `json:"kind"`
	Origin       string `json:"origin"`
	RPID         string `json:"rp_id"`
	State        string `json:"state"`
	CredentialID string `json:"credential_id"`
}

type CredentialSigningContextResponse struct {
	AuthorityID     string                 `json:"authority_id"`
	DeviceID        string                 `json:"device_id"`
	ComputerName    string                 `json:"computer_name"`
	Admission       string                 `json:"admission"`
	ActiveApprovers int                    `json:"active_approvers"`
	ServerTime      int64                  `json:"server_time"`
	MaxGrantSeconds int64                  `json:"max_grant_seconds"`
	ThisDevice      []CredentialSigningKey `json:"this_device"`
}

type CredentialChallengeRequest struct {
	Kind string `json:"kind"`
}

type CredentialChallengeResponse struct {
	Registration string    `json:"registration"`
	ExpiresAt    time.Time `json:"expires_at"`
}

type AddCredentialApproverRequest struct {
	Name         string                            `json:"name"`
	Registration string                            `json:"registration"`
	WebAuthn     *remoteproto.WebAuthnRegistration `json:"webauthn,omitzero"`
	JWS          string                            `json:"jws,omitempty"`
}

type ConfirmCredentialApproverRequest struct {
	Code  string                     `json:"code"`
	Proof *remoteproto.ApprovalProof `json:"proof,omitzero"`
}
