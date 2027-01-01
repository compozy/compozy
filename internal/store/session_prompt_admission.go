package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	commandpkg "github.com/compozy/compozy/internal/command"
)

const (
	SessionPromptOperationPrompt = "prompt"
	SessionPromptOperationSteer  = "steer"

	SessionPromptAdmissionReserved          = "reserved"
	SessionPromptAdmissionDispatchCommitted = "dispatch_committed"
	SessionPromptAdmissionCompleted         = "completed"
	SessionPromptAdmissionIndeterminate     = "indeterminate"
)

const (
	SessionPromptResultStatusAccepted     = "accepted"
	SessionPromptResultStatusQueued       = "queued"
	SessionPromptResultStatusSteering     = "steering"
	SessionPromptResultStatusInterrupting = "interrupting"
	SessionPromptResultStatusCanceled     = "canceled"
)

var (
	// ErrInstancePromptTargetChanged asks the named sender to re-resolve before admission.
	ErrInstancePromptTargetChanged        = errors.New("store: instance prompt target changed")
	ErrSessionSuperseded                  = errors.New("session_superseded")
	ErrSessionPromptAdmissionInProgress   = errors.New("store: session prompt admission is in progress")
	ErrSessionPromptIdempotencyConflict   = errors.New("store: session prompt idempotency conflict")
	ErrSessionPromptMessageConflict       = errors.New("store: session prompt message identity conflict")
	ErrSessionPromptDispatchIndeterminate = errors.New(
		"store: session prompt dispatch is indeterminate",
	)
)

// SessionSupersededError identifies the current main after a rotation.
type SessionSupersededError struct {
	CurrentMainSessionID string
}

var _ error = (*SessionSupersededError)(nil)

func (e *SessionSupersededError) Error() string {
	return fmt.Sprintf("%s: current main session %s", ErrSessionSuperseded, e.CurrentMainSessionID)
}

func (*SessionSupersededError) Unwrap() error { return ErrSessionSuperseded }

// SessionPromptAdmissionResult is the durable non-streaming result replayed for one admitted command.
type SessionPromptAdmissionResult struct {
	Status                string            `json:"status"`
	Mode                  string            `json:"mode,omitempty"`
	QueueEntryID          string            `json:"queue_entry_id,omitempty"`
	QueuePosition         int               `json:"queue_position,omitzero"`
	QueueGeneration       int64             `json:"queue_generation,omitzero"`
	HeldReason            string            `json:"held_reason,omitempty"`
	HeldInstanceID        string            `json:"held_instance_id,omitempty"`
	Delivery              string            `json:"delivery,omitempty"`
	SteerDelivery         SteerDeliveryMode `json:"steer_delivery,omitempty"`
	PreviousTurnID        string            `json:"previous_turn_id,omitempty"`
	NewTurnID             string            `json:"new_turn_id,omitempty"`
	CanceledQueuedEntries int               `json:"canceled_queued_entries,omitzero"`
	Goal                  json.RawMessage   `json:"goal,omitempty"`

	ToolGrant *SessionToolGrantResult `json:"tool_grant,omitempty"`
}

// SessionPromptAdmission is the durable command receipt for one external prompt or steer request.
type SessionPromptAdmission struct {
	ReplyRequestID     string `json:"-"`
	OriginSenderKey    string `json:"-"`
	ID                 string
	WorkspaceID        string
	SessionID          string
	MessageID          string
	IdempotencyKey     string
	Operation          string
	FingerprintVersion string
	RequestFingerprint string
	State              string
	Mode               string
	AuthoredText       string
	// Runtime preserves the resolved admission defaults for replay after dispatch.
	Runtime          *SessionInputRuntime
	SkillInvocations []commandpkg.Invocation
	// MentionsJSON is the JSON array of resolved composer mentions; blank persists as [].
	MentionsJSON           string
	BrowserAnnotationsJSON string
	// HumanIngress records that the human operator authored this input; unknown or agent authorship is false.
	HumanIngress        bool
	AppIngress          bool
	Origin              json.RawMessage
	Attachments         []SessionInputAttachment
	TurnID              string
	EventID             string
	Result              *SessionPromptAdmissionResult
	IndeterminateReason string
	CreatedAt           time.Time
	DispatchCommittedAt *time.Time
	CompletedAt         *time.Time
	UpdatedAt           time.Time
}

