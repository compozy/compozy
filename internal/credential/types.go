// Package credential authorizes access to secret fields for one session.
package credential

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

const (
	LocalDeviceID = "local"

	RequestPending  = "pending"
	RequestApproved = "approved"
	RequestDenied   = "denied"
	RequestCanceled = "canceled"
	RequestExpired  = "expired"

	ApproverPending = "pending"
	ApproverActive  = "active"
	ApproverRevoked = "revoked"
	ApproverExpired = "expired"

	GrantActive  = "active"
	GrantClaimed = "claimed"
	GrantRevoked = "revoked"
	GrantExpired = "expired"
	GrantEnded   = "ended"

	ScopeOnce    = "once"
	ScopeSession = "session"
	UseCommand   = "command"
	UsePrompt    = "prompt"
	UseReading   = "reading"
	UseStarting  = "starting"

	// StdinIncompleteCode marks a delivered use whose stdin writer failed later.
	StdinIncompleteCode = "credential_stdin_incomplete"

	AdmissionNever = "never"
	AdmissionOpen  = "open"
	ActorSystem    = "system"
	ActorOperator  = "operator"
	ActorSession   = "session"
	WakePrefix     = "credential:"
	WakeNone       = "none"
	WakeDue        = "due"
	WakeSent       = "sent"
	WakeDropped    = "dropped"
	ReminderNone   = "none"
	ReminderDue    = "due"
)

type Ref string
type FieldID struct {
	VaultID   string `json:"vault_id"`
	ItemID    string `json:"item_id"`
	SectionID string `json:"section_id"`
	FieldID   string `json:"field_id"`
}
type Field struct {
	ID    FieldID `json:",inline"`
	Vault string  `json:"vault"`
	Item  string  `json:"item"`
	Label string  `json:"label"`
	Kind  string  `json:"kind"`
}
type Vault struct {
	ID, Name string
	Items    int
}
type SourceInfo struct {
	Vaults          []Vault
	WritePermission bool
}
type Item struct {
	VaultID, Vault, ItemID, Item string
	Ref                          Ref
}

type Source interface {
	Check(ctx context.Context) (SourceInfo, error)
	Items(ctx context.Context) ([]Item, error)
	Describe(ctx context.Context, ref Ref) (Field, error)
	Read(ctx context.Context, field FieldID) (Secret, error)
}

// AcquireSource pins the client for exactly one operation. The caller releases it after the final read.
type AcquireSource func(ctx context.Context, profileID, sourceID string) (Source, func(), error)

type Secret struct{ value string }

func NewSecret(value string) Secret { return Secret{value: value} }
func (s Secret) Reveal() string     { return s.value }
func (Secret) String() string       { return "[REDACTED]" }
func (Secret) Format(f fmt.State, _ rune) {
	// fmt.Formatter cannot return a write error. Never retry with the secret.
	if _, err := io.WriteString(f, "[REDACTED]"); err != nil {
		return
	}
}
func (Secret) LogValue() slog.Value         { return slog.StringValue("[REDACTED]") }
func (Secret) MarshalJSON() ([]byte, error) { return []byte(`"[REDACTED]"`), nil }

type FieldBinding struct {
	Ref           Ref
	Env           string
	Stdin, Prompt bool
}
type Binding struct {
	Field         FieldID
	Env           string
	Stdin, Prompt bool
}
type BoundSecret struct {
	Binding Binding
	Value   Secret
}
type Command struct {
	Command string
	Args    []string
	Cwd     string
	Env     map[string]string
	Visible bool
}
type Destination struct {
	Command      *Command
	TerminalID   string
	savedCommand bool
}

// SavedCommand identifies a command that the terminal service read from a stored run.
func SavedCommand(command *Command) Destination {
	return Destination{Command: command, savedCommand: true}
}

func (d Destination) permits(s Session, caller Caller) bool {
	return s.Caller == caller && !s.Ended && (s.Active || d.savedCommand && d.Command != nil && s.Resting)
}

type Prompt struct{ InputRequestID, Program, Excerpt string }
type Caller struct{ SessionID, WorkspaceID, ProfileID string }
type Actor struct {
	DeviceID      remoteproto.DeviceID
	Kind          remoteproto.DeviceKind
	LocalOperator bool
}
type ApproverDevice = Actor
type ApproverInput struct {
	Name, Registration, JWS string
	WebAuthn                *remoteproto.WebAuthnRegistration
}
type RequestInput struct {
	SessionID string
	Fields    []FieldBinding
	Purpose   string
	Use       Destination
	Duration  time.Duration
}
type Use struct {
	SessionID       string
	Kind            string
	Command         string
	Args            []string
	Cwd             string
	Env             map[string]string
	Visible         bool
	Terminal, Input string
	Bindings        []Binding
	// SourceID pins resolution to a revision. It does not participate in equality.
	SourceID string `json:"-"`
}
type Lease interface {
	Values() []BoundSecret
	Start(ctx context.Context) error
	Finish(ctx context.Context, receipt Receipt) error
}
type ReceiptOutcome string

const (
	NotStarted ReceiptOutcome = "failed"
	Delivered  ReceiptOutcome = "delivered"
	Unknown    ReceiptOutcome = "unknown"
)

type Receipt struct {
	Outcome               ReceiptOutcome
	TerminalID, ErrorCode string
}

type Admission struct {
	AuthorityID, State string
	Generation         int64
}
type Approver struct {
	Key                                           remoteproto.ApprovalKey
	Kind                                          remoteproto.DeviceKind
	Name, State, ConfirmedBy, ConfirmJTI          string
	Generation                                    int64
	Subject                                       []byte
	CreatedAt, ExpiresAt, ConfirmedAt, LastUsedAt time.Time
}
type Request struct {
	RequestID, SessionID, ProfileID, WorkspaceID, ParentSessionID, Profile, Agent string
	Status, Reason, DecidedBy, DecisionJTI, WakeState                             string
	CreatedAt, ExpiresAt, DecidedAt                                               time.Time
	Subject                                                                       []byte
	OfferedSeconds                                                                []int64
	SubjectDigest, UseDigest, InputRequestID                                      string
	Fields                                                                        []Field
	Grant                                                                         *Grant
	Created                                                                       bool
}
type Grant struct {
	GrantID, RequestID, SessionID, Profile, Scope, State, UseDigest, ClaimedUseID string
	Fields                                                                        []Field
	CreatedAt, ExpiresAt                                                          time.Time
	Uses                                                                          int64
}
type UseRecord struct {
	ProfileID, WorkspaceID, Scope                                                     string `json:"-"`
	UseID, GrantID, SessionID, Destination, TerminalID, Result, ErrorCode, ApprovedBy string
	UsedAt                                                                            time.Time
	Fields                                                                            []Field
}

type Service interface {
	Request(ctx context.Context, caller Caller, input RequestInput) (Request, error)
	Approve(
		ctx context.Context,
		device ApproverDevice,
		requestID string,
		proof remoteproto.ApprovalProof,
	) (Request, error)
	Deny(ctx context.Context, actor Actor, requestID string) (Request, error)
	Cancel(ctx context.Context, caller Caller, requestID string) (Request, error)
	Revoke(ctx context.Context, actor Actor, grantID string) error
	AddApprover(ctx context.Context, device ApproverDevice, input ApproverInput) (Approver, error)
	ConfirmApprover(
		ctx context.Context,
		actor Actor,
		keyID, code string,
		proof *remoteproto.ApprovalProof,
	) (Approver, error)
	Lease(ctx context.Context, use Use) (Lease, error)
}
