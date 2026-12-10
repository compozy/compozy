package execution

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
)

const terminalCommandIntentVersion = 2

// TerminalCommandKind identifies one durable non-lease terminal intent.
type TerminalCommandKind string

const (
	TerminalCommandCompleted      TerminalCommandKind = "completed"
	TerminalCommandFailed         TerminalCommandKind = "failed"
	TerminalCommandCanceled       TerminalCommandKind = "canceled"
	TerminalCommandNeedsAttention TerminalCommandKind = "needs_attention"
)

// TerminalCommandPhase records how far the external session stop effect progressed.
type TerminalCommandPhase string

const (
	TerminalCommandPhaseAdmitted      TerminalCommandPhase = "admitted"
	TerminalCommandPhaseStopRequested TerminalCommandPhase = "stop_requested"
	TerminalCommandPhaseStopConfirmed TerminalCommandPhase = "stop_confirmed"
)

// StopReason classifies why an execution session must physically stop before terminal settlement.
type StopReason string

const (
	StopReasonCompleted    StopReason = "completed"
	StopReasonFailed       StopReason = "failed"
	StopReasonCancellation StopReason = "cancellation"
	StopReasonRecovery     StopReason = "recovery"
)

// MutationFence captures the persisted ownership snapshot fenced by a durable terminal command.
type MutationFence struct {
	executionID    string
	loopRunID      string
	workspaceID    string
	profileID      string
	status         Status
	sessionID      string
	claimTokenHash string
	leaseUntil     time.Time
}

// NewMutationFence snapshots the current execution ownership fields for durable terminal CAS.
func NewMutationFence(exec *Execution) MutationFence {
	if exec == nil {
		return MutationFence{}
	}
	return MutationFence{
		executionID:    strings.TrimSpace(exec.ID),
		loopRunID:      strings.TrimSpace(exec.LoopRunID),
		workspaceID:    strings.TrimSpace(exec.WorkspaceID),
		profileID:      strings.TrimSpace(exec.ProfileID),
		status:         exec.Status.Normalize(),
		sessionID:      strings.TrimSpace(exec.SessionID),
		claimTokenHash: strings.TrimSpace(exec.ClaimTokenHash),
		leaseUntil:     exec.LeaseUntil.UTC(),
	}
}

func (f MutationFence) ExecutionID() string    { return f.executionID }
func (f MutationFence) LoopRunID() string      { return f.loopRunID }
func (f MutationFence) WorkspaceID() string    { return f.workspaceID }
func (f MutationFence) ProfileID() string      { return f.profileID }
func (f MutationFence) Status() Status         { return f.status }
func (f MutationFence) SessionID() string      { return f.sessionID }
func (f MutationFence) ClaimTokenHash() string { return f.claimTokenHash }
func (f MutationFence) LeaseUntil() time.Time  { return f.leaseUntil }

// CancellationIntent describes one durable execution cancellation request.
type CancellationIntent struct {
	Reason   string          `json:"reason,omitempty"`
	Metadata json.RawMessage `json:"metadata,omitempty"`
}

// RecoveryAudit records boot-recovery provenance embedded in a failure terminal command.
type RecoveryAudit struct {
	Action            BootRecoveryAction `json:"action"`
	Reason            string             `json:"reason"`
	SessionState      string             `json:"session_state,omitempty"`
	Classification    string             `json:"classification,omitempty"`
	Detail            string             `json:"detail,omitempty"`
	StopRequired      bool               `json:"stop_required"`
	PreviousStatus    Status             `json:"previous_status"`
	PreviousSessionID string             `json:"previous_session_id,omitempty"`
}

type terminalCommandIntent struct {
	Version       int                 `json:"version"`
	Result        json.RawMessage     `json:"result,omitempty"`
	Failure       *Failure            `json:"failure,omitzero"`
	Cancellation  *CancellationIntent `json:"cancellation,omitzero"`
	Diagnostic    string              `json:"diagnostic,omitempty"`
	StopRequired  bool                `json:"stop_required"`
	StopReason    StopReason          `json:"stop_reason,omitempty"`
	RecoveryAudit *RecoveryAudit      `json:"recovery_audit,omitzero"`
}

type terminalCommandTimestamps struct {
	commandAt  time.Time
	admittedAt time.Time
	updatedAt  time.Time
}

