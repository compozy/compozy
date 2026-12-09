package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
)

var (
	ErrValidation                   = errors.New("execution: validation failed")
	ErrNotFound                     = errors.New("execution: not found")
	ErrPermissionDenied             = errors.New("execution: permission denied")
	ErrPayloadTooLarge              = errors.New("execution: payload is too large")
	ErrInvalidClaimToken            = errors.New("execution: invalid claim token")
	ErrInvalidStatusTransition      = errors.New("execution: invalid status transition")
	ErrLeaseExpired                 = errors.New("execution: lease expired")
	ErrConflict                     = errors.New("execution: ownership changed")
	ErrNoClaimableExecution         = errors.New("execution: no claimable execution")
	ErrWorkspaceActiveRunCapReached = errors.New("execution: workspace active run cap reached")
	ErrActiveCoordinatorLease       = errors.New("execution: a coordinator lease is already active")
	ErrSettlementInProgress         = errors.New("execution: settlement is already reserved")
	ErrTerminalCommandInProgress    = errors.New("execution: terminal command is already in progress")
	ErrResultNotFound               = errors.New("execution: result not found")
	ErrResultCorrupt                = errors.New("execution: result corrupt")
	ErrInvalidRange                 = errors.New("execution: invalid result range")
)

// Kind identifies the Loop execution role persisted in loop_executions.kind.
type Kind string

const (
	KindCoordinator Kind = "coordinator"
	KindWorker      Kind = "worker"
	KindGoalSegment Kind = "goal_segment"
)

func (k Kind) Normalize() Kind {
	return Kind(strings.ToLower(strings.TrimSpace(string(k))))
}

func (k Kind) Valid() bool {
	return k == KindCoordinator || k == KindWorker || k == KindGoalSegment
}

// IsAction reports whether k represents a node worker or Goal segment execution.
func (k Kind) IsAction() bool {
	return k == KindWorker || k == KindGoalSegment
}

// IsCoordinator reports whether k represents a Loop coordinator execution.
func (k Kind) IsCoordinator() bool {
	return k == KindCoordinator
}

// Status is the closed lifecycle state persisted in loop_executions.status.
type Status string

const (
	StatusQueued         Status = "queued"
	StatusClaimed        Status = "claimed"
	StatusStarting       Status = "starting"
	StatusRunning        Status = "running"
	StatusCompleted      Status = "completed"
	StatusFailed         Status = "failed"
	StatusCanceled       Status = "canceled"
	StatusNeedsAttention Status = "needs_attention"
)

func (s Status) Normalize() Status {
	return Status(strings.ToLower(strings.TrimSpace(string(s))))
}

func (s Status) Valid() bool {
	switch s {
	case StatusQueued, StatusClaimed, StatusStarting, StatusRunning,
		StatusCompleted, StatusFailed, StatusCanceled, StatusNeedsAttention:
		return true
	default:
		return false
	}
}

// Terminal reports whether the execution status is final and immutable.
func (s Status) Terminal() bool {
	switch s.Normalize() {
	case StatusCompleted, StatusFailed, StatusCanceled, StatusNeedsAttention:
		return true
	default:
		return false
	}
}

// ActiveLease reports whether the execution currently holds a claim lease.
func (s Status) ActiveLease() bool {
	switch s.Normalize() {
	case StatusClaimed, StatusStarting, StatusRunning:
		return true
	default:
		return false
	}
}

// Open reports whether the execution has not reached a terminal status.
func (s Status) Open() bool {
	switch s.Normalize() {
	case StatusQueued, StatusClaimed, StatusStarting, StatusRunning:
		return true
	default:
		return false
	}
}

// Priority identifies the effective claim ordering priority on loop_executions.
type Priority string

const (
	PriorityLow     Priority = "low"
	PriorityMedium  Priority = "medium"
	PriorityHigh    Priority = "high"
	PriorityUrgent  Priority = "urgent"
	DefaultPriority Priority = PriorityMedium
)

func (p Priority) Normalize() Priority {
	return Priority(strings.ToLower(strings.TrimSpace(string(p))))
}

func (p Priority) Valid() bool {
	switch p {
	case PriorityLow, PriorityMedium, PriorityHigh, PriorityUrgent:
		return true
	default:
		return false
	}
}

// Rank returns the numeric priority rank matching legacy claim-priority comparisons.
func (p Priority) Rank() int {
	switch p.Normalize() {
	case PriorityLow:
		return 1
	case PriorityMedium:
		return 2
	case PriorityHigh:
		return 3
	case PriorityUrgent:
		return 4
	default:
		return 0
	}
}

