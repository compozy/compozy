package loop

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/execution"
)

// Tx is the narrow SQL transaction surface exposed to generation-state finalizers.
type Tx interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// CoordinatorPlanner computes a pure coordinator completion plan for one claimed coordinator execution.
type CoordinatorPlanner interface {
	Run(ctx context.Context, executionID string) (CoordinatorCompletionPlan, error)
}

// CoordinatorPostCommitHandler applies process-side effects after a coordinator plan commits.
type CoordinatorPostCommitHandler interface {
	ApplyCoordinatorPostCommit(
		context.Context,
		[]CoordinatorParentCloseSpec,
		[]CoordinatorLaneCancelSpec,
		actor.Context,
	) error
}

// CoordinatorTimerArmer arms best-effort timers only after coordinator state commits.
type CoordinatorTimerArmer interface {
	ArmCoordinatorTimer(context.Context, CoordinatorTimerSpec, actor.Context) error
}

// GenerationStateFinalizer writes generation state inside the coordinator advancement transaction.
type GenerationStateFinalizer interface {
	WriteGenerationSnapshot(ctx context.Context, tx Tx, snap GenerationSnapshot) error
}

// CoordinatorCompletionPlan contains all coordinator mutations applied atomically in one transaction.
type CoordinatorCompletionPlan struct {
	NodeCells           []CoordinatorCellSpec
	NodeExecutions      []CoordinatorEnqueueSpec
	RunStops            []CoordinatorStopSpec
	ParentCloses        []CoordinatorParentCloseSpec
	LaneCancels         []CoordinatorLaneCancelSpec
	Snapshot            GenerationSnapshot
	PostReserveSnapshot *GenerationSnapshot
	// GenerationInFlight means at least one current-generation node is still live.
	GenerationInFlight bool
	NextCoordinator    *CoordinatorEnqueueSpec
	Terminal           *CoordinatorTerminal
	Yield              bool
	PostCommitWakes    []CoordinatorWakeSpec
	PostCommitTimers   []CoordinatorTimerSpec
}

// CoordinatorCellSpec describes durable cell state persisted in loop_cell_state.
type CoordinatorCellSpec struct {
	CellID     string          `json:"cell_id"`
	Generation int             `json:"generation"`
	NodeID     NodeID          `json:"node_id"`
	ItemIndex  int             `json:"item_index"`
	Label      string          `json:"label"`
	Metadata   json.RawMessage `json:"metadata,omitempty"`
}

// CoordinatorEnqueueSpec describes one loop_executions reservation requested by the coordinator plan.
type CoordinatorEnqueueSpec struct {
	ExecutionID        string          `json:"execution_id,omitempty"`
	Kind               execution.Kind  `json:"kind,omitempty"`
	LoopRunID          string          `json:"loop_run_id,omitempty"`
	Generation         *int            `json:"generation,omitzero"`
	NodeID             string          `json:"node_id,omitempty"`
	ItemIndex          *int            `json:"item_index,omitzero"`
	Attempt            int             `json:"attempt,omitzero"`
	CellEpoch          int64           `json:"cell_epoch,omitzero"`
	GoalControlEpoch   *int64          `json:"goal_control_epoch,omitzero"`
	IdempotencyKey     string          `json:"idempotency_key,omitempty"`
	DesignationGroupID string          `json:"designation_group_id,omitempty"`
	Metadata           json.RawMessage `json:"metadata,omitempty"`
}

// CoordinatorStopSpec describes a child loop_run stop requested by a pure coordinator plan.
type CoordinatorStopSpec struct {
	LoopRunID  string `json:"loop_run_id"`
	ReasonCode string `json:"reason_code,omitempty"`
}

// CoordinatorParentCloseSpec applies one authored parent-close policy to an owned child Loop.
type CoordinatorParentCloseSpec struct {
	ParentLoopRunID string `json:"parent_loop_run_id"`
	ChildLoopRunID  string `json:"child_loop_run_id"`
	Policy          string `json:"policy"`
	ParentStatus    string `json:"parent_status"`
}

