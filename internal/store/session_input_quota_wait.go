package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// SessionInputQuotaWaitModeReplay re-sends the refused turn's complete original input.
	SessionInputQuotaWaitModeReplay = "replay"
	// SessionInputQuotaWaitModeContinue dispatches a synthetic resume prompt after partial output.
	SessionInputQuotaWaitModeContinue = "continue"

	// ProviderQuotaResumeKind identifies synthetic prompts built to continue a quota-paused turn.
	ProviderQuotaResumeKind = "provider_quota_resume"
)

// SessionInputQuotaWait stores durable provider-quota wait state on a session_input_queue row.
type SessionInputQuotaWait struct {
	// Only an operator can replace this continuation after a write with no durable result.
	UnconfirmedWrite bool `json:"unconfirmed_write,omitzero"`

	LimitFallback *SessionLimitFallback `json:"limit_fallback,omitempty"`
	ModelOverride bool                  `json:"model_override,omitempty"`
	Mode          string                `json:"mode"`
	SourceTurnID  string                `json:"source_turn_id"`
	UserTurnID    string                `json:"user_turn_id,omitempty"`
	Provider      string                `json:"provider"`
	Model         string                `json:"model,omitempty"`
	RouteID       string                `json:"route_id,omitempty"`
	WaitStartedAt time.Time             `json:"wait_started_at"`
	RefusedAt     time.Time             `json:"refused_at"`
	Attempt       int                   `json:"attempt"`
	NotBefore     *time.Time            `json:"not_before,omitempty"`
}

// SessionQuotaWaitTTL records the worker TTL shift already persisted for one quota wait
// interval so failed reopens, dispatch retries, and cancellations remain idempotent.
type SessionQuotaWaitTTL struct {
	WaitStartedAt    time.Time     `json:"wait_started_at,omitzero"`
	SegmentStartedAt time.Time     `json:"segment_started_at,omitzero"`
	SegmentShifted   time.Duration `json:"segment_shifted,omitempty"`
	TotalShifted     time.Duration `json:"total_shifted,omitempty"`
}

// CloneSessionQuotaWaitTTL returns an isolated copy of the quota wait TTL accounting record.
func CloneSessionQuotaWaitTTL(accounting *SessionQuotaWaitTTL) *SessionQuotaWaitTTL {
	if accounting == nil || accounting.WaitStartedAt.IsZero() {
		return nil
	}
	segStarted := accounting.SegmentStartedAt
	if !segStarted.IsZero() {
		segStarted = segStarted.UTC()
	}
	return &SessionQuotaWaitTTL{
		WaitStartedAt:    accounting.WaitStartedAt.UTC(),
		SegmentStartedAt: segStarted,
		SegmentShifted:   accounting.SegmentShifted,
		TotalShifted:     accounting.TotalShifted,
	}
}

// QuotaWaitMessageID returns the deterministic deduplication message id for a source turn.
func QuotaWaitMessageID(sourceTurnID string) string {
	trimmed := strings.TrimSpace(sourceTurnID)
	if trimmed == "" {
		return ""
	}
	return "quota:" + trimmed
}

// Normalize trims identifiers and converts timestamps to UTC.
func (w *SessionInputQuotaWait) Normalize() *SessionInputQuotaWait {
	if w == nil {
		return nil
	}
	normalized := &SessionInputQuotaWait{
		UnconfirmedWrite: w.UnconfirmedWrite,

		LimitFallback: w.LimitFallback.Clone(),
		ModelOverride: w.ModelOverride,
		Mode:          strings.TrimSpace(w.Mode),
		SourceTurnID:  strings.TrimSpace(w.SourceTurnID),
		UserTurnID:    strings.TrimSpace(w.UserTurnID),
		Provider:      strings.TrimSpace(w.Provider),
		Model:         strings.TrimSpace(w.Model),
		RouteID:       strings.TrimSpace(w.RouteID),
		WaitStartedAt: w.WaitStartedAt.UTC(),
		RefusedAt:     w.RefusedAt.UTC(),
		Attempt:       w.Attempt,
	}
	if w.NotBefore != nil && !w.NotBefore.IsZero() {
		notBefore := w.NotBefore.UTC()
		normalized.NotBefore = &notBefore
	}
	return normalized
}