// Execution is the authoritative Loop-owned runtime execution record (never carries raw claim tokens).
type Execution struct {
	ID                   string
	ProfileID            string
	WorkspaceID          string
	LoopRunID            string
	LoopName             string
	Kind                 Kind
	Generation           *int64
	NodeID               *string
	ItemIndex            *int64
	Attempt              int64
	CellEpoch            int64
	GoalControlEpoch     *int64
	Status               Status
	RecoveryCount        int64
	MaxAttempts          int64
	PreviousExecutionID  string
	FailureKind          string
	ClaimedBy            actor.Ref
	ClaimTokenHash       string
	LeaseUntil           time.Time
	HeartbeatAt          time.Time
	SessionID            string
	AgentName            string
	WorktreeID           string
	ResolvedWorktreeMode string
	ResolvedWorktreeRef  string
	DesignationGroupID   string
	Origin               actor.Origin
	IdempotencyKey       string
	Priority             Priority
	Metadata             json.RawMessage
	Result               json.RawMessage
	ResultRef            string
	ResultBytes          int64
	Error                string
	TokensUsed           int64
	QueuedAt             time.Time
	ClaimedAt            time.Time
	StartedAt            time.Time
	EndedAt              time.Time
}

// Key returns the scoped execution identity for lifecycle mutations and reads.
func (e Execution) Key() Key {
	return Key{
		ReadScope:   actor.ReadScope{ProfileID: strings.TrimSpace(e.ProfileID)},
		WorkspaceID: strings.TrimSpace(e.WorkspaceID),
		RunID:       strings.TrimSpace(e.LoopRunID),
		ExecutionID: strings.TrimSpace(e.ID),
	}
}

// Lease projects the execution into the compact lease ownership snapshot.
func (e Execution) Lease() Lease {
	nodeID := ""
	if e.NodeID != nil {
		nodeID = strings.TrimSpace(*e.NodeID)
	}
	return Lease{
		Key:            e.Key(),
		Status:         e.Status,
		Kind:           e.Kind,
		LoopName:       strings.TrimSpace(e.LoopName),
		AgentName:      strings.TrimSpace(e.AgentName),
		NodeID:         nodeID,
		Attempt:        e.Attempt,
		TokensUsed:     e.TokensUsed,
		SessionID:      strings.TrimSpace(e.SessionID),
		ClaimTokenHash: strings.TrimSpace(e.ClaimTokenHash),
		ClaimedBy:      e.ClaimedBy,
		Metadata:       cloneRawJSON(e.Metadata),
		ClaimedAt:      e.ClaimedAt,
		HeartbeatAt:    e.HeartbeatAt,
		LeaseUntil:     e.LeaseUntil,
		CellEpoch:      e.CellEpoch,
		RecoveryCount:  e.RecoveryCount,
		MaxAttempts:    e.MaxAttempts,
	}
}

// IsLoopWorker reports whether the execution is a Loop-owned worker or Goal segment.
func (e Execution) IsLoopWorker() bool {
	return e.Kind.Normalize().IsAction() && strings.TrimSpace(e.LoopRunID) != ""
}

// IsCoordinator reports whether the execution is a Loop coordinator execution.
func (e Execution) IsCoordinator() bool {
	return e.Kind.Normalize().IsCoordinator() && strings.TrimSpace(e.LoopRunID) != ""
}

// ResultValue returns an isolated copy of the inline terminal result payload, if present.
func (e Execution) ResultValue() json.RawMessage {
	return cloneRawJSON(e.Result)
}

// SetResult replaces the inline terminal result with an isolated copy.
func (e *Execution) SetResult(result json.RawMessage) {
	e.Result = cloneRawJSON(result)
	e.ResultRef = ""
	e.ResultBytes = int64(len(result))
}

// SetExternalResult replaces the inline value with its durable external descriptor.
func (e *Execution) SetExternalResult(ref string, size int64) {
	e.Result = nil
	e.ResultRef = strings.TrimSpace(ref)
	e.ResultBytes = size
}

// HasResult reports whether the execution has either inline or externalized result bytes.
func (e Execution) HasResult() bool {
	return len(e.Result) > 0 || strings.TrimSpace(e.ResultRef) != "" || e.ResultBytes > 0
}

// ToRecord projects the execution into the public list read model.
func (e Execution) ToRecord() Record {
	rec := Record{
		ProfileID:   e.ProfileID,
		WorkspaceID: e.WorkspaceID,
		ID:          e.ID,
		LoopRunID:   e.LoopRunID,
		Kind:        e.Kind,
		Attempt:     e.Attempt,
		Status:      e.Status,
		TokensUsed:  e.TokensUsed,
		QueuedAt:    e.QueuedAt,
		FailureKind: e.FailureKind,
		HasResult:   e.HasResult(),
	}
	if e.Generation != nil {
		rec.Generation = new(*e.Generation)
	}
	if e.NodeID != nil {
		rec.NodeID = new(*e.NodeID)
	}
	if e.ItemIndex != nil {
		rec.ItemIndex = new(*e.ItemIndex)
	}
	if s := strings.TrimSpace(e.SessionID); s != "" {
		rec.SessionID = new(s)
	}
	if !e.StartedAt.IsZero() {
		rec.StartedAt = new(e.StartedAt.UTC())
	}
	if !e.EndedAt.IsZero() {
		rec.EndedAt = new(e.EndedAt.UTC())
	}
	if msg := strings.TrimSpace(actor.RedactClaimTokens(e.Error)); msg != "" {
		rec.Error = new(msg)
	}
	if prev := strings.TrimSpace(e.PreviousExecutionID); prev != "" {
		rec.PreviousExecutionID = new(prev)
	}
	return rec
}