// SessionPromptAdmissionRequest carries immutable command identity and request material.
type SessionPromptAdmissionRequest struct {
	Interruption     *InterruptionAdmission `json:"-"`
	ReplyRequestID   string                 `json:"-"`
	RemoteVerifiedAt time.Time              `json:"-"`
	OriginSenderKey  string                 `json:"-"`
	ToolGrantPlan    PromptToolGrantPlan
	// InstanceTarget fences a named send against the current main inside admission.
	InstanceTarget *InstancePromptTarget
	// HumanSpawnOrigin inherits dispatch class only, never human permission or mention authority.
	HumanSpawnOrigin bool
	// DirectDispatch marks a prompt admitted against an idle session: its turn starts
	// directly, so a steer busy-mode default never applies and it carries reports.
	DirectDispatch           bool
	ID                       string
	WorkspaceID              string
	SessionID                string
	MessageID                string
	IdempotencyKey           string
	Operation                string
	FingerprintVersion       string
	RequestFingerprint       string
	LegacyRequestFingerprint string
	UnattributedFingerprint  string
	Mode                     string
	AuthoredText             string
	Runtime                  *SessionInputRuntime
	SkillInvocations         []commandpkg.Invocation
	// MentionsJSON is the JSON array of resolved composer mentions; blank persists as [].
	MentionsJSON           string
	BrowserAnnotationsJSON string
	// HumanIngress records that the human operator authored this input; unknown or agent authorship is false.
	HumanIngress bool
	AppIngress   bool
	Origin       json.RawMessage
	Attachments  []SessionInputAttachment
	TurnID       string
	EventID      string
	Now          time.Time
}

// InstancePromptTarget is an authenticated, profile-scoped address, never a session alias.
type InstancePromptTarget struct {
	ProfileID, WorkspaceID, AgentName string
}

// Normalize trims scalar and attachment fields, clones slices, and normalizes the request clock to UTC.
func (r SessionPromptAdmissionRequest) Normalize() SessionPromptAdmissionRequest {
	normalized := r
	normalized.ID = strings.TrimSpace(normalized.ID)
	normalized.WorkspaceID = strings.TrimSpace(normalized.WorkspaceID)
	normalized.SessionID = strings.TrimSpace(normalized.SessionID)
	normalized.MessageID = strings.TrimSpace(normalized.MessageID)
	normalized.IdempotencyKey = strings.TrimSpace(normalized.IdempotencyKey)
	normalized.Operation = strings.TrimSpace(normalized.Operation)
	normalized.FingerprintVersion = strings.TrimSpace(normalized.FingerprintVersion)
	normalized.RequestFingerprint = strings.TrimSpace(normalized.RequestFingerprint)
	normalized.Mode = strings.TrimSpace(normalized.Mode)
	normalized.AuthoredText = NormalizeSessionInputText(normalized.AuthoredText, normalized.Origin)
	normalized.Runtime = new(r.Runtime.Value().Normalize())
	normalized.SkillInvocations = append([]commandpkg.Invocation(nil), normalized.SkillInvocations...)
	normalized.MentionsJSON = NormalizeMentionsJSON(normalized.MentionsJSON)
	normalized.BrowserAnnotationsJSON = NormalizeBrowserAnnotationsJSON(normalized.BrowserAnnotationsJSON)
	normalized.OriginSenderKey = strings.TrimSpace(r.OriginSenderKey)
	if normalized.OriginSenderKey == "" && len(r.Origin) > 0 {
		var sender struct {
			SessionID           string `json:"session_id"`
			InvocationSessionID string `json:"invocation_session_id"`
		}
		if json.Unmarshal(r.Origin, &sender) == nil {
			normalized.OriginSenderKey = sender.SessionID
			if normalized.OriginSenderKey == "" {
				normalized.OriginSenderKey = sender.InvocationSessionID
			}
		}
	}
	normalized.Origin = append(json.RawMessage(nil), normalized.Origin...)
	normalized.Attachments = cloneSessionInputAttachments(normalized.Attachments)
	normalized.TurnID = strings.TrimSpace(normalized.TurnID)
	normalized.EventID = strings.TrimSpace(normalized.EventID)
	if normalized.Now.IsZero() {
		normalized.Now = time.Now().UTC()
	} else {
		normalized.Now = normalized.Now.UTC()
	}
	return normalized
}

