package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrSessionDerivationExists reports a receipt already recorded for the same
// (workspace_id, idempotency_key); the losing registration writes nothing.
var ErrSessionDerivationExists = errors.New("store: session derivation receipt already exists")

// ErrSessionNotReplaceable reports a source that cannot take a replacement.
var ErrSessionNotReplaceable = errors.New("store: source cannot be replaced")

// SessionReplacedError identifies the successor when an operation refuses its predecessor.
type SessionReplacedError struct {
	SuccessorID string
	Delete      bool
}

func (e *SessionReplacedError) Error() string {
	if e.Delete {
		return fmt.Sprintf("Delete the conversation from its current session %s.", e.SuccessorID)
	}
	return fmt.Sprintf("This session was replaced by %s.", e.SuccessorID)
}

// SessionReplacementBlockedError describes work that must settle before replacement.
type SessionReplacementBlockedError struct {
	Work string
}

func (e *SessionReplacementBlockedError) Error() string {
	return "This session still has pending work."
}

// Derived-session seed modes and first-prompt states recorded in an outcome.
const (
	SessionDerivationSeedReplay     = "replay"
	SessionDerivationSeedNativeFork = "native_fork"

	SessionDerivationFirstPromptStaged   = "staged"
	SessionDerivationFirstPromptAdmitted = "admitted"
)

// SessionDerivationOutcome is the immutable answer recorded for one derive request.
type SessionDerivationOutcome struct {
	Branch                  string `json:"branch,omitempty"`
	CodeSource              string `json:"code_source,omitempty"`
	ForkedFromMoved         bool   `json:"forked_from_moved,omitzero"`
	UncommittedUnavailable  bool   `json:"uncommitted_unavailable,omitzero"`
	ReplaceSource           bool   `json:"replace_source,omitempty"`
	Seed                    string `json:"seed"`
	NativeState             string `json:"native_state,omitempty"`
	ACPSessionID            string `json:"acp_session_id,omitempty"`
	NativeForkError         string `json:"native_fork_error,omitempty"`
	NativeForkRefusalReason string `json:"native_fork_refusal_reason,omitempty"`
	OriginMessageID         string `json:"origin_message_id,omitempty"`
	OriginAgentName         string `json:"origin_agent_name,omitempty"`
	ThroughTurnID           string `json:"through_turn_id"`
	ReplayMessageCount      int    `json:"replay_message_count"`
	ReplayBytes             int    `json:"replay_bytes"`
	Truncated               bool   `json:"truncated"`
	OmittedCount            int    `json:"omitted_count"`
	SourceTurnInProgress    bool   `json:"source_turn_in_progress"`
	SourceEpoch             int64  `json:"source_epoch"`
	SourceGeneration        int64  `json:"source_generation"`
	SourceMaxSequence       int64  `json:"source_max_sequence"`
	FirstPrompt             string `json:"first_prompt"`
	FirstAdmissionKey       string `json:"first_admission_key,omitempty"`
}

// Validate checks the outcome enums recorded with a receipt.
func (o SessionDerivationOutcome) Validate() error {
	switch o.Seed {
	case SessionDerivationSeedReplay, SessionDerivationSeedNativeFork:
	default:
		return fmt.Errorf("store: unsupported session derivation seed %q", o.Seed)
	}
	switch o.FirstPrompt {
	case SessionDerivationFirstPromptStaged, SessionDerivationFirstPromptAdmitted:
	default:
		return fmt.Errorf("store: unsupported session derivation first prompt state %q", o.FirstPrompt)
	}
	if o.ReplayMessageCount < 0 || o.ReplayBytes < 0 || o.OmittedCount < 0 {
		return errors.New("store: session derivation outcome counters cannot be negative")
	}
	return nil
}

// SessionDerivationReceipt is the durable, never-deleted record of one derive request.
type SessionDerivationReceipt struct {
	WorkspaceID        string
	ProfileID          string
	IdempotencyKey     string
	RequestFingerprint string
	SourceSessionID    string
	ChildSessionID     string
	Kind               LineageKind
	Outcome            SessionDerivationOutcome
	CreatedAt          time.Time
	ChildDeletedAt     *time.Time
}

// Validate checks the receipt identity, kind, and outcome.
func (r SessionDerivationReceipt) Validate() error {
	for _, field := range []struct {
		value string
		name  string
	}{
		{r.ProfileID, "session derivation profile id"},
		{r.IdempotencyKey, "session derivation idempotency key"},
		{r.RequestFingerprint, "session derivation request fingerprint"},
		{r.SourceSessionID, "session derivation source session id"},
		{r.ChildSessionID, "session derivation child session id"},
	} {
		if err := requireField(field.value, field.name); err != nil {
			return err
		}
	}
	if !r.Kind.Derivation() {
		return fmt.Errorf("store: session derivation kind must be continue, fork, or side, got %q", r.Kind)
	}
	if strings.TrimSpace(r.SourceSessionID) == strings.TrimSpace(r.ChildSessionID) {
		return errors.New("store: session derivation child cannot be its own source")
	}
	return r.Outcome.Validate()
}

// SessionReplacementEdge identifies a source and its immediate successor.
type SessionReplacementEdge struct {
	SourceID string
	ChildID  string
}

// SessionDerivationStore persists derive receipts together with the child registration.
type SessionDerivationStore interface {
	// SessionReplacement reads the live successor of one replaced session.
	SessionReplacement(ctx context.Context, sessionID string) (string, error)
	SessionReplacements(ctx context.Context) (map[string]string, error)
	SessionReplacementSource(ctx context.Context, childID string) (string, error)
	PendingReplacementStops(ctx context.Context) ([]SessionReplacementEdge, error)
	// ReplacementStopEligible checks the edge and any required durable prompt admission.
	ReplacementStopEligible(ctx context.Context, sourceID, childID string) (bool, error)
	CurrentSessionReplacement(ctx context.Context, sessionID string) (string, error)
	// RegisterDerivedSession writes the child, its identity, its receipt, and any
	// replacement in one transaction. A duplicate key returns ErrSessionDerivationExists.
	RegisterDerivedSession(
		ctx context.Context,
		info *SessionInfo,
		identity SessionCreationIdentity,
		receipt SessionDerivationReceipt,
	) error
	// SessionDerivationReceipt loads one receipt by its workspace-scoped key.
	SessionDerivationReceipt(
		ctx context.Context,
		workspaceID string,
		idempotencyKey string,
		profileID string,
	) (SessionDerivationReceipt, bool, error)
	// MarkDerivationChildDeleted is called by the session delete path; the receipt survives.
	MarkDerivationChildDeleted(ctx context.Context, childSessionID string, at time.Time) error
}
