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
	// SessionInputQueueModeQueue stores operator input to run after the active turn ends.
	SessionInputQueueModeQueue = "queue"
	// SessionInputQueueModeSteer stores operator guidance that replaces the active turn.
	SessionInputQueueModeSteer = "steer"
	// SessionInputQueueModeInterrupt stores replacement input after an explicit interrupt.
	SessionInputQueueModeInterrupt = "interrupt"
)

const (
	// SessionInputDeliveryNone reports commands that do not submit replacement input.
	SessionInputDeliveryNone = "none"
	// SessionInputDeliveryDirect streams input immediately on an idle session.
	SessionInputDeliveryDirect = "direct"
	// SessionInputDeliveryAfterTurn dispatches input after the active turn settles.
	SessionInputDeliveryAfterTurn = "after_turn"
	// SessionInputDeliveryInterruptThenPrompt interrupts the target turn before dispatch.
	SessionInputDeliveryInterruptThenPrompt = "interrupt_then_prompt"
)

const (
	SessionInputQueueStatusQueued      = "queued"
	SessionInputQueueStatusDispatching = "dispatching"
	SessionInputQueueStatusSent        = "sent"
	SessionInputQueueStatusFailed      = "failed"
	SessionInputQueueStatusCanceled    = "canceled"
)

var (
	//nolint:revive,staticcheck // This sentinel carries the exact public queue mutation refusal message.
	ErrSessionInputAgentAuthored = errors.New(
		"This message was sent by another session and can't be edited. Cancel it instead.",
	)
	// ErrSessionInputQueueFull reports that accepting an entry would exceed the configured capacity.
	ErrSessionInputQueueFull = errors.New("store: session input queue full")
	// ErrSessionInputQueueEntryNotFound reports that a queued input entry does not exist for a session.
	ErrSessionInputQueueEntryNotFound = errors.New("store: session input queue entry not found")
	// ErrSessionInputQueueEntryNotQueued reports that a pending input has already left the mutable queue state.
	ErrSessionInputQueueEntryNotQueued = errors.New("store: session input queue entry is not queued")
	// ErrSessionInputMutationConflict reports reuse of a mutation identity with different input.
	ErrSessionInputMutationConflict = errors.New("store: session input mutation identity conflict")
)

// SessionInputRuntime is the immutable runtime selection captured when busy
// input is admitted. It intentionally uses storage-native fields so queued
// work remains independent from the live session binding and selector state.
type SessionInputRuntime struct {
	Provider        string
	Model           string
	ReasoningEffort string
	Speed           string
	ACPOptions      []SessionACPOptionSelection
}

// Value preserves the default selection when a prompt has no runtime override.
func (r *SessionInputRuntime) Value() SessionInputRuntime {
	if r == nil {
		return SessionInputRuntime{}
	}
	return *r
}

// Normalize returns the canonical persisted runtime selection.
func (r SessionInputRuntime) Normalize() SessionInputRuntime {
	r.Provider = strings.TrimSpace(r.Provider)
	r.Model = strings.TrimSpace(r.Model)
	r.ReasoningEffort = strings.TrimSpace(r.ReasoningEffort)
	r.Speed = strings.TrimSpace(r.Speed)
	r.ACPOptions = NormalizeSessionACPOptionSelections(r.ACPOptions)
	return r
}

// InstancePauseTrip is the committed snapshot of a pause caused by a queue dispatch.
// It must survive a concurrent resume without turning the pause event into an active event.
type InstancePauseTrip struct {
	InstanceID, ProfileID, WorkspaceID, AgentName, MainSessionID, Reason string
	CreatedAt, PausedAt                                                  time.Time
}

// ErrDailyBudgetTurnBlocked denotes an autonomous turn rejected before its
// durable dispatch claim. A human operator may resume the paused instance
// only after its current daily budget becomes eligible again.
var ErrDailyBudgetTurnBlocked = errors.New("store: daily instance budget blocks the next autonomous turn")