// TerminalCommand is an opaque durable receipt plus immutable terminal intent persisted in
// loop_execution_terminal_commands. An admitted terminal intent finishes before successors admit.
type TerminalCommand struct {
	commandID string
	kind      TerminalCommandKind
	phase     TerminalCommandPhase
	fence     MutationFence
	intent    terminalCommandIntent
	actor     actor.Context
	*terminalCommandTimestamps
}

// TerminalCommandRecord is the store-facing serialized representation for SQLite persistence.
type TerminalCommandRecord struct {
	CommandID        string
	ExecutionID      string
	LoopRunID        string
	ProfileID        string
	WorkspaceID      string
	Kind             TerminalCommandKind
	Phase            TerminalCommandPhase
	SourceStatus     Status
	SourceSession    string
	SourceClaimHash  string
	SourceLeaseUntil time.Time
	IntentJSON       json.RawMessage
	ActorJSON        json.RawMessage
	CommandAt        time.Time
	AdmittedAt       time.Time
	UpdatedAt        time.Time
}

func newTerminalCommand(
	commandID string,
	previous *Execution,
	kind TerminalCommandKind,
	intent terminalCommandIntent,
	principal actor.Context,
	commandAt time.Time,
) (TerminalCommand, error) {
	if previous == nil {
		return TerminalCommand{}, fmt.Errorf("%w: terminal command requires previous execution", ErrValidation)
	}
	at := commandAt.UTC()
	command := TerminalCommand{
		commandID: strings.TrimSpace(commandID),
		kind:      kind,
		phase:     TerminalCommandPhaseAdmitted,
		fence:     NewMutationFence(previous),
		intent:    cloneTerminalCommandIntent(intent),
		actor:     principal,
		terminalCommandTimestamps: &terminalCommandTimestamps{
			commandAt: at, admittedAt: at, updatedAt: at,
		},
	}
	if err := command.validate(); err != nil {
		return TerminalCommand{}, err
	}
	return command, nil
}

// NewCompletionTerminalCommand creates a durable completion intent requiring physical session stop when bound.
func NewCompletionTerminalCommand(
	commandID string,
	previous *Execution,
	result json.RawMessage,
	principal actor.Context,
	commandAt time.Time,
) (TerminalCommand, error) {
	if previous == nil {
		return TerminalCommand{}, fmt.Errorf(
			"%w: completion terminal command requires previous execution",
			ErrValidation,
		)
	}
	return newTerminalCommand(commandID, previous, TerminalCommandCompleted, terminalCommandIntent{
		Version:      terminalCommandIntentVersion,
		Result:       cloneRawJSON(result),
		StopRequired: strings.TrimSpace(previous.SessionID) != "",
		StopReason:   StopReasonCompleted,
	}, principal, commandAt)
}

// NewFailureTerminalCommand creates a durable failure intent with optional boot-recovery audit.
func NewFailureTerminalCommand(
	commandID string,
	previous *Execution,
	failure Failure,
	principal actor.Context,
	commandAt time.Time,
	stopSession bool,
	recoveryAudit *RecoveryAudit,
) (TerminalCommand, error) {
	if previous == nil {
		return TerminalCommand{}, fmt.Errorf("%w: failure terminal command requires previous execution", ErrValidation)
	}
	normalized, err := failure.normalize()
	if err != nil {
		return TerminalCommand{}, err
	}
	intent := terminalCommandIntent{
		Version:      terminalCommandIntentVersion,
		Failure:      &Failure{Error: normalized.Error, Metadata: cloneRawJSON(normalized.Metadata)},
		StopRequired: stopSession && strings.TrimSpace(previous.SessionID) != "",
		StopReason:   StopReasonFailed,
	}
	if recoveryAudit != nil {
		audit := *recoveryAudit
		intent.RecoveryAudit = &audit
		if audit.StopRequired {
			intent.StopReason = StopReasonRecovery
		}
	}
	return newTerminalCommand(commandID, previous, TerminalCommandFailed, intent, principal, commandAt)
}

// NewCancellationTerminalCommand creates a durable cancellation intent that stops active sessions.
func NewCancellationTerminalCommand(
	commandID string,
	previous *Execution,
	cancel CancellationIntent,
	principal actor.Context,
	commandAt time.Time,
) (TerminalCommand, error) {
	if previous == nil {
		return TerminalCommand{}, fmt.Errorf(
			"%w: cancellation terminal command requires previous execution",
			ErrValidation,
		)
	}
	status := previous.Status.Normalize()
	activeSession := (status == StatusStarting || status == StatusRunning) &&
		strings.TrimSpace(previous.SessionID) != ""
	return newTerminalCommand(commandID, previous, TerminalCommandCanceled, terminalCommandIntent{
		Version: terminalCommandIntentVersion,
		Cancellation: &CancellationIntent{
			Reason:   actor.RedactClaimTokens(strings.TrimSpace(cancel.Reason)),
			Metadata: cloneRawJSON(cancel.Metadata),
		},
		StopRequired: activeSession,
		StopReason:   StopReasonCancellation,
	}, principal, commandAt)
}