// ToDetail projects the execution into the public detail read model (never exposes raw claim tokens).
func (e Execution) ToDetail() Detail {
	detail := Detail{
		Record:        e.ToRecord(),
		RecoveryCount: e.RecoveryCount,
	}
	if hash := strings.TrimSpace(e.ClaimTokenHash); hash != "" {
		detail.ClaimTokenHash = new(hash)
	}
	if !e.LeaseUntil.IsZero() {
		detail.LeaseUntil = new(e.LeaseUntil.UTC())
	}
	if wt := strings.TrimSpace(e.WorktreeID); wt != "" {
		detail.WorktreeID = new(wt)
	}
	return detail
}

// Record is the public list projection of one Loop execution.
type Record struct {
	ProfileID           string     `json:"profile_id"`
	WorkspaceID         string     `json:"workspace_id"`
	ID                  string     `json:"id"`
	LoopRunID           string     `json:"loop_run_id"`
	Kind                Kind       `json:"kind"`
	Generation          *int64     `json:"generation"`
	NodeID              *string    `json:"node_id"`
	ItemIndex           *int64     `json:"item_index"`
	Attempt             int64      `json:"attempt"`
	Status              Status     `json:"status"`
	SessionID           *string    `json:"session_id"`
	TokensUsed          int64      `json:"tokens_used"`
	QueuedAt            time.Time  `json:"queued_at"`
	StartedAt           *time.Time `json:"started_at"`
	EndedAt             *time.Time `json:"ended_at"`
	FailureKind         string     `json:"failure_kind"`
	Error               *string    `json:"error"`
	HasResult           bool       `json:"has_result"`
	PreviousExecutionID *string    `json:"previous_execution_id"`
}

// Detail is the public single-execution inspection projection.
type Detail struct {
	Record
	RecoveryCount  int64      `json:"recovery_count"`
	ClaimTokenHash *string    `json:"claim_token_hash"`
	LeaseUntil     *time.Time `json:"lease_until"`
	WorktreeID     *string    `json:"worktree_id"`
}

// Scope constrains execution reads to one profile or explicit aggregate and workspace filter.
type Scope struct {
	ReadScope     actor.ReadScope
	WorkspaceID   string
	AllWorkspaces bool
	WorkspaceIDs  []string
}

// Query filters a keyset-paginated list of Loop executions.
type Query struct {
	Scope
	RunID      string
	NodeID     string
	Kinds      []Kind
	Status     Status
	EndedSince time.Time
	Cursor     string
	Limit      int
}

// Key identifies one Loop execution within its profile, workspace, and parent Loop run.
type Key struct {
	ReadScope   actor.ReadScope
	WorkspaceID string
	RunID       string
	ExecutionID string
}

// Page describes pagination metadata for execution list reads.
type Page struct {
	Total      int64  `json:"total"`
	Limit      int    `json:"limit"`
	HasMore    bool   `json:"has_more"`
	NextCursor string `json:"next_cursor"`
}

// List is one page of execution records.
type List struct {
	Executions []Record `json:"executions"`
	Page       Page     `json:"page"`
}

// SummaryQuery filters daily Loop execution outcome rollups.
type SummaryQuery struct {
	Scope
	EndedSince      time.Time
	TZOffsetMinutes *int
}

// Day holds daily counts of worker and Goal-segment outcomes (coordinators excluded).
type Day struct {
	Date     string `json:"date"`
	Finished int64  `json:"finished"`
	Failed   int64  `json:"failed"`
	Canceled int64  `json:"canceled"`
	Replaced int64  `json:"replaced"`
}

// Summary holds daily execution outcome counts.
type Summary struct {
	Days []Day `json:"days"`
}

// Reader exposes scoped read-only Loop execution queries.
type Reader interface {
	ListLoopExecutions(context.Context, Query) (List, error)
	GetLoopExecution(context.Context, Key) (Detail, error)
	ReadLoopExecutionResult(context.Context, Key, int64, int64) (ResultPage, error)
	SummarizeLoopExecutions(context.Context, SummaryQuery) (Summary, error)
}

func cloneRawJSON(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	return append(json.RawMessage(nil), raw...)
}