// ErrDailyBudgetRecoveryPending asks a dispatcher to retry before claiming work.
var ErrDailyBudgetRecoveryPending = errors.New("store: daily budget usage reconciliation pending")

// DailyBudgetTurnBlockedError preserves the just-committed pause trip so the
// daemon can apply normal pause side effects after the SQLite transaction.
type DailyBudgetTurnBlockedError struct {
	PausedInstance *InstancePauseTrip
}

func (e *DailyBudgetTurnBlockedError) Error() string { return ErrDailyBudgetTurnBlocked.Error() }

func (e *DailyBudgetTurnBlockedError) Unwrap() error { return ErrDailyBudgetTurnBlocked }

// SessionInputHold summarizes queued input blocked by an instance pause.
type SessionInputHold struct {
	InstanceID, Reason string
	Since              time.Time
}

// SessionInputQueueEntry is one persisted busy-input item.
type SessionInputQueueEntry struct {
	OriginSenderKey string `json:"-"`
	HeldReason      string
	HeldInstanceID  string
	Held            bool
	PausedInstance  *InstancePauseTrip
	// SteerDeferredByBudget marks the transaction that converted a live reservation into after-turn delivery.
	SteerDeferredByBudget bool `json:"-"`
	Priority              int
	// SupersededIDs identifies entries canceled by the transaction creating this input.
	SupersededIDs     []string
	SupersededBy      string
	ID                string
	SessionID         string
	PromptAdmissionID string
	MessageID         string
	IdempotencyKey    string
	TurnID            string
	TargetTurnID      string
	EventID           string
	Status            string
	Mode              string
	Delivery          string
	SteerDelivery     SteerDeliveryMode
	Text              string
	Runtime           SessionInputRuntime
	SkillInvocations  []commandpkg.Invocation
	// MentionsJSON is the JSON array of resolved composer mentions; blank persists as [].
	MentionsJSON           string
	BrowserAnnotationsJSON string
	// HumanIngress records that the human operator authored this input; unknown or agent authorship is false.
	HumanIngress      bool
	AppIngress        bool
	Origin            json.RawMessage
	OriginClass       string
	OriginSessionID   string
	Attachments       []SessionInputAttachment
	SessionGeneration int64
	TaskRunID         string
	RunGeneration     *int64
	LoopRunID         string
	OwnerKind         string
	SyntheticPrompt   *SessionInputSyntheticPrompt
	QuotaWait         *SessionInputQuotaWait
	// RestoredTurnID names the refused turn that recorded this input. It is empty for every other row.
	RestoredTurnID           string `json:"-"`
	OwnerEpoch               *int64
	BindingEpoch             *int64
	PromptID                 string
	PromptKind               string
	OperationUsageBaseTokens *int64
	PromptAttempt            int
	Dispatchable             bool
	DispatchTokenHash        string
	AttemptCount             int
	EnqueuedAt               time.Time
	ActivatedAt              *time.Time
	DispatchStartedAt        *time.Time
	SentAt                   *time.Time
	FailedAt                 *time.Time
	FailureSummary           string
	CanceledAt               *time.Time
	FenceKind                string
	FenceDisposition         string
	FenceReasonCode          string
	FencedAt                 *time.Time
	TerminalEventStartSeq    *int64
	TerminalEventEndSeq      *int64
	TerminalKind             string
	TerminalStopReason       string
	TerminalDisposition      string
	TerminalReasonCode       string
	TerminalTokensReported   bool
	TerminalTokensUsed       *int64
	TerminalAt               *time.Time
	UpdatedAt                time.Time
}

