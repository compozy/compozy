//go:build integration

package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	loopdsl "github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/workspace"
)

var errLoopFailureBreakerIntegration = errors.New("forced breaker failure")

func testLoopActionLivenessIntegration(t *testing.T) {
	t.Helper()
	testLoopActionSettlementIntegration(
		t,
		"action-liveness",
		quietLoopActionExecutor{},
		execution.MaxControlResultBytes,
		false,
	)
}

func testLoopActionWithinBudgetResultIntegration(t *testing.T) {
	t.Helper()
	testLoopActionSettlementIntegration(
		t,
		"within-budget-result",
		oversizedLoopActionExecutor{dataBytes: execution.MaxControlResultBytes},
		2*execution.MaxControlResultBytes,
		false,
	)
}

func testLoopActionAboveBudgetResultIntegration(t *testing.T) {
	t.Helper()
	testLoopActionSettlementIntegration(
		t,
		"above-budget-result",
		oversizedLoopActionExecutor{dataBytes: execution.MaxControlResultBytes},
		execution.MaxControlResultBytes,
		true,
	)
}

func testLoopActionSettlementIntegration(
	t *testing.T,
	suffix string,
	executor looppkg.ActionExecutor,
	actionResultMaxBytes int64,
	wantFailure bool,
	configure ...func(*globaldb.GlobalDB, *loopActionRuntime),
) {
	t.Helper()

	ctx := testutil.Context(t)
	root := t.TempDir()
	db, err := openDaemonTestGlobalDBAtPath(ctx, filepath.Join(root, store.GlobalDatabaseName))
	if err != nil {
		t.Fatalf("OpenGlobalDB() error = %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})

	now := time.Now().UTC()
	workspaceID := "workspace-" + suffix
	if err := db.InsertWorkspace(ctx, workspace.Workspace{
		ID: workspaceID, Name: "Action liveness", RootDir: root, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("InsertWorkspace() error = %v", err)
	}

	resolved := compileManagedGoalDefinition(t, suffix, "worker", "main")
	if suffix == "claim-contention" {
		definition := resolved.Definition
		definition.Graph.Nodes[0].Kind = string(loopdsl.ActionRunAgent)
		definition.Graph.Nodes[0].Session = &loopdsl.SessionSpec{Isolated: true}
		definition.Graph.Nodes[0].Params = loopdsl.NodeParams{
			"agent":  "worker",
			"prompt": "Complete the claimed task",
			"output_schema": map[string]any{
				"type":       "object",
				"properties": map[string]any{"status": map[string]any{"type": "string"}},
			},
		}
		var err error
		resolved, err = looppkg.NewCompiler().Compile(definition)
		if err != nil {
			t.Fatal(err)
		}
	}
	run := looppkg.Run{
		ID:                looppkg.RunID("looprun-" + suffix),
		WorkspaceID:       looppkg.WorkspaceID(workspaceID),
		LoopName:          resolved.Definition.Meta.Name,
		Status:            looppkg.StatusRunning,
		ReattemptStrategy: looppkg.ReattemptFailedOnly,
		CreatedAt:         now,
		StartedAt:         now,
		LastProgressAt:    now,
		Inputs:            map[string]any{},
		IterationCap:      3,
		BudgetTokens:      100,
		BudgetWallSec:     60,
		BudgetOnExceeded:  loopdsl.BudgetExceededHalt,
	}
	applyResolvedLoopRunPinningForTest(t, &run, now, resolved)
	created, err := db.CreateLoopRunForStart(ctx, run, loopdsl.ConcurrencyAllow)
	if err != nil {
		t.Fatalf("CreateLoopRunForStart() error = %v", err)
	}

	actions, err := looppkg.NewActionRegistry(
		inertActionToolRegistry{},
		looppkg.WithActionGoalExecutor(executor),
		looppkg.WithActionRunAgentExecutor(executor),
		looppkg.WithActionDefaultMaxResultBytes(actionResultMaxBytes),
	)
	if err != nil {
		t.Fatalf("loop.NewActionRegistry() error = %v", err)
	}
	coordinator, err := looppkg.NewCoordinatorRunner(
		db,
		db,
		db,
		discardLogger(),
		looppkg.WithCoordinatorActionRegistry(actions),
	)
	if err != nil {
		t.Fatalf("loop.NewCoordinatorRunner() error = %v", err)
	}
	executions, err := execution.NewService(
		execution.WithStore(db),
		execution.WithActionResultMaxBytes(actionResultMaxBytes),
	)
	if err != nil {
		t.Fatalf("execution.NewService() error = %v", err)
	}
	coordExecutor, err := looppkg.NewCoordinatorExecutor(
		executions,
		db,
		coordinator,
		looppkg.NewStoreFinalizer(),
	)
	if err != nil {
		t.Fatalf("loop.NewCoordinatorExecutor() error = %v", err)
	}
	actor, err := actorpkg.DeriveDaemonContext("loop-action", "daemon.loop-action")
	if err != nil {
		t.Fatalf("DeriveDaemonContext() error = %v", err)
	}

	initial := claimLoopRunForIntegration(
		t,
		executions,
		db,
		created,
		execution.KindCoordinator,
		"",
		actor,
	)
	if _, err := coordExecutor.Start(ctx, execution.Fence{
		Key:        initial.Lease.Key,
		ClaimToken: initial.ClaimToken,
		CellEpoch:  initial.Lease.CellEpoch,
	}, actor); err != nil {
		t.Fatalf("CoordinatorExecutor.Start(initial coordinator) error = %v", err)
	}

	worker := queuedLoopWorkerForIntegration(t, db, created.ID, 1)
	runtime, err := newLoopActionRuntime(
		db,
		coordinator,
		nil,
		discardLogger(),
		nil,
		executions,
	)
	if err != nil {
		t.Fatalf("newLoopActionRuntime() error = %v", err)
	}
	t.Cleanup(func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := runtime.shutdown(shutdownCtx); err != nil {
			t.Errorf("loopActionRuntime.shutdown() error = %v", err)
		}
	})

	runtime.heartbeatInterval = func(time.Duration) time.Duration { return 5 * time.Millisecond }
	runtime.livenessPollInterval = func(time.Duration) time.Duration { return 5 * time.Millisecond }
	for _, setup := range configure {
		setup(db, runtime)
	}
	executeErr := runtime.executeQueuedRun(runtime.root, &worker, loopActionRuntimeReasonEnqueued)
	if wantFailure {
		if executeErr == nil || !errors.Is(executeErr, looppkg.ErrActionResultTooLarge) {
			t.Fatalf(
				"executeQueuedRun(above budget) error = %v, want ErrActionResultTooLarge",
				executeErr,
			)
		}
	} else if executeErr != nil {
		t.Fatalf("executeQueuedRun(quiet) error = %v", executeErr)
	}
	settled, err := db.GetExecution(ctx, worker.ID)
	if err != nil {
		t.Fatalf("GetExecution(settled worker) error = %v", err)
	}
	wantStatus := execution.StatusCompleted
	if wantFailure {
		wantStatus = execution.StatusFailed
	}
	if settled.Status.Normalize() != wantStatus || !settled.LeaseUntil.IsZero() {
		t.Fatalf("worker lease state = %#v, want %s without an owned lease", settled, wantStatus)
	}
	if settled.ClaimTokenHash == "" {
		t.Fatalf("worker ClaimTokenHash = empty, want retained fencing history")
	}
	outputs, err := db.ListGenerationOutputs(ctx, created.WorkspaceID, created.ID, 1)
	if err != nil {
		t.Fatalf("ListGenerationOutputs(completed worker) error = %v", err)
	}
	if len(outputs) != 1 {
		t.Fatalf("generation outputs = %#v, want one node cell", outputs)
	}
	if wantFailure && outputs[0].Status != "failed" {
		t.Fatalf("oversized generation output = %#v, want failed", outputs[0])
	}
	if wantFailure && (!strings.Contains(outputs[0].OutputRef, "action_result_too_large") ||
		!strings.Contains(outputs[0].OutputRef, `action node \"converge\"`) ||
		!strings.Contains(outputs[0].OutputRef, "65536-byte result limit")) {
		t.Fatalf("oversized generation output = %#v, want bounded node-aware diagnostic", outputs[0])
	}
	if !wantFailure && outputs[0].Status != "succeeded" {
		t.Fatalf("completed generation outputs = %#v, want succeeded", outputs)
	}
	if !wantFailure && strings.Contains(suffix, "within-budget") {
		if len(settled.ResultValue()) <= execution.MaxControlResultBytes ||
			!looppkg.OutputPayloadRequiresRef(settled.ResultValue()) {
			t.Fatalf(
				"settled result = %d bytes, want payload above inline output threshold",
				len(settled.ResultValue()),
			)
		}
		wantRef := looppkg.OutputRefForPayload(settled.ResultValue())
		if outputs[0].OutputRef != wantRef {
			t.Fatalf(
				"generation output ref = %q, want externalized blob ref %q",
				outputs[0].OutputRef,
				wantRef,
			)
		}
	}
}

func testLoopFailureBreakerIntegration(t *testing.T) {
	t.Helper()

	ctx := testutil.Context(t)
	root := t.TempDir()
	db, err := openDaemonTestGlobalDBAtPath(ctx, filepath.Join(root, store.GlobalDatabaseName))
	if err != nil {
		t.Fatalf("OpenGlobalDB() error = %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})

	now := time.Now().UTC()
	workspaceID := "workspace-failure-breaker"
	if err := db.InsertWorkspace(ctx, workspace.Workspace{
		ID: workspaceID, Name: "Failure breaker", RootDir: root, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("InsertWorkspace() error = %v", err)
	}

	resolved := compileFailureBreakerDefinition(t)
	run := looppkg.Run{
		ID:                "looprun-failure-breaker",
		WorkspaceID:       looppkg.WorkspaceID(workspaceID),
		LoopName:          resolved.Definition.Meta.Name,
		Status:            looppkg.StatusRunning,
		ReattemptStrategy: looppkg.ReattemptFailedOnly,
		CreatedAt:         now,
		StartedAt:         now,
		LastProgressAt:    now,
		Inputs:            map[string]any{},
		IterationCap:      3,
		BudgetTokens:      100,
		BudgetWallSec:     60,
		BudgetOnExceeded:  loopdsl.BudgetExceededHalt,
	}
	applyResolvedLoopRunPinningForTest(t, &run, now, resolved)
	created, err := db.CreateLoopRunForStart(ctx, run, loopdsl.ConcurrencyAllow)
	if err != nil {
		t.Fatalf("CreateLoopRunForStart() error = %v", err)
	}

	actions, err := looppkg.NewActionRegistry(
		inertActionToolRegistry{},
		looppkg.WithActionTransformExecutor(failureBreakerActionExecutor{}),
	)
	if err != nil {
		t.Fatalf("loop.NewActionRegistry() error = %v", err)
	}
	coordinator, err := looppkg.NewCoordinatorRunner(
		db,
		db,
		db,
		discardLogger(),
		looppkg.WithCoordinatorActionRegistry(actions),
	)
	if err != nil {
		t.Fatalf("loop.NewCoordinatorRunner() error = %v", err)
	}
	executions, err := execution.NewService(execution.WithStore(db))
	if err != nil {
		t.Fatalf("execution.NewService() error = %v", err)
	}
	coordExecutor, err := looppkg.NewCoordinatorExecutor(
		executions,
		db,
		coordinator,
		looppkg.NewStoreFinalizer(),
	)
	if err != nil {
		t.Fatalf("loop.NewCoordinatorExecutor() error = %v", err)
	}
	actor, err := actorpkg.DeriveDaemonContext("loop-breaker", "daemon.loop-breaker")
	if err != nil {
		t.Fatalf("DeriveDaemonContext() error = %v", err)
	}

	initial := claimLoopRunForIntegration(t, executions, db, created, execution.KindCoordinator, "", actor)
	if _, err := coordExecutor.Start(ctx, execution.Fence{
		Key:        initial.Lease.Key,
		ClaimToken: initial.ClaimToken,
		CellEpoch:  initial.Lease.CellEpoch,
	}, actor); err != nil {
		t.Fatalf("CoordinatorExecutor.Start(initial coordinator) error = %v", err)
	}

	runtime, err := newLoopActionRuntime(
		db,
		coordinator,
		nil,
		discardLogger(),
		nil,
		executions,
	)
	if err != nil {
		t.Fatalf("newLoopActionRuntime() error = %v", err)
	}
	t.Cleanup(func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := runtime.shutdown(shutdownCtx); err != nil {
			t.Errorf("loopActionRuntime.shutdown() error = %v", err)
		}
	})

	executeFailureBreakerGeneration(t, runtime, db, created.ID, 1, 2)
	firstWake, added, err := db.EnqueueLoopCoordinatorWake(
		ctx,
		string(created.ID),
		"failure-breaker-generation-1",
		actor.Origin,
		time.Now().UTC(),
	)
	if err != nil {
		t.Fatalf("EnqueueLoopCoordinatorWake(first) error = %v", err)
	}
	if !added {
		t.Fatal("EnqueueLoopCoordinatorWake(first) added = false, want true")
	}
	firstRetry := claimLoopRunForIntegration(
		t,
		executions,
		db,
		created,
		execution.KindCoordinator,
		firstWake.ID,
		actor,
	)
	firstRetryPlan, err := coordinator.Run(ctx, firstRetry.Lease.ExecutionID)
	if err != nil {
		t.Fatalf("CoordinatorRunner.Run(first retry) error = %v", err)
	}
	if firstRetryPlan.Terminal != nil || firstRetryPlan.NextCoordinator == nil {
		t.Fatalf(
			"first retry plan terminal/next = %#v/%#v, want retry continuation",
			firstRetryPlan.Terminal,
			firstRetryPlan.NextCoordinator,
		)
	}
	if _, err := coordExecutor.Start(ctx, execution.Fence{
		Key:        firstRetry.Lease.Key,
		ClaimToken: firstRetry.ClaimToken,
		CellEpoch:  firstRetry.Lease.CellEpoch,
	}, actor); err != nil {
		t.Fatalf("CoordinatorExecutor.Start(first retry coordinator) error = %v", err)
	}
	generationTwoScheduler := claimLoopRunForIntegration(
		t,
		executions,
		db,
		created,
		execution.KindCoordinator,
		"",
		actor,
	)
	if _, err := coordExecutor.Start(ctx, execution.Fence{
		Key:        generationTwoScheduler.Lease.Key,
		ClaimToken: generationTwoScheduler.ClaimToken,
		CellEpoch:  generationTwoScheduler.Lease.CellEpoch,
	}, actor); err != nil {
		t.Fatalf("CoordinatorExecutor.Start(generation two scheduler) error = %v", err)
	}

	executeFailureBreakerGeneration(t, runtime, db, created.ID, 2, 1)
	secondWake, added, err := db.EnqueueLoopCoordinatorWake(
		ctx,
		string(created.ID),
		"failure-breaker-generation-2",
		actor.Origin,
		time.Now().UTC(),
	)
	if err != nil {
		t.Fatalf("EnqueueLoopCoordinatorWake(second) error = %v", err)
	}
	if !added {
		t.Fatal("EnqueueLoopCoordinatorWake(second) added = false, want true")
	}
	secondRetry := claimLoopRunForIntegration(
		t,
		executions,
		db,
		created,
		execution.KindCoordinator,
		secondWake.ID,
		actor,
	)
	plan, err := coordinator.Run(ctx, secondRetry.Lease.ExecutionID)
	if err != nil {
		t.Fatalf("CoordinatorRunner.Run(second retry) error = %v", err)
	}
	if plan.Terminal != nil || plan.NextCoordinator == nil {
		t.Fatalf(
			"second retry plan terminal/next = %#v/%#v, want quarantine continuation",
			plan.Terminal,
			plan.NextCoordinator,
		)
	}
	if _, err := coordExecutor.Start(ctx, execution.Fence{
		Key:        secondRetry.Lease.Key,
		ClaimToken: secondRetry.ClaimToken,
		CellEpoch:  secondRetry.Lease.CellEpoch,
	}, actor); err != nil {
		t.Fatalf("CoordinatorExecutor.Start(second retry coordinator) error = %v", err)
	}
	activeRun, err := db.GetLoopRunByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetLoopRunByID(active) error = %v", err)
	}
	if activeRun.Status != looppkg.StatusRunning || activeRun.Generation != 2 {
		t.Fatalf("active Loop = %#v, want running generation 2 parked on quarantine", activeRun)
	}
	controls, err := db.ListNodeControls(ctx, created.WorkspaceID, created.ID)
	if err != nil {
		t.Fatalf("ListNodeControls() error = %v", err)
	}
	controlByNode := make(map[looppkg.NodeID]looppkg.NodeControl, len(controls))
	for _, control := range controls {
		controlByNode[control.NodeID] = control
	}
	if !controlByNode["failing"].Quarantined || controlByNode["passing"].Quarantined {
		t.Fatalf("node controls = %#v, want only failing quarantined", controls)
	}
}

func compileFailureBreakerDefinition(t *testing.T) *looppkg.ResolvedDefinition {
	t.Helper()

	base := compileManagedGoalDefinition(t, "failure-breaker", "worker", "failure")
	definition := base.Definition
	definition.Contract.NoProgress.Window = 10
	failing := definition.Graph.Nodes[0]
	failing.ID = "failing"
	failing.Kind = string(loopdsl.ActionTransform)
	failing.Session = nil
	failing.Params = loopdsl.NodeParams{"map": map[string]any{
		"status": map[string]any{"value": "failed"},
	}}
	passing := failing
	passing.ID = "passing"
	passing.Params = loopdsl.NodeParams{"map": map[string]any{
		"status": map[string]any{"value": "complete"},
	}}
	definition.Graph.Nodes = []loopdsl.Node{failing, passing}

	resolved, err := looppkg.NewCompiler().Compile(definition)
	if err != nil {
		t.Fatalf("Compile(failure breaker definition) error = %v", err)
	}
	return resolved
}

func executeFailureBreakerGeneration(
	t *testing.T,
	runtime *loopActionRuntime,
	db *globaldb.GlobalDB,
	loopRunID looppkg.RunID,
	generation int,
	wantRuns int,
) {
	t.Helper()

	ctx := testutil.Context(t)
	runs := queuedLoopWorkersForIntegration(t, db, loopRunID, generation)
	if len(runs) != wantRuns {
		t.Fatalf("generation %d queued workers = %#v, want %d", generation, runs, wantRuns)
	}
	for idx := range runs {
		run := &runs[idx]
		var metadata loopGoalIntegrationRunMetadata
		if err := json.Unmarshal(run.Metadata, &metadata); err != nil {
			t.Fatalf("decode generation %d worker metadata error = %v", generation, err)
		}
		executeErr := runtime.executeQueuedRun(ctx, run, loopActionRuntimeReasonEnqueued)
		if metadata.NodeID == "failing" {
			if !errors.Is(executeErr, errLoopFailureBreakerIntegration) {
				t.Fatalf(
					"executeQueuedRun(failing generation %d) error = %v, want %v",
					generation,
					executeErr,
					errLoopFailureBreakerIntegration,
				)
			}
			continue
		}
		if executeErr != nil {
			t.Fatalf("executeQueuedRun(passing generation %d) error = %v", generation, executeErr)
		}
	}
}

func queuedLoopWorkersForIntegration(
	t *testing.T,
	db loopRuntimeStore,
	loopRunID looppkg.RunID,
	generation int,
) []execution.Execution {
	t.Helper()

	runs, err := db.ListExecutionsByStatus(
		testutil.Context(t),
		[]execution.Status{execution.StatusQueued},
	)
	if err != nil {
		t.Fatalf("ListExecutionsByStatus(queued) error = %v", err)
	}
	workers := make([]execution.Execution, 0, len(runs))
	for _, run := range runs {
		if run.LoopRunID != string(loopRunID) || !run.IsLoopWorker() {
			continue
		}
		var metadata loopGoalIntegrationRunMetadata
		if err := json.Unmarshal(run.Metadata, &metadata); err != nil {
			t.Fatalf("decode worker metadata error = %v", err)
		}
		if metadata.Generation == generation {
			workers = append(workers, run)
		}
	}
	return workers
}

type failureBreakerActionExecutor struct{}

func (failureBreakerActionExecutor) Execute(
	_ context.Context,
	node loopdsl.Node,
	_ looppkg.ActionExecutionInput,
) (looppkg.ActionRawResult, error) {
	if node.ID == "failing" {
		return looppkg.ActionRawResult{}, errLoopFailureBreakerIntegration
	}
	return looppkg.ActionRawResult{Value: map[string]any{"status": "complete"}}, nil
}

func (failureBreakerActionExecutor) Harvest(
	_ context.Context,
	raw looppkg.ActionRawResult,
	_ loopdsl.Node,
) (looppkg.ActionOutput, error) {
	return looppkg.ActionOutput{Value: raw.Value}, nil
}

func queuedLoopWorkerForIntegration(
	t *testing.T,
	db loopRuntimeStore,
	loopRunID looppkg.RunID,
	generation int,
) execution.Execution {
	t.Helper()

	runs, err := db.ListExecutionsByStatus(
		testutil.Context(t),
		[]execution.Status{execution.StatusQueued},
	)
	if err != nil {
		t.Fatalf("ListExecutionsByStatus(queued) error = %v", err)
	}
	for _, run := range runs {
		if run.LoopRunID != string(loopRunID) || !run.IsLoopWorker() {
			continue
		}
		var metadata loopGoalIntegrationRunMetadata
		if err := json.Unmarshal(run.Metadata, &metadata); err != nil {
			t.Fatalf("decode worker metadata error = %v", err)
		}
		if metadata.Generation == generation {
			return run
		}
	}
	t.Fatalf("no queued Loop worker for generation %d", generation)
	return execution.Execution{}
}

type quietLoopActionExecutor struct{}

func (e quietLoopActionExecutor) Execute(
	ctx context.Context,
	_ loopdsl.Node,
	_ looppkg.ActionExecutionInput,
) (looppkg.ActionRawResult, error) {
	timer := time.NewTimer(75 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-timer.C:
		return looppkg.ActionRawResult{Value: map[string]any{"status": "complete"}}, nil
	case <-ctx.Done():
		return looppkg.ActionRawResult{}, ctx.Err()
	}
}

func (quietLoopActionExecutor) Harvest(
	_ context.Context,
	raw looppkg.ActionRawResult,
	_ loopdsl.Node,
) (looppkg.ActionOutput, error) {
	return looppkg.ActionOutput{Value: raw.Value}, nil
}

type oversizedLoopActionExecutor struct {
	dataBytes int
}

func (e oversizedLoopActionExecutor) Execute(
	_ context.Context,
	_ loopdsl.Node,
	_ looppkg.ActionExecutionInput,
) (looppkg.ActionRawResult, error) {
	return looppkg.ActionRawResult{Value: map[string]any{
		"status": "complete",
		"data":   strings.Repeat("x", e.dataBytes),
	}}, nil
}

func (oversizedLoopActionExecutor) Harvest(
	_ context.Context,
	raw looppkg.ActionRawResult,
	_ loopdsl.Node,
) (looppkg.ActionOutput, error) {
	return looppkg.ActionOutput{Value: raw.Value}, nil
}

func testLoopActionPersistenceContention(t *testing.T, oversized, duringExecution bool, lifecycle ...string) {
	t.Helper()
	executor := &contendedLoopActionExecutor{t: t, oversized: oversized, duringExecution: duringExecution}
	suffix := "contended-complete"
	if oversized {
		suffix = "contended-fail"
	}
	testLoopActionSettlementIntegration(t, suffix, executor, execution.MaxControlResultBytes, oversized,
		func(db *globaldb.GlobalDB, runtime *loopActionRuntime) {
			executor.db = db
			runtime.persistenceAttemptTimeout = time.Second
			runtime.heartbeatInterval = func(time.Duration) time.Duration { return time.Minute }
			if duringExecution {
				runtime.heartbeatInterval = func(time.Duration) time.Duration { return 5 * time.Millisecond }
			}
			if len(lifecycle) > 0 && lifecycle[0] == "shutdown" {
				executor.duringContention = runtime.cancel
			}
			if len(lifecycle) > 0 && lifecycle[0] == "expiry" {
				var offset atomic.Int64
				runtime.now = func() time.Time { return time.Now().UTC().Add(time.Duration(offset.Load())) }
				executor.duringContention = func() { offset.Store(int64(10 * time.Minute)) }
			}
		})
	if calls := executor.calls.Load(); calls != 1 {
		t.Fatalf("action executions = %d, want one", calls)
	}
}

type contendedLoopActionExecutor struct {
	t                *testing.T
	db               *globaldb.GlobalDB
	oversized        bool
	duringExecution  bool
	calls            atomic.Int32
	duringContention func()
}

func (e *contendedLoopActionExecutor) Execute(
	ctx context.Context,
	_ loopdsl.Node,
	_ looppkg.ActionExecutionInput,
) (looppkg.ActionRawResult, error) {
	e.calls.Add(1)
	locked, done := make(chan struct{}), make(chan error, 1)
	unlocked := make(chan struct{})
	go func() {
		defer close(unlocked)
		done <- store.ExecuteWriteOperation(e.t.Context(), e.db.DB(), "hold action settlement writer", func(ctx context.Context, _ *store.WriteTx) error {
			close(locked)
			if e.duringContention != nil {
				select {
				case <-time.After(200 * time.Millisecond):
					e.duringContention()
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			timer := time.NewTimer(2200 * time.Millisecond)
			defer timer.Stop()
			select {
			case <-timer.C:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}()
	select {
	case <-locked:
	case err := <-done:
		return looppkg.ActionRawResult{}, err
	case <-ctx.Done():
		return looppkg.ActionRawResult{}, ctx.Err()
	}
	e.t.Cleanup(func() {
		if err := <-done; err != nil {
			e.t.Error(err)
		}
	})
	if e.duringExecution {
		select {
		case <-unlocked:
		case <-ctx.Done():
			return looppkg.ActionRawResult{}, ctx.Err()
		}
	}
	value := map[string]any{"status": "complete"}
	if e.oversized {
		value["data"] = strings.Repeat("x", execution.MaxControlResultBytes)
	}
	return looppkg.ActionRawResult{Value: value}, nil
}

func (*contendedLoopActionExecutor) Harvest(
	_ context.Context,
	raw looppkg.ActionRawResult,
	_ loopdsl.Node,
) (looppkg.ActionOutput, error) {
	return looppkg.ActionOutput{Value: raw.Value}, nil
}

func testLoopActionClaimContention(t *testing.T) {
	t.Helper()
	executor := &claimCheckingLoopActionExecutor{}
	var observed *contendedLoopClaimManager
	testLoopActionSettlementIntegration(t, "claim-contention", executor, execution.MaxControlResultBytes, false,
		func(db *globaldb.GlobalDB, runtime *loopActionRuntime) {
			executor.db = db
			observed = &contendedLoopClaimManager{
				loopActionExecutionService: runtime.executions,
				db:                         db,
				ctx:                        t.Context(),
			}
			runtime.executions = observed
			runtime.persistenceAttemptTimeout = 100 * time.Millisecond
		})
	if observed.calls.Load() < 2 || executor.calls.Load() != 1 {
		t.Fatalf(
			"claim/action calls = %d/%d, want retried claim and one action",
			observed.calls.Load(),
			executor.calls.Load(),
		)
	}
}

type contendedLoopClaimManager struct {
	loopActionExecutionService
	db    *globaldb.GlobalDB
	ctx   context.Context
	calls atomic.Int32
}

func (m *contendedLoopClaimManager) Claim(
	ctx context.Context,
	request execution.ClaimRequest,
	actor actorpkg.Context,
) (*execution.Claim, error) {
	if m.calls.Add(1) != 1 {
		return m.loopActionExecutionService.Claim(ctx, request, actor)
	}
	locked, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- store.ExecuteWriteOperation(m.ctx, m.db.DB(), "hold action claim writer", func(writerCtx context.Context, _ *store.WriteTx) error {
			close(locked)
			select {
			case <-release:
				return nil
			case <-writerCtx.Done():
				return writerCtx.Err()
			}
		})
	}()
	select {
	case <-locked:
	case err := <-done:
		return nil, err
	case <-m.ctx.Done():
		close(release)
		return nil, m.ctx.Err()
	}
	attemptCtx, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	claim, err := m.loopActionExecutionService.Claim(attemptCtx, request, actor)
	close(release)
	writerErr := <-done
	return claim, errors.Join(err, writerErr)
}

type claimCheckingLoopActionExecutor struct {
	quietLoopActionExecutor
	db    *globaldb.GlobalDB
	calls atomic.Int32
}

func (e *claimCheckingLoopActionExecutor) Execute(
	ctx context.Context,
	node loopdsl.Node,
	in looppkg.ActionExecutionInput,
) (looppkg.ActionRawResult, error) {
	e.calls.Add(1)
	runs, err := e.db.ListExecutionsByStatus(ctx, []execution.Status{
		execution.StatusClaimed,
		execution.StatusStarting,
		execution.StatusRunning,
	})
	if err != nil {
		return looppkg.ActionRawResult{}, err
	}
	found := false
	for _, run := range runs {
		if run.IsLoopWorker() && run.LoopRunID == string(in.LoopRunID) {
			found = run.ClaimTokenHash != "" && !run.ClaimedAt.IsZero()
		}
	}
	if !found {
		return looppkg.ActionRawResult{}, errors.New("action has no durably claimed worker")
	}
	return e.quietLoopActionExecutor.Execute(ctx, node, in)
}
