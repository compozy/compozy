package observe

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
)

const (
	executionHealthStatusOK   = "ok"
	executionHealthStatusWarn = "warn"
)

// StuckLoopExecution reports one open Loop execution that exceeded its stuck threshold. AgeMillis is
// the time since its last sign of life.
type StuckLoopExecution struct {
	ExecutionID string           `json:"execution_id"`
	LoopRunID   string           `json:"loop_run_id"`
	Kind        execution.Kind   `json:"kind"`
	NodeID      string           `json:"node_id,omitempty"`
	Status      execution.Status `json:"status"`
	OriginKind  actor.OriginKind `json:"origin_kind,omitempty"`
	SessionID   string           `json:"session_id,omitempty"`
	AgeMillis   int64            `json:"age_ms"`
}

// LoopExecutionHealth exposes the operational Loop-execution health view.
type LoopExecutionHealth struct {
	Status                 string                   `json:"status"`
	QueueDepthTotal        int                      `json:"queue_depth_total"`
	OldestQueuedAt         time.Time                `json:"oldest_queued_at,omitzero"`
	OldestQueueAgeMilli    int64                    `json:"oldest_queue_age_ms"`
	ActiveExecutions       int                      `json:"active_executions"`
	ActiveOrphanExecutions int                      `json:"active_orphan_executions"`
	StuckExecutions        []StuckLoopExecution     `json:"stuck_executions,omitempty"`
	ByStatus               map[execution.Status]int `json:"by_status,omitempty"`
}

// SchedulerPauseHealth exposes the daemon scheduler pause singleton state.
type SchedulerPauseHealth struct {
	Paused    bool      `json:"paused"`
	PausedBy  string    `json:"paused_by,omitempty"`
	PausedAt  time.Time `json:"paused_at,omitzero"`
	Reason    string    `json:"reason,omitempty"`
	UpdatedAt time.Time `json:"updated_at,omitzero"`
}

type openExecutionReader interface {
	ListOpenExecutions(ctx context.Context) ([]execution.Execution, error)
}

type schedulerPauseReader interface {
	GetSchedulerPause(ctx context.Context) (globaldb.SchedulerPauseState, error)
}

var (
	_ openExecutionReader  = (*globaldb.GlobalDB)(nil)
	_ schedulerPauseReader = (*globaldb.GlobalDB)(nil)
)

func (o *Observer) collectLoopExecutionHealthWithLiveSessions(
	ctx context.Context,
	liveSessions map[string]struct{},
) (LoopExecutionHealth, error) {
	if ctx == nil {
		return LoopExecutionHealth{}, errors.New("observe: execution health context is required")
	}
	reader, ok := o.registry.(openExecutionReader)
	if !ok {
		return LoopExecutionHealth{Status: executionHealthStatusOK}, nil
	}
	openExecutions, err := reader.ListOpenExecutions(ctx)
	if err != nil {
		return LoopExecutionHealth{}, fmt.Errorf("observe: list open loop executions: %w", err)
	}
	activeOrphans, err := o.countActiveOrphanExecutions(ctx, openExecutions, liveSessions)
	if err != nil {
		return LoopExecutionHealth{}, err
	}
	return summarizeLoopExecutionHealth(openExecutions, o.now().UTC(), o.executionHealthConfig, activeOrphans), nil
}

func (o *Observer) collectSchedulerPauseHealth(ctx context.Context) (SchedulerPauseHealth, error) {
	if ctx == nil {
		return SchedulerPauseHealth{}, errors.New("observe: scheduler pause context is required")
	}
	reader, ok := o.registry.(schedulerPauseReader)
	if !ok {
		return SchedulerPauseHealth{}, nil
	}
	state, err := reader.GetSchedulerPause(ctx)
	if err != nil {
		return SchedulerPauseHealth{}, fmt.Errorf("observe: read scheduler pause state: %w", err)
	}
	return schedulerPauseHealthFromState(state), nil
}

func schedulerPauseHealthFromState(state globaldb.SchedulerPauseState) SchedulerPauseHealth {
	return SchedulerPauseHealth{
		Paused:    state.Paused,
		PausedBy:  strings.TrimSpace(state.PausedBy),
		PausedAt:  state.PausedAt,
		Reason:    strings.TrimSpace(state.Reason),
		UpdatedAt: state.UpdatedAt,
	}
}

func summarizeLoopExecutionHealth(
	execs []execution.Execution,
	now time.Time,
	cfg ExecutionHealthConfig,
	activeOrphans int,
) LoopExecutionHealth {
	if len(execs) == 0 {
		status := executionHealthStatusOK
		if activeOrphans > 0 {
			status = executionHealthStatusWarn
		}
		return LoopExecutionHealth{
			Status:                 status,
			ActiveOrphanExecutions: activeOrphans,
		}
	}
	byStatus := make(map[execution.Status]int, 4)
	queueDepth := 0
	activeCount := 0
	var oldestQueuedAt time.Time

	for i := range execs {
		item := &execs[i]
		status := item.Status.Normalize()
		if status != "" {
			byStatus[status]++
		}
		if status == execution.StatusQueued {
			queueDepth++
			if !item.QueuedAt.IsZero() && (oldestQueuedAt.IsZero() || item.QueuedAt.Before(oldestQueuedAt)) {
				oldestQueuedAt = item.QueuedAt
			}
		}
		if status.ActiveLease() {
			activeCount++
		}
	}

	stuck := findStuckExecutions(execs, now, cfg)
	if len(stuck) > 1 {
		sortStuckExecutions(stuck)
	}

	status := executionHealthStatusOK
	if len(stuck) > 0 || activeOrphans > 0 {
		status = executionHealthStatusWarn
	}
	if len(byStatus) == 0 {
		byStatus = nil
	}

	return LoopExecutionHealth{
		Status:                 status,
		QueueDepthTotal:        queueDepth,
		OldestQueuedAt:         oldestQueuedAt,
		OldestQueueAgeMilli:    safeSince(now, oldestQueuedAt).Milliseconds(),
		ActiveExecutions:       activeCount,
		ActiveOrphanExecutions: activeOrphans,
		StuckExecutions:        stuck,
		ByStatus:               byStatus,
	}
}