// OriginMutationPermissions reports allowed edits and promotions independently of current
// dispatch priority. Promotion of a peer or component preserves its content and identity.
func (entry *SessionInputQueueEntry) OriginMutationPermissions() (edit, promote bool) {
	if entry.OwnerKind != "" || entry.QuotaWait != nil {
		return false, false
	}
	if len(entry.Origin) == 0 {
		return true, true
	}
	var origin struct {
		Kind      string `json:"kind"`
		SessionID string `json:"session_id"`
	}
	if json.Unmarshal(entry.Origin, &origin) != nil {
		return false, false
	}
	switch origin.Kind {
	case "operator":
		return true, true
	case sessionInputOriginKindSession:
		return false, strings.TrimSpace(origin.SessionID) != ""
	case SessionInputOriginKindComponent:
		return false, true
	default:
		return false, false
	}
}

// MatchesRequestedDelivery includes a steer that was accepted with after-turn fallback.
func (entry *SessionInputQueueEntry) MatchesRequestedDelivery(delivery string) bool {
	return entry.Delivery == delivery ||
		(entry.Mode == SessionInputQueueModeSteer &&
			delivery == SessionInputDeliveryInterruptThenPrompt &&
			entry.Delivery == SessionInputDeliveryAfterTurn &&
			entry.SteerDelivery == SteerDeliveryAfterTurn)
}

// SessionInputQueueSummary captures the current generation and pending entries for recap/status reads.
type SessionInputQueueSummary struct {
	SessionID       string
	Generation      int64
	PendingActive   int
	PendingQueued   int
	PendingSteer    int
	PendingLeased   int
	PendingLeaseIDs []string
}

// SessionInputQueueInsert captures the atomic insert request for busy input.
type SessionInputQueueInsert struct {
	OriginSenderKey string `json:"-"`
	Priority        int
	OwnerKind       string
	SyntheticPrompt *SessionInputSyntheticPrompt
	QuotaWait       *SessionInputQuotaWait
	// RestoredTurnID names the refused turn that recorded this input. Only the restore of a refused batch sets it.
	RestoredTurnID string                    `json:"-"`
	Refused        *SessionInputRefusedBatch `json:"-"`
	// ReplaceQueuedWait lets a continuation replace the queued quota wait row of the same source turn.
	ReplaceQueuedWait bool `json:"-"`
	ID                string
	SessionID         string
	PromptAdmissionID string
	MessageID         string
	IdempotencyKey    string
	TurnID            string
	TargetTurnID      string
	EventID           string
	Mode              string
	Delivery          string
	SteerDelivery     SteerDeliveryMode
	Text              string
	Runtime           *SessionInputRuntime
	SkillInvocations  []commandpkg.Invocation
	// MentionsJSON is the JSON array of resolved composer mentions; blank persists as [].
	MentionsJSON           string
	BrowserAnnotationsJSON string
	Origin                 json.RawMessage
	// OriginClass and OriginSessionID default from OwnerKind and Origin; set
	// OriginClass explicitly only when a human re-authors an agent row.
	OriginClass     string
	OriginSessionID string
	// Supersede cancels the same sender's older undispatched messages to this session in the
	// transaction that inserts this agent-authored queue entry.
	Supersede bool
	// HumanIngress records that the human operator authored this input; unknown or agent authorship is false.
	HumanIngress      bool
	AppIngress        bool
	HumanSpawnOrigin  bool
	Attachments       []SessionInputAttachment
	SessionGeneration int64
	TaskRunID         string
	RunGeneration     *int64
	QueueCap          int
	Now               time.Time
}