// NewNeedsAttentionTerminalCommand creates a durable needs_attention intent without session stop.
func NewNeedsAttentionTerminalCommand(
	commandID string,
	previous *Execution,
	diagnostic string,
	principal actor.Context,
	commandAt time.Time,
) (TerminalCommand, error) {
	return newTerminalCommand(commandID, previous, TerminalCommandNeedsAttention, terminalCommandIntent{
		Version:    terminalCommandIntentVersion,
		Diagnostic: actor.RedactClaimTokens(strings.TrimSpace(diagnostic)),
	}, principal, commandAt)
}

// RestoreTerminalCommand validates and restores one persisted loop_execution_terminal_commands row.
func RestoreTerminalCommand(record TerminalCommandRecord) (TerminalCommand, error) {
	var intent terminalCommandIntent
	if err := decodeTerminalCommandJSON("intent", record.IntentJSON, &intent); err != nil {
		return TerminalCommand{}, err
	}
	var principal actor.Context
	if err := decodeTerminalCommandJSON("actor", record.ActorJSON, &principal); err != nil {
		return TerminalCommand{}, err
	}
	command := TerminalCommand{
		commandID: strings.TrimSpace(record.CommandID),
		kind:      record.Kind,
		phase:     record.Phase,
		fence: MutationFence{
			executionID:    strings.TrimSpace(record.ExecutionID),
			loopRunID:      strings.TrimSpace(record.LoopRunID),
			workspaceID:    strings.TrimSpace(record.WorkspaceID),
			profileID:      strings.TrimSpace(record.ProfileID),
			status:         record.SourceStatus.Normalize(),
			sessionID:      strings.TrimSpace(record.SourceSession),
			claimTokenHash: strings.TrimSpace(record.SourceClaimHash),
			leaseUntil:     record.SourceLeaseUntil.UTC(),
		},
		intent: cloneTerminalCommandIntent(intent),
		actor:  principal,
		terminalCommandTimestamps: &terminalCommandTimestamps{
			commandAt:  record.CommandAt.UTC(),
			admittedAt: record.AdmittedAt.UTC(),
			updatedAt:  record.UpdatedAt.UTC(),
		},
	}
	if err := command.validate(); err != nil {
		return TerminalCommand{}, err
	}
	return command, nil
}

func decodeTerminalCommandJSON(path string, raw json.RawMessage, target any) error {
	if !json.Valid(raw) {
		return fmt.Errorf("%w: terminal command %s must contain valid JSON", ErrValidation, path)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("execution: decode terminal command %s: %w", path, errors.Join(ErrValidation, err))
	}
	return nil
}

// Record returns an isolated persistence representation of the terminal command.
func (c TerminalCommand) Record() (TerminalCommandRecord, error) {
	if err := c.validate(); err != nil {
		return TerminalCommandRecord{}, err
	}
	intentJSON, err := json.Marshal(c.intent)
	if err != nil {
		return TerminalCommandRecord{}, fmt.Errorf("execution: encode terminal command intent: %w", err)
	}
	actorJSON, err := json.Marshal(c.actor)
	if err != nil {
		return TerminalCommandRecord{}, fmt.Errorf("execution: encode terminal command actor: %w", err)
	}
	return TerminalCommandRecord{
		CommandID:        c.commandID,
		ExecutionID:      c.fence.executionID,
		LoopRunID:        c.fence.loopRunID,
		ProfileID:        c.fence.profileID,
		WorkspaceID:      c.fence.workspaceID,
		Kind:             c.kind,
		Phase:            c.phase,
		SourceStatus:     c.fence.status,
		SourceSession:    c.fence.sessionID,
		SourceClaimHash:  c.fence.claimTokenHash,
		SourceLeaseUntil: c.fence.leaseUntil,
		IntentJSON:       intentJSON,
		ActorJSON:        actorJSON,
		CommandAt:        c.commandAt,
		AdmittedAt:       c.admittedAt,
		UpdatedAt:        c.updatedAt,
	}, nil
}