// CoordinatorLaneCancelSpec delivers committed strategy cancellation to bound sessions.
type CoordinatorLaneCancelSpec struct {
	LoopRunID  string   `json:"loop_run_id"`
	NodeID     string   `json:"node_id"`
	ItemIndex  int      `json:"item_index"`
	SessionIDs []string `json:"session_ids,omitempty"`
	ReasonCode string   `json:"reason_code"`
}

// CoordinatorWakeSpec describes a coordinator wake to enqueue after the boundary transaction commits.
type CoordinatorWakeSpec struct {
	LoopRunID      string `json:"loop_run_id"`
	IdempotencyKey string `json:"idempotency_key"`
}

// CoordinatorTimerSpec describes one best-effort post-commit timer.
type CoordinatorTimerSpec struct {
	LoopRunID      string
	Generation     int
	NodeID         string
	ItemIndex      int
	Attempt        int
	IssuedEpoch    int64
	FireAt         time.Time
	IdempotencyKey string
}

// GenerationSnapshot identifies one generation-state snapshot committed with the coordinator plan.
type GenerationSnapshot struct {
	LoopRunID  string `json:"loop_run_id,omitempty"`
	Generation int    `json:"generation,omitzero"`
	Payload    any    `json:"-"`
}

// CoordinatorTerminal describes the correlated run status selected at a generation boundary.
type CoordinatorTerminal struct {
	Status     string          `json:"status"`
	Cause      string          `json:"cause,omitempty"`
	ReasonCode string          `json:"reason_code,omitempty"`
	GateID     string          `json:"gate_id,omitempty"`
	NodeID     string          `json:"node_id,omitempty"`
	Message    string          `json:"message,omitempty"`
	Details    json.RawMessage `json:"details,omitempty"`
}

// CoordinatorCompletionResult records the durable state written by coordinator advancement.
type CoordinatorCompletionResult struct {
	Execution          execution.Execution   `json:"execution"`
	EnqueuedExecutions []execution.Execution `json:"enqueued_executions,omitempty"`
	LoopRunID          string                `json:"loop_run_id,omitempty"`
	Context            json.RawMessage       `json:"context,omitempty"`
	Paused             bool                  `json:"paused,omitzero"`
	Terminal           bool                  `json:"terminal,omitzero"`
	PlanSuperseded     bool                  `json:"plan_superseded,omitzero"`
	TokensUsed         int64                 `json:"tokens_used,omitzero"`
}

// Normalize returns a coordinator plan with normalized enqueue specs and terminal data.
func (p CoordinatorCompletionPlan) Normalize() CoordinatorCompletionPlan {
	normalized := p
	normalized.Snapshot.LoopRunID = strings.TrimSpace(normalized.Snapshot.LoopRunID)
	if normalized.PostReserveSnapshot != nil {
		snapshot := *normalized.PostReserveSnapshot
		snapshot.LoopRunID = strings.TrimSpace(snapshot.LoopRunID)
		normalized.PostReserveSnapshot = &snapshot
	}
	for idx := range normalized.NodeCells {
		normalized.NodeCells[idx] = normalized.NodeCells[idx].Normalize()
	}
	for idx := range normalized.NodeExecutions {
		normalized.NodeExecutions[idx] = normalized.NodeExecutions[idx].Normalize()
	}
	for idx := range normalized.RunStops {
		normalized.RunStops[idx] = normalized.RunStops[idx].Normalize()
	}
	for idx := range normalized.ParentCloses {
		normalized.ParentCloses[idx] = normalized.ParentCloses[idx].Normalize()
	}
	for idx := range normalized.LaneCancels {
		normalized.LaneCancels[idx] = normalized.LaneCancels[idx].Normalize()
	}
	for idx := range normalized.PostCommitWakes {
		normalized.PostCommitWakes[idx] = normalized.PostCommitWakes[idx].Normalize()
	}
	for idx := range normalized.PostCommitTimers {
		normalized.PostCommitTimers[idx] = normalized.PostCommitTimers[idx].Normalize()
	}
	if normalized.NextCoordinator != nil {
		normalized.NextCoordinator = new(normalized.NextCoordinator.Normalize())
	}
	if normalized.Terminal != nil {
		normalized.Terminal = new(normalized.Terminal.Normalize())
	}
	return normalized
}