// Normalize trims scalar and attachment fields, clones slices, and normalizes the request clock to UTC.
func (r SessionInputQueueInsert) Normalize() SessionInputQueueInsert {
	normalized := r
	normalized.ID = strings.TrimSpace(normalized.ID)
	normalized.SessionID = strings.TrimSpace(normalized.SessionID)
	normalized.PromptAdmissionID = strings.TrimSpace(normalized.PromptAdmissionID)
	normalized.MessageID = strings.TrimSpace(normalized.MessageID)
	normalized.IdempotencyKey = strings.TrimSpace(normalized.IdempotencyKey)
	normalized.TurnID = strings.TrimSpace(normalized.TurnID)
	normalized.TargetTurnID = strings.TrimSpace(normalized.TargetTurnID)
	normalized.EventID = strings.TrimSpace(normalized.EventID)
	normalized.Mode = strings.TrimSpace(normalized.Mode)
	normalized.Delivery = strings.TrimSpace(normalized.Delivery)
	if normalized.Delivery == "" {
		normalized.Delivery = SessionInputDeliveryAfterTurn
	}
	normalized.Text = NormalizeSessionInputText(normalized.Text, normalized.Origin)
	// Each normalized insert owns its runtime, including the default selection.
	normalized.Runtime = new(r.Runtime.Value().Normalize())
	normalized.SkillInvocations = append([]commandpkg.Invocation(nil), normalized.SkillInvocations...)
	normalized.MentionsJSON = NormalizeMentionsJSON(normalized.MentionsJSON)
	normalized.BrowserAnnotationsJSON = NormalizeBrowserAnnotationsJSON(normalized.BrowserAnnotationsJSON)
	normalized.Origin = append(json.RawMessage(nil), normalized.Origin...)
	normalized.Attachments = cloneSessionInputAttachments(normalized.Attachments)
	normalized.TaskRunID = strings.TrimSpace(normalized.TaskRunID)
	normalized.OwnerKind = strings.TrimSpace(normalized.OwnerKind)
	normalized.SyntheticPrompt = normalized.SyntheticPrompt.Clone()
	normalized.QuotaWait = normalized.QuotaWait.Normalize()
	normalized.RestoredTurnID = strings.TrimSpace(normalized.RestoredTurnID)
	normalized = normalized.normalizeOriginClass()
	if normalized.Now.IsZero() {
		normalized.Now = time.Now().UTC()
	} else {
		normalized.Now = normalized.Now.UTC()
	}
	return normalized
}

// Validate ensures the insert request can be persisted.
func (r SessionInputQueueInsert) Validate() error {
	normalized := r.Normalize()
	if err := normalized.validateSyntheticPrompt(); err != nil {
		return err
	}
	if err := normalized.validateQuotaWait(); err != nil {
		return err
	}
	if err := normalized.validateRestoredTurn(); err != nil {
		return err
	}
	if err := validateBrowserAnnotationsJSON(normalized.BrowserAnnotationsJSON); err != nil {
		return err
	}
	if err := ValidateMentionsJSON(normalized.MentionsJSON); err != nil {
		return err
	}
	if err := normalized.SteerDelivery.Validate(); err != nil {
		return err
	}
	if normalized.SteerDelivery != "" && normalized.Mode != SessionInputQueueModeSteer {
		return errors.New("store: steer delivery requires steer input")
	}
	if err := ValidateSessionInputRuntime(*normalized.Runtime); err != nil {
		return err
	}
	switch {
	case normalized.ID == "":
		return errors.New("store: session input queue id is required")
	case normalized.SessionID == "":
		return errors.New("store: session input queue session id is required")
	case normalized.Text == "" && len(normalized.Attachments) == 0 && normalized.BrowserAnnotationsJSON == "":
		return errors.New("store: session input queue text is required")
	case normalized.QueueCap <= 0:
		return fmt.Errorf("store: session input queue cap must be positive: %d", normalized.QueueCap)
	}
	return normalized.validateModeAndDelivery()
}

func (r *SessionInputQueueInsert) validateQuotaWait() error {
	if err := r.QuotaWait.Validate(); err != nil {
		return err
	}
	if r.QuotaWait == nil {
		return nil
	}
	if r.Mode != SessionInputQueueModeQueue {
		return errors.New("store: quota wait input requires queue mode")
	}
	if r.SyntheticPrompt != nil && r.SyntheticPrompt.CoalesceKey != "" {
		return errors.New("store: quota wait input cannot set coalesce key")
	}
	return nil
}