func findStuckExecutions(
	execs []execution.Execution,
	now time.Time,
	cfg ExecutionHealthConfig,
) []StuckLoopExecution {
	var stuck []StuckLoopExecution
	for i := range execs {
		item := &execs[i]
		threshold, age, ok := executionStuckAge(item, now, cfg)
		if !ok || threshold <= 0 || age < threshold {
			continue
		}
		nodeID := ""
		if item.NodeID != nil {
			nodeID = strings.TrimSpace(*item.NodeID)
		}
		stuck = append(stuck, StuckLoopExecution{
			ExecutionID: strings.TrimSpace(item.ID),
			LoopRunID:   strings.TrimSpace(item.LoopRunID),
			Kind:        item.Kind.Normalize(),
			NodeID:      nodeID,
			Status:      item.Status.Normalize(),
			OriginKind:  item.Origin.Kind.Normalize(),
			SessionID:   strings.TrimSpace(item.SessionID),
			AgeMillis:   age.Milliseconds(),
		})
	}
	return stuck
}

func executionStuckAge(
	exec *execution.Execution,
	now time.Time,
	cfg ExecutionHealthConfig,
) (time.Duration, time.Duration, bool) {
	switch exec.Status.Normalize() {
	case execution.StatusClaimed:
		base := exec.ClaimedAt
		if base.IsZero() {
			base = exec.QueuedAt
		}
		return cfg.ClaimedStuckAfter, safeSince(now, base), true
	case execution.StatusStarting:
		return cfg.StartingStuckAfter, safeSince(now, executionLastSignOfLife(exec)), true
	case execution.StatusRunning:
		return cfg.RunningStuckAfter, safeSince(now, executionLastSignOfLife(exec)), true
	default:
		return 0, 0, false
	}
}

// executionLastSignOfLife returns the newest time at which the owner proved that it held the
// execution. The owner renews the heartbeat for as long as it works, so a long step is not stuck.
func executionLastSignOfLife(exec *execution.Execution) time.Time {
	latest := exec.ClaimedAt
	for _, at := range []time.Time{exec.StartedAt, exec.HeartbeatAt} {
		if at.After(latest) {
			latest = at
		}
	}
	if latest.IsZero() {
		return exec.QueuedAt
	}
	return latest
}

func sortStuckExecutions(rows []StuckLoopExecution) {
	slices.SortFunc(rows, func(left, right StuckLoopExecution) int {
		if order := cmp.Compare(right.AgeMillis, left.AgeMillis); order != 0 {
			return order
		}
		if order := strings.Compare(left.LoopRunID, right.LoopRunID); order != 0 {
			return order
		}
		return strings.Compare(left.ExecutionID, right.ExecutionID)
	})
}

// countActiveOrphanExecutions counts the started executions whose bound session is not live. An
// execution without a session is normal: a Goal binds one per turn, and commands never bind one. The
// stuck age covers an execution that lost its owner.
func (o *Observer) countActiveOrphanExecutions(
	ctx context.Context,
	execs []execution.Execution,
	liveSessions map[string]struct{},
) (int, error) {
	boundSessions := make([]string, 0, len(execs))
	for i := range execs {
		status := execs[i].Status.Normalize()
		if status != execution.StatusStarting && status != execution.StatusRunning {
			continue
		}
		if sessionID := strings.TrimSpace(execs[i].SessionID); sessionID != "" {
			boundSessions = append(boundSessions, sessionID)
		}
	}
	if len(boundSessions) == 0 {
		return 0, nil
	}
	if liveSessions == nil {
		var err error
		liveSessions, err = o.liveSessionIDs(ctx)
		if err != nil {
			return 0, err
		}
	}
	count := 0
	for _, sessionID := range boundSessions {
		if _, ok := liveSessions[sessionID]; !ok {
			count++
		}
	}
	return count, nil
}

func (o *Observer) liveSessionIDs(ctx context.Context) (map[string]struct{}, error) {
	live := make(map[string]struct{})
	if o.sessionSource != nil {
		for _, info := range o.sessionSource.List() {
			if info == nil || !isLiveSessionState(string(info.State)) {
				continue
			}
			live[strings.TrimSpace(info.ID)] = struct{}{}
		}
		return live, nil
	}

	sessions, err := o.registry.ListSessions(ctx, store.SessionListQuery{
		ReadScope: store.ReadScope{AllProfiles: true},
	})
	if err != nil {
		return nil, fmt.Errorf("observe: list sessions for execution health: %w", err)
	}
	for i := range sessions {
		info := &sessions[i]
		if !isLiveSessionState(info.State) {
			continue
		}
		live[strings.TrimSpace(info.ID)] = struct{}{}
	}
	return live, nil
}

func isLiveSessionState(state string) bool {
	normalized := strings.TrimSpace(state)
	return normalized != "" && normalized != string(session.StateStopped) && normalized != sessionStateOrphaned
}

func safeSince(now time.Time, started time.Time) time.Duration {
	if started.IsZero() {
		return 0
	}
	duration := now.Sub(started)
	if duration < 0 {
		return 0
	}
	return duration
}