func (s CoordinatorCellSpec) Normalize() CoordinatorCellSpec {
	s.CellID = strings.TrimSpace(s.CellID)
	s.NodeID = NodeID(strings.TrimSpace(string(s.NodeID)))
	s.Label = strings.TrimSpace(s.Label)
	s.Metadata = cloneRawMessage(s.Metadata)
	return s
}

func (s CoordinatorEnqueueSpec) Normalize() CoordinatorEnqueueSpec {
	s.ExecutionID = strings.TrimSpace(s.ExecutionID)
	s.Kind = s.Kind.Normalize()
	if s.Kind == "" {
		s.Kind = execution.KindWorker
	}
	s.LoopRunID = strings.TrimSpace(s.LoopRunID)
	s.NodeID = strings.TrimSpace(s.NodeID)
	s.IdempotencyKey = strings.TrimSpace(s.IdempotencyKey)
	s.DesignationGroupID = strings.TrimSpace(s.DesignationGroupID)
	s.Metadata = cloneRawMessage(s.Metadata)
	return s
}

func (s CoordinatorStopSpec) Normalize() CoordinatorStopSpec {
	s.LoopRunID = strings.TrimSpace(s.LoopRunID)
	s.ReasonCode = strings.TrimSpace(s.ReasonCode)
	return s
}

func (s CoordinatorParentCloseSpec) Normalize() CoordinatorParentCloseSpec {
	s.ParentLoopRunID = strings.TrimSpace(s.ParentLoopRunID)
	s.ChildLoopRunID = strings.TrimSpace(s.ChildLoopRunID)
	s.Policy = strings.TrimSpace(s.Policy)
	s.ParentStatus = strings.TrimSpace(s.ParentStatus)
	return s
}

func (s CoordinatorLaneCancelSpec) Normalize() CoordinatorLaneCancelSpec {
	s.LoopRunID = strings.TrimSpace(s.LoopRunID)
	s.NodeID = strings.TrimSpace(s.NodeID)
	s.ReasonCode = strings.TrimSpace(s.ReasonCode)
	if len(s.SessionIDs) > 0 {
		cleaned := make([]string, 0, len(s.SessionIDs))
		for _, id := range s.SessionIDs {
			if trimmed := strings.TrimSpace(id); trimmed != "" {
				cleaned = append(cleaned, trimmed)
			}
		}
		s.SessionIDs = cleaned
	}
	return s
}

func (s CoordinatorWakeSpec) Normalize() CoordinatorWakeSpec {
	s.LoopRunID = strings.TrimSpace(s.LoopRunID)
	s.IdempotencyKey = strings.TrimSpace(s.IdempotencyKey)
	return s
}

func (s CoordinatorTimerSpec) Normalize() CoordinatorTimerSpec {
	s.LoopRunID = strings.TrimSpace(s.LoopRunID)
	s.NodeID = strings.TrimSpace(s.NodeID)
	s.IdempotencyKey = strings.TrimSpace(s.IdempotencyKey)
	if !s.FireAt.IsZero() {
		s.FireAt = s.FireAt.UTC()
	}
	return s
}

func (t CoordinatorTerminal) Normalize() CoordinatorTerminal {
	t.Status = strings.TrimSpace(t.Status)
	t.Cause = strings.TrimSpace(t.Cause)
	t.ReasonCode = strings.TrimSpace(t.ReasonCode)
	t.GateID = strings.TrimSpace(t.GateID)
	t.NodeID = strings.TrimSpace(t.NodeID)
	t.Message = strings.TrimSpace(t.Message)
	t.Details = cloneRawMessage(t.Details)
	return t
}