// Clone returns a deep copy of the quota wait metadata.
func (w *SessionInputQuotaWait) Clone() *SessionInputQuotaWait {
	if w == nil {
		return nil
	}
	cloned := *w
	cloned.LimitFallback = w.LimitFallback.Clone()
	if w.NotBefore != nil {
		notBefore := *w.NotBefore
		cloned.NotBefore = &notBefore
	}
	return &cloned
}

// Validate checks that required quota wait fields are present and well formed.
func (w *SessionInputQuotaWait) Validate() error {
	if w == nil {
		return nil
	}
	normalized := w.Normalize()
	switch normalized.Mode {
	case SessionInputQuotaWaitModeReplay, SessionInputQuotaWaitModeContinue:
	default:
		return fmt.Errorf("store: invalid quota wait mode %q", normalized.Mode)
	}
	if normalized.SourceTurnID == "" {
		return errors.New("store: quota wait source turn id is required")
	}
	if normalized.Provider == "" {
		return errors.New("store: quota wait provider is required")
	}
	if normalized.WaitStartedAt.IsZero() {
		return errors.New("store: quota wait start time is required")
	}
	if normalized.RefusedAt.IsZero() {
		return errors.New("store: quota wait refusal time is required")
	}
	if normalized.Attempt < 0 {
		return fmt.Errorf("store: quota wait attempt must be non-negative: %d", normalized.Attempt)
	}
	return nil
}

// SessionInputQuotaWaitStore extends SessionInputQueueStore with provider-quota wait queries.
type SessionInputQuotaWaitStore interface {
	// EnqueueQuotaWaitInput returns created = false when another write owns the row of the same source turn.
	EnqueueQuotaWaitInput(
		ctx context.Context,
		req SessionInputQueueInsert,
	) (entry SessionInputQueueEntry, created bool, err error)
	UpdateQuotaWaitRoute(
		ctx context.Context,
		sessionID, entryID string,
		before, after *SessionInputQuotaWait,
	) (bool, error)
	ListPendingQuotaWaitInputsForSession(ctx context.Context, sessionID string) ([]SessionInputQueueEntry, error)
	ListPendingQuotaWaitInputs(ctx context.Context) ([]SessionInputQueueEntry, error)
	ListStoppedQuotaWaitSessionIDs(ctx context.Context) ([]string, error)
	CancelPendingQuotaWaitInputs(
		ctx context.Context,
		sessionID string,
		mode string,
		now time.Time,
	) ([]SessionInputQueueEntry, error)
	CancelLifecycleQuotaWaitInputs(
		ctx context.Context,
		sessionID string,
		now time.Time,
	) ([]SessionInputQueueEntry, error)
	CancelQuotaWaitBySourceTurn(ctx context.Context, sessionID, sourceTurnID string, now time.Time) (bool, error)
	// RemoveQuotaWaitBySourceTurn deletes the queued wait row of a turn that continues, with its followers.
	RemoveQuotaWaitBySourceTurn(ctx context.Context, sessionID, sourceTurnID string) (bool, error)
	HasQuotaWaitForSourceTurn(ctx context.Context, sessionID, sourceTurnID string) (bool, error)
	// GetQuotaWaitForSourceTurn returns the quota wait row of sourceTurnID in any status.
	GetQuotaWaitForSourceTurn(
		ctx context.Context, sessionID, sourceTurnID string,
	) (entry SessionInputQueueEntry, found bool, err error)
	// ListSessionInputsOfTurn returns the queue rows that turnID carried, in any status.
	ListSessionInputsOfTurn(ctx context.Context, sessionID, turnID string) ([]SessionInputQueueEntry, error)
	// ReplaceDispatchingQuotaWaitInput atomically transitions one dispatching quota wait row to canceled
	// and, when replacement is non-nil, inserts the replacement queued row in the same transaction.
	ReplaceDispatchingQuotaWaitInput(
		ctx context.Context,
		sessionID string,
		entryID string,
		replacement *SessionInputQueueInsert,
		now time.Time,
	) (SessionInputQueueEntry, error)
}