// Validate ensures an admission has complete, stable identity before persistence.
func (r SessionPromptAdmissionRequest) Validate() error {
	normalized := r.Normalize()
	if err := validateSessionPromptOrigin(normalized.Origin); err != nil {
		return err
	}
	if err := validateBrowserAnnotationsJSON(normalized.BrowserAnnotationsJSON); err != nil {
		return err
	}
	if err := ValidateMentionsJSON(normalized.MentionsJSON); err != nil {
		return err
	}
	if err := ValidateSessionInputRuntime(*normalized.Runtime); err != nil {
		return err
	}
	switch {
	case normalized.ID == "":
		return errors.New("store: session prompt admission id is required")
	case normalized.SessionID == "":
		return errors.New("store: session prompt admission session id is required")
	case normalized.MessageID == "":
		return errors.New("store: session prompt admission message id is required")
	case normalized.IdempotencyKey == "":
		return errors.New("store: session prompt admission idempotency key is required")
	case normalized.FingerprintVersion == "":
		return errors.New("store: session prompt admission fingerprint version is required")
	case normalized.RequestFingerprint == "":
		return errors.New("store: session prompt admission request fingerprint is required")
	case normalized.AuthoredText == "" &&
		(normalized.Operation != SessionPromptOperationPrompt || normalized.Mode != SessionInputQueueModeInterrupt) &&
		len(normalized.Attachments) == 0 && normalized.BrowserAnnotationsJSON == "":
		return errors.New("store: session prompt admission authored text is required")
	case normalized.TurnID == "":
		return errors.New("store: session prompt admission turn id is required")
	case normalized.EventID == "":
		return errors.New("store: session prompt admission event id is required")
	}
	switch normalized.Operation {
	case SessionPromptOperationPrompt, SessionPromptOperationSteer:
		return nil
	default:
		return fmt.Errorf("store: invalid session prompt operation %q", normalized.Operation)
	}
}

// SessionPromptAdmissionStore persists command receipts and their queue-linked admission decisions.
type SessionPromptAdmissionStore interface {
	ReplaySessionPromptAdmission(
		ctx context.Context,
		request SessionPromptAdmissionRequest,
	) (SessionPromptAdmission, bool, error)
	ClaimSessionPromptAdmission(
		ctx context.Context,
		request SessionPromptAdmissionRequest,
	) (SessionPromptAdmission, bool, error)
	CommitSessionPromptDispatch(
		ctx context.Context,
		workspaceID string,
		sessionID string,
		idempotencyKey string,
		now time.Time,
	) error
	CompleteSessionPromptAdmission(
		ctx context.Context,
		workspaceID string,
		sessionID string,
		idempotencyKey string,
		result SessionPromptAdmissionResult,
		now time.Time,
	) (SessionPromptAdmission, error)
	MarkSessionPromptAdmissionIndeterminate(
		ctx context.Context,
		workspaceID string,
		sessionID string,
		idempotencyKey string,
		reason string,
		now time.Time,
	) error
	EnqueueAdmittedSessionInput(
		ctx context.Context,
		request SessionPromptAdmissionRequest,
		queueInput SessionInputQueueInsert,
	) (SessionPromptAdmission, SessionInputQueueEntry, int, bool, error)
	StageAdmittedSessionSteer(
		ctx context.Context,
		request SessionPromptAdmissionRequest,
		queueInput SessionInputQueueInsert,
	) (SessionPromptAdmission, SessionInputQueueEntry, bool, error)
}

func validateSessionPromptOrigin(origin json.RawMessage) error {
	if len(origin) > 0 && (!json.Valid(origin) || strings.TrimSpace(string(origin)) == "null") {
		return errors.New("store: invalid prompt origin")
	}
	return nil
}

// EmptyMentionsJSON is the persisted mentions_json of an input without composer mentions.
const EmptyMentionsJSON = "[]"

// NormalizeMentionsJSON trims raw and maps a blank value to EmptyMentionsJSON.
func NormalizeMentionsJSON(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return EmptyMentionsJSON
	}
	return trimmed
}

// ValidateMentionsJSON rejects a normalized mentions_json value that is not a JSON array.
func ValidateMentionsJSON(raw string) error {
	normalized := NormalizeMentionsJSON(raw)
	if normalized[0] != '[' || !json.Valid([]byte(normalized)) {
		return errors.New("store: mentions json must be a JSON array")
	}
	return nil
}

// An empty array has no fingerprint contribution and no event metadata.
func NormalizeBrowserAnnotationsJSON(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "[]" {
		return ""
	}
	return raw
}

func validateBrowserAnnotationsJSON(raw string) error {
	if raw == "" {
		return nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal([]byte(raw), &items); err != nil || len(items) == 0 {
		return errors.New("store: browser annotations require a nonempty JSON array")
	}
	return nil
}