// SameIntent reports whether two terminal commands express the exact same semantic terminal transition.
func (c TerminalCommand) SameIntent(other TerminalCommand) bool {
	if c.kind != other.kind ||
		c.fence.executionID != other.fence.executionID ||
		c.fence.loopRunID != other.fence.loopRunID ||
		c.fence.workspaceID != other.fence.workspaceID ||
		c.fence.profileID != other.fence.profileID ||
		c.actor != other.actor {
		return false
	}
	left, leftErr := json.Marshal(c.intent)
	right, rightErr := json.Marshal(other.intent)
	return leftErr == nil && rightErr == nil && bytes.Equal(left, right)
}

func (c TerminalCommand) CommandID() string              { return c.commandID }
func (c TerminalCommand) ExecutionID() string            { return c.fence.executionID }
func (c TerminalCommand) LoopRunID() string              { return c.fence.loopRunID }
func (c TerminalCommand) ProfileID() string              { return c.fence.profileID }
func (c TerminalCommand) WorkspaceID() string            { return c.fence.workspaceID }
func (c TerminalCommand) Kind() TerminalCommandKind      { return c.kind }
func (c TerminalCommand) Phase() TerminalCommandPhase    { return c.phase }
func (c TerminalCommand) Fence() MutationFence           { return c.fence }
func (c TerminalCommand) Actor() actor.Context           { return c.actor }
func (c TerminalCommand) StopRequired() bool             { return c.intent.StopRequired }
func (c TerminalCommand) StopReason() StopReason         { return c.intent.StopReason }
func (c TerminalCommand) ResultPayload() json.RawMessage { return cloneRawJSON(c.intent.Result) }
func (c TerminalCommand) Diagnostic() string             { return c.intent.Diagnostic }
func (c TerminalCommand) FailureIntent() *Failure {
	if c.intent.Failure == nil {
		return nil
	}
	f := *c.intent.Failure
	f.Metadata = cloneRawJSON(f.Metadata)
	return &f
}
func (c TerminalCommand) CancellationIntent() *CancellationIntent {
	if c.intent.Cancellation == nil {
		return nil
	}
	ci := *c.intent.Cancellation
	ci.Metadata = cloneRawJSON(ci.Metadata)
	return &ci
}
func (c TerminalCommand) RecoveryAudit() *RecoveryAudit {
	if c.intent.RecoveryAudit == nil {
		return nil
	}
	audit := *c.intent.RecoveryAudit
	return &audit
}
func (c TerminalCommand) CommandAt() time.Time {
	if c.terminalCommandTimestamps == nil {
		return time.Time{}
	}
	return c.commandAt
}

// Advance returns the next valid durable stop-effect phase.
func (c TerminalCommand) Advance(phase TerminalCommandPhase, updatedAt time.Time) (TerminalCommand, error) {
	if c.terminalCommandTimestamps == nil || !c.StopRequired() ||
		(c.phase == TerminalCommandPhaseAdmitted && phase != TerminalCommandPhaseStopRequested) ||
		(c.phase == TerminalCommandPhaseStopRequested && phase != TerminalCommandPhaseStopConfirmed) ||
		c.phase == TerminalCommandPhaseStopConfirmed {
		return TerminalCommand{}, fmt.Errorf(
			"%w: terminal command cannot advance from %q to %q",
			ErrInvalidStatusTransition,
			c.phase,
			phase,
		)
	}
	cloned := c
	cloned.terminalCommandTimestamps = new(*c.terminalCommandTimestamps)
	cloned.phase = phase
	cloned.updatedAt = updatedAt.UTC()
	if err := cloned.validate(); err != nil {
		return TerminalCommand{}, err
	}
	return cloned, nil
}

func cloneTerminalCommandIntent(intent terminalCommandIntent) terminalCommandIntent {
	cloned := intent
	cloned.Result = cloneRawJSON(intent.Result)
	if intent.Failure != nil {
		f := *intent.Failure
		f.Metadata = cloneRawJSON(f.Metadata)
		cloned.Failure = &f
	}
	if intent.Cancellation != nil {
		ci := *intent.Cancellation
		ci.Metadata = cloneRawJSON(ci.Metadata)
		cloned.Cancellation = &ci
	}
	if intent.RecoveryAudit != nil {
		cloned.RecoveryAudit = new(*intent.RecoveryAudit)
	}
	return cloned
}
