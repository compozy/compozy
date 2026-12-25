package observe

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
)

func seedObserveLoopRun(
	t testing.TB,
	registry *globaldb.GlobalDB,
	id string,
	profileID string,
	workspaceID string,
	loopName string,
	createdAt time.Time,
) {
	t.Helper()
	if profileID == "" {
		profileID = store.DefaultProfileID
	}
	if loopName == "" {
		loopName = "observe-loop"
	}
	ts := store.FormatTimestamp(createdAt)
	if _, err := registry.DB().ExecContext(
		testutil.Context(t),
		`INSERT INTO loop_runs (
			id, profile_id, workspace_id, loop_name, status,
			generation, last_progress_at, inputs_json, created_at, started_at
		) VALUES (?, ?, ?, ?, 'running', 1, ?, '{}', ?, ?)`,
		id, profileID, workspaceID, loopName, ts, ts, ts,
	); err != nil {
		t.Fatalf("insert loop_run %q: %v", id, err)
	}
}

func seedObserveLoopExecution(
	t testing.TB,
	registry *globaldb.GlobalDB,
	exec *execution.Execution,
	now time.Time,
) {
	t.Helper()
	profileID := exec.ProfileID
	if profileID == "" {
		profileID = store.DefaultProfileID
	}
	kind := exec.Kind.Normalize()
	if kind == "" {
		kind = execution.KindWorker
	}
	status := exec.Status.Normalize()
	if status == "" {
		status = execution.StatusQueued
	}
	originKind := exec.Origin.Kind.Normalize()
	if originKind == "" {
		originKind = actor.OriginKindDaemon
	}
	originRef := exec.Origin.Ref
	if originRef == "" {
		originRef = "observe-test"
	}
	priority := exec.Priority.Normalize()
	if priority == "" {
		priority = execution.DefaultPriority
	}
	attempt := exec.Attempt
	if attempt <= 0 {
		attempt = 1
	}
	queuedAt := exec.QueuedAt
	if queuedAt.IsZero() {
		queuedAt = now.Add(-10 * time.Minute)
	}

	var generation any
	var nodeID any
	var itemIndex any
	var cellEpoch any
	var goalControlEpoch any
	if kind != execution.KindCoordinator {
		gen := int64(1)
		if exec.Generation != nil {
			gen = *exec.Generation
		}
		generation = gen
		node := "worker"
		if exec.NodeID != nil && strings.TrimSpace(*exec.NodeID) != "" {
			node = strings.TrimSpace(*exec.NodeID)
		}
		nodeID = node
		idx := int64(0)
		if exec.ItemIndex != nil {
			idx = *exec.ItemIndex
		}
		itemIndex = idx
		cellEpoch = exec.CellEpoch
		if kind == execution.KindGoalSegment {
			goalEpoch := int64(1)
			if exec.GoalControlEpoch != nil {
				goalEpoch = *exec.GoalControlEpoch
			}
			goalControlEpoch = goalEpoch
		}
	}

	var sessionID any
	if status != execution.StatusQueued && strings.TrimSpace(exec.SessionID) != "" {
		sessionID = strings.TrimSpace(exec.SessionID)
	}
	formatOpt := func(ts time.Time) any {
		if ts.IsZero() {
			return nil
		}
		return store.FormatTimestamp(ts)
	}

	if _, err := registry.DB().ExecContext(
		testutil.Context(t),
		`INSERT INTO loop_executions (
			id, profile_id, workspace_id, loop_run_id, kind,
			generation, node_id, item_index, attempt, cell_epoch, goal_control_epoch,
			status, origin_kind, origin_ref, priority,
			session_id, queued_at, claimed_at, started_at, heartbeat_at, ended_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		exec.ID, profileID, exec.WorkspaceID, exec.LoopRunID, string(kind),
		generation, nodeID, itemIndex, attempt, cellEpoch, goalControlEpoch,
		string(status), string(originKind), originRef, string(priority),
		sessionID, store.FormatTimestamp(queuedAt),
		formatOpt(exec.ClaimedAt), formatOpt(exec.StartedAt), formatOpt(exec.HeartbeatAt), formatOpt(exec.EndedAt),
	); err != nil {
		t.Fatalf("insert loop_execution %q: %v", exec.ID, err)
	}
}

type failingExecutionHealthRegistry struct {
	*globaldb.GlobalDB
	openErr  error
	pauseErr error
}

func (r *failingExecutionHealthRegistry) ListOpenExecutions(ctx context.Context) ([]execution.Execution, error) {
	if r.openErr != nil {
		return nil, r.openErr
	}
	return r.GlobalDB.ListOpenExecutions(ctx)
}

func (r *failingExecutionHealthRegistry) GetSchedulerPause(ctx context.Context) (globaldb.SchedulerPauseState, error) {
	if r.pauseErr != nil {
		return globaldb.SchedulerPauseState{}, r.pauseErr
	}
	return r.GlobalDB.GetSchedulerPause(ctx)
}

func TestLoopExecutionHealth(t *testing.T) {
	t.Parallel()

	t.Run("Should report queue depth, stuck executions, orphans, and scheduler pause", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		ctx := testutil.Context(t)
		h.observer.executionHealthConfig = ExecutionHealthConfig{
			ClaimedStuckAfter:  2 * time.Minute,
			StartingStuckAfter: 3 * time.Minute,
			RunningStuckAfter:  10 * time.Minute,
		}
		h.source.sessions = []*session.Info{
			{ID: "sess-live", AgentName: "coder", WorkspaceID: h.workspaceID, State: session.StateActive},
		}

		now := h.observer.now()
		seedObserveLoopRun(
			t,
			h.registry,
			"run-health",
			store.DefaultProfileID,
			h.workspaceID,
			"deploy",
			now.Add(-time.Hour),
		)
		nodeClaimed := "build"
		nodeStarting := "verify"
		nodeRunning := "release"
		nodeQueued := "queued-node"
		seedObserveLoopExecution(t, h.registry, &execution.Execution{
			ID: "exec-queued", WorkspaceID: h.workspaceID, LoopRunID: "run-health",
			Kind: execution.KindWorker, NodeID: &nodeQueued, Status: execution.StatusQueued,
			QueuedAt: now.Add(-4 * time.Minute),
		}, now)
		seedObserveLoopExecution(t, h.registry, &execution.Execution{
			ID: "exec-claimed-stuck", WorkspaceID: h.workspaceID, LoopRunID: "run-health",
			Kind: execution.KindWorker, NodeID: &nodeClaimed, Status: execution.StatusClaimed,
			QueuedAt: now.Add(-6 * time.Minute), ClaimedAt: now.Add(-5 * time.Minute),
		}, now)
		seedObserveLoopExecution(t, h.registry, &execution.Execution{
			ID: "exec-starting-orphan", WorkspaceID: h.workspaceID, LoopRunID: "run-health",
			Kind: execution.KindWorker, NodeID: &nodeStarting, Status: execution.StatusStarting,
			SessionID: "sess-gone", QueuedAt: now.Add(-5 * time.Minute), ClaimedAt: now.Add(-4 * time.Minute),
		}, now)
		seedObserveLoopExecution(t, h.registry, &execution.Execution{
			ID: "exec-running-stuck", WorkspaceID: h.workspaceID, LoopRunID: "run-health",
			Kind: execution.KindWorker, NodeID: &nodeRunning, Status: execution.StatusRunning,
			SessionID: "sess-live", QueuedAt: now.Add(-20 * time.Minute),
			ClaimedAt: now.Add(-19 * time.Minute), StartedAt: now.Add(-15 * time.Minute),
		}, now)
		seedObserveLoopExecution(t, h.registry, &execution.Execution{
			ID: "exec-done", WorkspaceID: h.workspaceID, LoopRunID: "run-health",
			Kind: execution.KindWorker, Status: execution.StatusCompleted,
			QueuedAt: now.Add(-30 * time.Minute), EndedAt: now.Add(-25 * time.Minute),
		}, now)

		if _, err := h.registry.SetSchedulerPaused(ctx, "human:ops", "deploy window"); err != nil {
			t.Fatalf("SetSchedulerPaused() error = %v", err)
		}

		health, err := h.observer.Health(ctx)
		if err != nil {
			t.Fatalf("Health() error = %v", err)
		}
		execHealth := health.LoopExecutions
		if execHealth.Status != executionHealthStatusWarn {
			t.Fatalf("LoopExecutions.Status = %q, want warn", execHealth.Status)
		}
		if execHealth.QueueDepthTotal != 1 || execHealth.OldestQueueAgeMilli != (4*time.Minute).Milliseconds() {
			t.Fatalf("queue depth = %d age=%d, want 1 / 4m", execHealth.QueueDepthTotal, execHealth.OldestQueueAgeMilli)
		}
		if execHealth.ActiveExecutions != 3 {
			t.Fatalf("ActiveExecutions = %d, want 3", execHealth.ActiveExecutions)
		}
		if execHealth.ActiveOrphanExecutions != 1 {
			t.Fatalf("ActiveOrphanExecutions = %d, want 1", execHealth.ActiveOrphanExecutions)
		}
		if len(execHealth.StuckExecutions) != 3 {
			t.Fatalf("StuckExecutions = %+v, want 3", execHealth.StuckExecutions)
		}
		if execHealth.StuckExecutions[0].ExecutionID != "exec-running-stuck" ||
			execHealth.StuckExecutions[1].ExecutionID != "exec-claimed-stuck" ||
			execHealth.StuckExecutions[2].ExecutionID != "exec-starting-orphan" {
			t.Fatalf("StuckExecutions order = %+v, want descending by age", execHealth.StuckExecutions)
		}
		if !health.SchedulerPause.Paused || health.SchedulerPause.Reason != "deploy window" {
			t.Fatalf("SchedulerPause = %+v, want paused for deploy window", health.SchedulerPause)
		}
	})

	t.Run("Should judge a started execution by its last sign of life", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name       string
			kind       execution.Kind
			sessionID  string
			heartbeat  time.Duration
			wantStatus string
			wantStuck  []string
		}{
			{
				name:       "Should report a Goal between two turns as healthy",
				kind:       execution.KindGoalSegment,
				heartbeat:  time.Minute,
				wantStatus: executionHealthStatusOK,
			},
			{
				name:       "Should report a long step with a recent heartbeat as healthy",
				kind:       execution.KindWorker,
				sessionID:  "sess-live",
				heartbeat:  5 * time.Minute,
				wantStatus: executionHealthStatusOK,
			},
			{
				name:       "Should report a coordinator that waits for a slow gate as healthy",
				kind:       execution.KindCoordinator,
				heartbeat:  2 * time.Minute,
				wantStatus: executionHealthStatusOK,
			},
			{
				name:       "Should report a step without a session and with an old heartbeat as stuck",
				kind:       execution.KindWorker,
				heartbeat:  31 * time.Minute,
				wantStatus: executionHealthStatusWarn,
				wantStuck:  []string{"exec-long"},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				h := newHarness(t)
				h.source.sessions = []*session.Info{
					{ID: "sess-live", AgentName: "coder", WorkspaceID: h.workspaceID, State: session.StateActive},
				}
				now := h.observer.now()
				startedAt := now.Add(-2 * time.Hour)
				seedObserveLoopRun(
					t, h.registry, "run-long", store.DefaultProfileID, h.workspaceID, "deploy", startedAt,
				)
				seedObserveLoopExecution(t, h.registry, &execution.Execution{
					ID: "exec-long", WorkspaceID: h.workspaceID, LoopRunID: "run-long",
					Kind: tc.kind, Status: execution.StatusRunning, SessionID: tc.sessionID,
					QueuedAt: startedAt, ClaimedAt: startedAt, StartedAt: startedAt,
					HeartbeatAt: now.Add(-tc.heartbeat),
				}, now)

				health, err := h.observer.Health(testutil.Context(t))
				if err != nil {
					t.Fatalf("Health() error = %v", err)
				}
				got := health.LoopExecutions
				if got.Status != tc.wantStatus {
					t.Errorf("LoopExecutions.Status = %q, want %q", got.Status, tc.wantStatus)
				}
				if got.ActiveOrphanExecutions != 0 {
					t.Errorf("ActiveOrphanExecutions = %d, want 0", got.ActiveOrphanExecutions)
				}
				var stuck []string
				for i := range got.StuckExecutions {
					stuck = append(stuck, got.StuckExecutions[i].ExecutionID)
				}
				if !slices.Equal(stuck, tc.wantStuck) {
					t.Errorf("StuckExecutions = %v, want %v", stuck, tc.wantStuck)
				}
			})
		}
	})

	t.Run("Should wrap open execution and scheduler pause read errors", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		ctx := testutil.Context(t)

		h.observer.registry = &failingExecutionHealthRegistry{
			GlobalDB: h.registry,
			openErr:  errors.New("open boom"),
		}
		if _, err := h.observer.Health(ctx); err == nil || !strings.Contains(err.Error(), "open boom") {
			t.Fatalf("Health(openErr) error = %v, want wrapped open boom", err)
		}

		h.observer.registry = &failingExecutionHealthRegistry{
			GlobalDB: h.registry,
			pauseErr: errors.New("pause boom"),
		}
		if _, err := h.observer.Health(ctx); err == nil || !strings.Contains(err.Error(), "pause boom") {
			t.Fatalf("Health(pauseErr) error = %v, want wrapped pause boom", err)
		}
	})

	t.Run("Should list sessions at most once during Health when sessionSource is nil", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		ctx := testutil.Context(t)
		now := h.now

		seedObserveLoopRun(t, h.registry, "run-single-list", store.DefaultProfileID, h.workspaceID, "health", now)
		seedObserveLoopExecution(t, h.registry, &execution.Execution{
			ID: "exec-running-1", WorkspaceID: h.workspaceID, LoopRunID: "run-single-list",
			Kind: execution.KindWorker, Status: execution.StatusRunning,
			SessionID: "sess-missing", QueuedAt: now.Add(-time.Minute),
			ClaimedAt: now.Add(-time.Minute), StartedAt: now.Add(-time.Minute),
		}, now)

		counting := &countingSessionListRegistry{GlobalDB: h.registry}
		h.observer.sessionSource = nil
		h.observer.registry = counting

		health, err := h.observer.Health(ctx)
		if err != nil {
			t.Fatalf("Health() error = %v", err)
		}
		if health.LoopExecutions.ActiveOrphanExecutions != 1 {
			t.Fatalf("ActiveOrphanExecutions = %d, want 1", health.LoopExecutions.ActiveOrphanExecutions)
		}
		if counting.listSessionsCalls != 1 {
			t.Fatalf("ListSessions calls = %d, want 1 (reused between activeSnapshot and orphan check)",
				counting.listSessionsCalls)
		}
	})
}

type countingSessionListRegistry struct {
	*globaldb.GlobalDB
	listSessionsCalls int
}

func (r *countingSessionListRegistry) ListSessions(
	ctx context.Context,
	query store.SessionListQuery,
) ([]store.SessionInfo, error) {
	r.listSessionsCalls++
	return r.GlobalDB.ListSessions(ctx, query)
}