func (r *SessionInputQueueInsert) validateModeAndDelivery() error {
	switch r.OriginClass {
	case SessionInputOriginClassHuman, SessionInputOriginClassAgent, SessionInputOriginClassSynthetic:
	default:
		return fmt.Errorf("store: invalid session input origin class %q", r.OriginClass)
	}
	switch r.Mode {
	case SessionInputQueueModeQueue:
		if r.Delivery != SessionInputDeliveryAfterTurn {
			return fmt.Errorf("store: queue input delivery must be %q", SessionInputDeliveryAfterTurn)
		}
	case SessionInputQueueModeSteer, SessionInputQueueModeInterrupt:
		if r.Delivery != SessionInputDeliveryInterruptThenPrompt {
			return fmt.Errorf(
				"store: %s input delivery must be %q",
				r.Mode,
				SessionInputDeliveryInterruptThenPrompt,
			)
		}
		if r.TargetTurnID == "" {
			return fmt.Errorf("store: %s input target turn id is required", r.Mode)
		}
	default:
		return fmt.Errorf("store: invalid session input queue mode %q", r.Mode)
	}
	return nil
}

// SessionInputQueueStore persists operator busy-input entries.
type SessionInputQueueStore interface {
	EnqueueSessionInput(
		ctx context.Context,
		req SessionInputQueueInsert,
	) (SessionInputQueueEntry, int, error)
	EnqueueInterruptSessionInput(
		ctx context.Context,
		req SessionInputQueueInsert,
	) (SessionInputQueueEntry, int, error)
	StageSessionSteer(
		ctx context.Context,
		req SessionInputQueueInsert,
	) (SessionInputQueueEntry, error)
	ListPendingSessionInputs(ctx context.Context, sessionID string) ([]SessionInputQueueEntry, error)
	ReplaceSessionInput(
		ctx context.Context,
		sessionID string,
		entryID string,
		replacement SessionInputQueueInsert,
	) (SessionInputQueueEntry, bool, error)
	PromoteSessionInputToSteer(
		ctx context.Context,
		sessionID string,
		entryID string,
		replacement SessionInputQueueInsert,
	) (SessionInputQueueEntry, bool, error)
	ClaimNextSessionInput(
		ctx context.Context,
		sessionID string,
		now time.Time,
	) (SessionInputQueueEntry, bool, error)
	ClaimSelectedSessionInput(
		ctx context.Context, sessionID, expectedID string, now time.Time,
		deferredInputIDs ...string,
	) (SessionInputQueueEntry, bool, error)
	PeekNextSessionInput(
		ctx context.Context,
		sessionID string,
		deferredInputIDs ...string,
	) (SessionInputQueueEntry, bool, error)
	GetSessionInputQueueEntry(
		ctx context.Context,
		sessionID string,
		entryID string,
	) (SessionInputQueueEntry, error)
	MarkSessionInputSent(
		ctx context.Context,
		sessionID string,
		entryID string,
		now time.Time,
	) error
	ReleaseSessionInput(ctx context.Context, sessionID string, entryID string, now time.Time) error
	MarkSessionInputFailed(
		ctx context.Context,
		sessionID string,
		entryID string,
		summary string,
		now time.Time,
	) error
	CancelSessionInput(
		ctx context.Context,
		sessionID string,
		entryID string,
		now time.Time,
	) (SessionInputQueueEntry, error)
	CancelPendingSessionInputs(
		ctx context.Context,
		sessionID string,
		generation int64,
		now time.Time,
	) (int, error)
	AdvanceSessionInputGeneration(ctx context.Context, sessionID string, now time.Time) (int64, error)
	CurrentSessionInputGeneration(ctx context.Context, sessionID string) (int64, error)
	SessionInputQueueSummary(ctx context.Context, sessionID string) (SessionInputQueueSummary, error)
}
