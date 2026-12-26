package globaldb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

type execTransitionResult struct {
	name   string
	execID string
	err    error
}

func TestGlobalDBLoopExecutionLeaseAdversarialFencing(t *testing.T) {
	t.Parallel()

	t.Run("Should give one owner to concurrent exact-execution claims", func(t *testing.T) {
		t.Parallel()

		globalDB := openTestGlobalDB(t)
		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 18, 21, 45, 0, 0, time.UTC)
		execRow := seedAdversarialWorkerExecutions(ctx, t, globalDB, "exact", "", store.DefaultProfileID, 1, now)[0]
		svc := newExecutionServiceForTest(t, globalDB, func() time.Time { return now })

		type claimAttempt struct {
			claim *execution.Claim
			err   error
		}
		attempts := make([]claimAttempt, 8)
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(len(attempts))
		for idx := range attempts {
			go func(idx int) {
				defer wg.Done()
				<-start
				attempts[idx].claim, attempts[idx].err = svc.Claim(ctx, execution.ClaimRequest{
					Key:           execRow.Key(),
					CellEpoch:     execRow.CellEpoch,
					LeaseDuration: time.Minute,
					At:            now,
				}, coordinatorActorContextForTest())
			}(idx)
		}
		close(start)
		wg.Wait()

		var winner *execution.Claim
		losers := 0
		for idx := range attempts {
			switch {
			case attempts[idx].err == nil:
				winner = attempts[idx].claim
			case errors.Is(attempts[idx].err, execution.ErrInvalidStatusTransition),
				errors.Is(attempts[idx].err, execution.ErrConflict),
				errors.Is(attempts[idx].err, execution.ErrNoClaimableExecution):
				losers++
			default:
				t.Fatalf("attempt %d error = %v, want single claim winner", idx, attempts[idx].err)
			}
		}
		if winner == nil || losers != len(attempts)-1 {
			t.Fatalf("exact-claim outcomes = winner:%v losers:%d, want 1/%d", winner != nil, losers, len(attempts)-1)
		}
		if winner.ClaimToken == "" {
			t.Fatal("winner ClaimToken is empty, want raw token returned once")
		}
		stored, err := globalDB.GetExecution(ctx, execRow.ID)
		if err != nil {
			t.Fatalf("GetExecution(%q) error = %v", execRow.ID, err)
		}
		if !actor.VerifyClaimToken(winner.ClaimToken, stored.ClaimTokenHash) {
			t.Fatal("winner ClaimToken does not verify against persisted hash")
		}
		if stored.Status != execution.StatusClaimed || stored.ClaimTokenHash == "" {
			t.Fatalf("stored execution = %#v, want claimed with hash", stored)
		}

		if _, err := svc.Claim(ctx, execution.ClaimRequest{
			Key:           execRow.Key(),
			CellEpoch:     execRow.CellEpoch,
			LeaseDuration: time.Minute,
			At:            now.Add(time.Second),
		}, coordinatorActorContextForTest()); !errors.Is(err, execution.ErrNoClaimableExecution) {
			t.Fatalf("late Claim() error = %v, want ErrNoClaimableExecution", err)
		}
		afterLate, err := globalDB.GetExecution(ctx, execRow.ID)
		if err != nil {
			t.Fatalf("GetExecution(%q after late claim) error = %v", execRow.ID, err)
		}
		if afterLate.ClaimTokenHash != stored.ClaimTokenHash {
			t.Fatalf(
				"ownership changed after late claim: got %q, want %q",
				afterLate.ClaimTokenHash,
				stored.ClaimTokenHash,
			)
		}
	})

	t.Run("Should allow only one release complete or fail transition for one active lease", func(t *testing.T) {
		t.Parallel()

		globalDB := openTestGlobalDB(t)
		ctx := testutil.Context(t)
		now := time.Date(2026, 5, 19, 10, 30, 0, 0, time.UTC)
		execRow := seedAdversarialWorkerExecutions(ctx, t, globalDB, "race", "", store.DefaultProfileID, 1, now)[0]
		svc := newExecutionServiceForTest(t, globalDB, func() time.Time { return now.Add(20 * time.Second) })
		claim, err := svc.Claim(ctx, execution.ClaimRequest{
			Key:           execRow.Key(),
			CellEpoch:     execRow.CellEpoch,
			LeaseDuration: time.Minute,
			At:            now,
		}, coordinatorActorContextForTest())
		if err != nil {
			t.Fatalf("Claim() error = %v", err)
		}

		assertExecLeaseRejectsWrongTokens(ctx, t, globalDB, svc, claim, now.Add(10*time.Second))

		fence := claimFenceForTest(claim)
		principal := coordinatorActorContextForTest()
		attempts := []struct {
			name string
			run  func() error
		}{
			{
				name: "release",
				run: func() error {
					_, relErr := svc.Release(ctx, fence, "handoff-race", principal)
					return relErr
				},
			},
			{
				name: "complete",
				run: func() error {
					_, compErr := svc.Complete(ctx, fence, execution.Completion{
						Result: json.RawMessage(`{"ok":true}`),
						At:     now.Add(20 * time.Second),
					}, principal)
					return compErr
				},
			},
			{
				name: "fail",
				run: func() error {
					_, failErr := svc.Fail(ctx, fence, execution.Failure{
						Error: "worker failed during race",
						At:    now.Add(20 * time.Second),
					}, principal)
					return failErr
				},
			},
		}

		results := make([]execTransitionResult, len(attempts))
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(len(attempts))
		for idx := range attempts {
			go func(idx int) {
				defer wg.Done()
				<-start
				results[idx] = execTransitionResult{
					name:   attempts[idx].name,
					execID: claim.Lease.ExecutionID,
					err:    attempts[idx].run(),
				}
			}(idx)
		}
		close(start)
		wg.Wait()

		successes := make([]execTransitionResult, 0, 1)
		for _, result := range results {
			if result.err == nil {
				successes = append(successes, result)
				continue
			}
			if !isExpectedExecLeaseRaceError(result.err) {
				t.Fatalf("%s error = %v, want lease race error", result.name, result.err)
			}
		}
		if got, want := len(successes), 1; got != want {
			t.Fatalf("successful transitions = %d, want %d (results=%#v)", got, want, results)
		}
		assertExecLeaseRaceWinner(ctx, t, globalDB, &successes[0])
		if _, err := svc.Heartbeat(
			ctx, fence, execution.Usage{LeaseDuration: time.Minute},
		); !isExpectedExecLeaseRaceError(err) {
			t.Fatalf("Heartbeat(after race winner) error = %v, want lease race error", err)
		}
	})

	t.Run("Should enforce a singular active coordinator lease daemon-wide", func(t *testing.T) {
		t.Parallel()

		globalDB := openTestGlobalDB(t)
		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 19, 10, 0, 0, 0, time.UTC)
		wsA := registerWorkspaceForGlobalTests(t, globalDB, "coord-single-a", t.TempDir())
		wsB := registerWorkspaceForGlobalTests(t, globalDB, "coord-single-b", t.TempDir())
		runA := seedAdversarialLoopRun(ctx, t, globalDB, "run-coord-a", wsA, store.DefaultProfileID, now)
		runB := seedAdversarialLoopRun(ctx, t, globalDB, "run-coord-b", wsB, store.DefaultProfileID, now)
		coordA := execution.Execution{
			ID: "exec-coord-a", ProfileID: store.DefaultProfileID, WorkspaceID: wsA,
			LoopRunID: string(runA.ID), Kind: execution.KindCoordinator, Status: execution.StatusQueued, QueuedAt: now,
		}
		coordB := execution.Execution{
			ID: "exec-coord-b", ProfileID: store.DefaultProfileID, WorkspaceID: wsB,
			LoopRunID: string(runB.ID), Kind: execution.KindCoordinator, Status: execution.StatusQueued, QueuedAt: now,
		}
		seedLoopExecutionForTest(ctx, t, globalDB, &coordA)
		seedLoopExecutionForTest(ctx, t, globalDB, &coordB)

		svc := newExecutionServiceForTest(t, globalDB, func() time.Time { return now })
		targets := []execution.Key{coordA.Key(), coordB.Key()}
		errs := make([]error, len(targets))
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(len(targets))
		for idx := range targets {
			go func(idx int) {
				defer wg.Done()
				<-start
				_, errs[idx] = svc.Claim(ctx, execution.ClaimRequest{
					Key:           targets[idx],
					LeaseDuration: time.Minute,
					At:            now,
				}, coordinatorActorContextForTest())
			}(idx)
		}
		close(start)
		wg.Wait()

		wins, activeConflicts := 0, 0
		for idx, err := range errs {
			switch {
			case err == nil:
				wins++
			case errors.Is(err, execution.ErrActiveCoordinatorLease):
				activeConflicts++
			default:
				t.Fatalf("coordinator claim %d error = %v, want nil or ErrActiveCoordinatorLease", idx, err)
			}
		}
		if wins != 1 || activeConflicts != 1 {
			t.Fatalf("coordinator claim outcomes = wins:%d activeConflicts:%d, want 1/1", wins, activeConflicts)
		}
	})
}

// An active gate must leave capacity for unrelated Loop runs. Claims still share one global pool.
func TestGlobalDBCoordinatorPool(t *testing.T) {
	t.Parallel()
	t.Run("Should claim independent runs up to the configured capacity", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 19, 10, 0, 0, 0, time.UTC)
		svc := newExecutionServiceForTest(
			t,
			db,
			func() time.Time { return now },
			execution.WithCoordinatorConcurrency(2),
		)
		ws := registerWorkspaceForGlobalTests(t, db, "pooled-coordinators", t.TempDir())
		for idx, id := range []string{"a", "b", "c"} {
			run := seedAdversarialLoopRun(ctx, t, db, "run-coord-"+id, ws, store.DefaultProfileID, now)
			coord := execution.Execution{
				ID:          "exec-coord-" + id,
				ProfileID:   store.DefaultProfileID,
				WorkspaceID: ws,
				LoopRunID:   string(run.ID),
				Kind:        execution.KindCoordinator,
				Status:      execution.StatusQueued,
				QueuedAt:    now,
			}
			seedLoopExecutionForTest(ctx, t, db, &coord)
			_, err := svc.Claim(
				ctx,
				execution.ClaimRequest{Key: coord.Key(), LeaseDuration: time.Minute, At: now},
				coordinatorActorContextForTest(),
			)
			if (idx < 2 && err != nil) || (idx == 2 && !errors.Is(err, execution.ErrActiveCoordinatorLease)) {
				t.Fatalf("claim %d: %v", idx, err)
			}
		}
	})
}

func TestGlobalDBLoopExecutionWorkspaceActiveCap(t *testing.T) {
	t.Parallel()

	t.Run("Should enforce project workspace active cap across profiles under concurrency", func(t *testing.T) {
		t.Parallel()

		globalDB := openTestGlobalDB(t)
		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 18, 22, 0, 0, 0, time.UTC)
		workspaceID := registerWorkspaceForGlobalTests(t, globalDB, "exec-cap", t.TempDir())
		secondProfile := seedAdversarialProfile(ctx, t, globalDB, "01ARZ3NDEKTSV4RRFFQ69G5FAV", now)
		execA := seedAdversarialWorkerExecutions(
			ctx, t, globalDB, "cap-p1", workspaceID, store.DefaultProfileID, 1, now,
		)[0]
		execB := seedAdversarialWorkerExecutions(ctx, t, globalDB, "cap-p2", workspaceID, secondProfile, 1, now)[0]
		svc := newExecutionServiceForTest(
			t,
			globalDB,
			func() time.Time { return now },
			execution.WithWorkspaceActiveRunCap(1),
		)

		targets := []execution.Execution{execA, execB}
		errs := make([]error, len(targets))
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(len(targets))
		for idx := range targets {
			go func(idx int) {
				defer wg.Done()
				<-start
				_, errs[idx] = svc.Claim(ctx, execution.ClaimRequest{
					Key:           targets[idx].Key(),
					CellEpoch:     targets[idx].CellEpoch,
					LeaseDuration: time.Minute,
					At:            now,
				}, coordinatorActorContextForTest())
			}(idx)
		}
		close(start)
		wg.Wait()

		successes, deferred := 0, 0
		for idx, err := range errs {
			switch {
			case err == nil:
				successes++
			case errors.Is(err, execution.ErrWorkspaceActiveRunCapReached):
				deferred++
			default:
				t.Fatalf("attempt %d error = %v, want success or ErrWorkspaceActiveRunCapReached", idx, err)
			}
		}
		if successes != 1 || deferred != 1 {
			t.Fatalf("claim outcomes = successes:%d deferred:%d, want 1/1", successes, deferred)
		}
		activeCount, err := globalDB.CountActiveWorkspaceExecutionLeases(ctx, workspaceID, now)
		if err != nil {
			t.Fatalf("CountActiveWorkspaceExecutionLeases() error = %v", err)
		}
		if activeCount != 1 {
			t.Fatalf("CountActiveWorkspaceExecutionLeases() = %d, want 1", activeCount)
		}
	})

	t.Run("Should isolate workspace capacity and reopen after completion or lease expiry", func(t *testing.T) {
		t.Parallel()

		globalDB := openTestGlobalDB(t)
		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 18, 22, 30, 0, 0, time.UTC)
		wsA := registerWorkspaceForGlobalTests(t, globalDB, "exec-cap-a", t.TempDir())
		wsB := registerWorkspaceForGlobalTests(t, globalDB, "exec-cap-b", t.TempDir())
		execsA := seedAdversarialWorkerExecutions(ctx, t, globalDB, "cap-a", wsA, store.DefaultProfileID, 3, now)
		execsB := seedAdversarialWorkerExecutions(ctx, t, globalDB, "cap-b", wsB, store.DefaultProfileID, 1, now)
		svc := newExecutionServiceForTest(
			t,
			globalDB,
			func() time.Time { return now },
			execution.WithWorkspaceActiveRunCap(1),
		)

		first, err := svc.Claim(ctx, execution.ClaimRequest{
			Key: execsA[0].Key(), CellEpoch: execsA[0].CellEpoch, LeaseDuration: time.Minute, At: now,
		}, coordinatorActorContextForTest())
		if err != nil {
			t.Fatalf("Claim(workspace A first) error = %v", err)
		}
		if _, err := svc.Claim(ctx, execution.ClaimRequest{
			Key: execsA[1].Key(), CellEpoch: execsA[1].CellEpoch, LeaseDuration: time.Minute,
			At: now.Add(30 * time.Second),
		}, coordinatorActorContextForTest()); !errors.Is(err, execution.ErrWorkspaceActiveRunCapReached) {
			t.Fatalf("Claim(workspace A capped) error = %v, want ErrWorkspaceActiveRunCapReached", err)
		}
		if _, err := svc.Claim(ctx, execution.ClaimRequest{
			Key: execsB[0].Key(), CellEpoch: execsB[0].CellEpoch, LeaseDuration: time.Minute,
			At: now.Add(30 * time.Second),
		}, coordinatorActorContextForTest()); err != nil {
			t.Fatalf("Claim(workspace B isolated) error = %v", err)
		}
		if _, err := svc.Complete(ctx, claimFenceForTest(first), execution.Completion{
			Result: json.RawMessage(`{"completed":true}`),
			At:     now.Add(40 * time.Second),
		}, coordinatorActorContextForTest()); err != nil {
			t.Fatalf("Complete(workspace A first) error = %v", err)
		}
		second, err := svc.Claim(ctx, execution.ClaimRequest{
			Key: execsA[1].Key(), CellEpoch: execsA[1].CellEpoch, LeaseDuration: time.Minute,
			At: now.Add(40 * time.Second),
		}, coordinatorActorContextForTest())
		if err != nil {
			t.Fatalf("Claim(workspace A after completion) error = %v", err)
		}
		if _, err := svc.Claim(ctx, execution.ClaimRequest{
			Key: execsA[2].Key(), CellEpoch: execsA[2].CellEpoch, LeaseDuration: time.Minute,
			At: now.Add(50 * time.Second),
		}, coordinatorActorContextForTest()); !errors.Is(err, execution.ErrWorkspaceActiveRunCapReached) {
			t.Fatalf("Claim(workspace A before expiry) error = %v, want ErrWorkspaceActiveRunCapReached", err)
		}
		if _, err := svc.Claim(ctx, execution.ClaimRequest{
			Key: execsA[2].Key(), CellEpoch: execsA[2].CellEpoch, LeaseDuration: time.Minute,
			At: second.Lease.LeaseUntil.Add(time.Nanosecond),
		}, coordinatorActorContextForTest()); err != nil {
			t.Fatalf("Claim(workspace A after expiry) error = %v", err)
		}
	})

	t.Run("Should give the places of a project only to actions that work", func(t *testing.T) {
		t.Parallel()

		globalDB := openTestGlobalDB(t)
		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 18, 22, 45, 0, 0, time.UTC)
		workspaceID := registerWorkspaceForGlobalTests(t, globalDB, "exec-cap-waiting", t.TempDir())
		execs := seedAdversarialWorkerExecutions(
			ctx, t, globalDB, "cap-waiting", workspaceID, store.DefaultProfileID, 3, now,
		)
		coordinator := execution.Execution{
			ID: "exec-cap-coordinator", ProfileID: store.DefaultProfileID, WorkspaceID: workspaceID,
			LoopRunID: execs[0].LoopRunID, Kind: execution.KindCoordinator, Status: execution.StatusQueued,
			QueuedAt: now,
		}
		seedLoopExecutionForTest(ctx, t, globalDB, &coordinator)
		svc := newExecutionServiceForTest(
			t,
			globalDB,
			func() time.Time { return now },
			execution.WithWorkspaceActiveRunCap(1),
		)
		claim := func(exec *execution.Execution) error {
			_, err := svc.Claim(ctx, execution.ClaimRequest{
				Key: exec.Key(), CellEpoch: exec.CellEpoch, LeaseDuration: time.Minute, At: now,
			}, coordinatorActorContextForTest())
			return err
		}
		setGoalPhase := func(phase string, status string) {
			t.Helper()
			if _, err := globalDB.DB().ExecContext(ctx, `INSERT INTO loop_goal_checkpoints (
				loop_run_id, generation, node_id, item_index, execution_id, phase, goal_status,
				turn_limit, context_nudge_ratio, updated_at
			) VALUES (?, 1, ?, 0, ?, ?, ?, 3, 0.8, ?)
			ON CONFLICT (loop_run_id, generation, node_id, item_index)
			DO UPDATE SET phase = excluded.phase, goal_status = excluded.goal_status`,
				execs[0].LoopRunID, *execs[0].NodeID, execs[0].ID, phase, status,
				store.FormatTimestamp(now)); err != nil {
				t.Fatalf("set Goal phase %q error = %v", phase, err)
			}
		}

		if err := claim(&execs[0]); err != nil {
			t.Fatalf("Claim(Goal) error = %v", err)
		}
		if err := claim(&execs[1]); !errors.Is(err, execution.ErrWorkspaceActiveRunCapReached) {
			t.Fatalf("Claim(full project) error = %v, want ErrWorkspaceActiveRunCapReached", err)
		}
		if err := claim(&coordinator); err != nil {
			t.Fatalf("Claim(coordinator of a full project) error = %v", err)
		}
		setGoalPhase("waiting", "waiting")
		if err := claim(&execs[1]); err != nil {
			t.Fatalf("Claim(while the Goal waits) error = %v", err)
		}
		setGoalPhase("preparing", "active")
		count, err := globalDB.CountActiveWorkspaceExecutionLeases(ctx, workspaceID, now)
		if err != nil || count != 2 {
			t.Fatalf("active executions after the wait = %d, %v, want the Goal and the worker", count, err)
		}
		if err := claim(&execs[2]); !errors.Is(err, execution.ErrWorkspaceActiveRunCapReached) {
			t.Fatalf("Claim(after the wait) error = %v, want ErrWorkspaceActiveRunCapReached", err)
		}
	})

	t.Run("Should exempt user-scope executions from workspace active execution cap", func(t *testing.T) {
		t.Parallel()

		globalDB := openTestGlobalDB(t)
		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 18, 23, 0, 0, 0, time.UTC)
		userExecs := seedAdversarialWorkerExecutions(
			ctx, t, globalDB, "user-exempt", "", store.DefaultProfileID, 2, now,
		)
		svc := newExecutionServiceForTest(
			t,
			globalDB,
			func() time.Time { return now },
			execution.WithWorkspaceActiveRunCap(1),
		)

		for idx := range userExecs {
			if _, err := svc.Claim(ctx, execution.ClaimRequest{
				Key: userExecs[idx].Key(), CellEpoch: userExecs[idx].CellEpoch, LeaseDuration: time.Minute, At: now,
			}, coordinatorActorContextForTest()); err != nil {
				t.Fatalf("Claim(user scope #%d) error = %v, want @user exempt from cap", idx, err)
			}
		}
		count, err := globalDB.CountActiveWorkspaceExecutionLeases(ctx, "", now)
		if err != nil {
			t.Fatalf("CountActiveWorkspaceExecutionLeases(user scope) error = %v", err)
		}
		if count != 0 {
			t.Fatalf("CountActiveWorkspaceExecutionLeases(user scope) = %d, want 0", count)
		}
	})
}

func seedAdversarialProfile(
	ctx context.Context,
	t *testing.T,
	globalDB *GlobalDB,
	profileID string,
	now time.Time,
) string {
	t.Helper()
	stamp := store.FormatTimestamp(now.UTC())
	if _, err := globalDB.DB().ExecContext(ctx, `INSERT INTO profiles (
		id, name, color, icon, state, created_at
	) VALUES (?, ?, '#336699', 'briefcase', 'active', ?)`, profileID, "profile-"+profileID, stamp); err != nil {
		t.Fatalf("insert profile %q error = %v", profileID, err)
	}
	return profileID
}

func seedAdversarialLoopRun(
	ctx context.Context,
	t *testing.T,
	globalDB *GlobalDB,
	runID string,
	workspaceID string,
	profileID string,
	now time.Time,
) looppkg.Run {
	t.Helper()
	stamp := store.FormatTimestamp(now.UTC())
	if _, err := globalDB.DB().ExecContext(ctx, `INSERT INTO loop_runs (
		id, profile_id, workspace_id, loop_name, definition_digest, status,
		generation, inputs_json, started_at, last_progress_at, created_at
	) VALUES (?, ?, ?, 'adv-loop', 'digest-adv', 'running', 1, '{}', ?, ?, ?)`,
		runID, profileID, workspaceID, stamp, stamp, stamp); err != nil {
		t.Fatalf("insert loop_run %q error = %v", runID, err)
	}
	run, err := globalDB.GetLoopRunByID(ctx, looppkg.RunID(runID))
	if err != nil {
		t.Fatalf("GetLoopRunByID(%q) error = %v", runID, err)
	}
	return run
}

func seedAdversarialWorkerExecutions(
	ctx context.Context,
	t *testing.T,
	globalDB *GlobalDB,
	suffix string,
	workspaceID string,
	profileID string,
	count int,
	now time.Time,
) []execution.Execution {
	t.Helper()
	run := seedAdversarialLoopRun(ctx, t, globalDB, "run-adv-"+suffix, workspaceID, profileID, now)
	execs := make([]execution.Execution, 0, count)
	for idx := range count {
		gen := int64(1)
		itemIdx := int64(idx)
		nodeID := fmt.Sprintf("node-%s-%02d", suffix, idx)
		execID := fmt.Sprintf("exec-adv-%s-%02d", suffix, idx)
		if _, err := globalDB.DB().ExecContext(ctx, `INSERT INTO loop_generations (
			loop_run_id, generation, parent_generation, origin, created_at
		) VALUES (?, 1, 0, 'initial', ?) ON CONFLICT DO NOTHING`,
			run.ID, store.FormatTimestamp(now.UTC())); err != nil {
			t.Fatalf("insert loop_generation error = %v", err)
		}
		if _, err := globalDB.DB().ExecContext(ctx, `INSERT INTO loop_generation_outputs (
			loop_run_id, generation, node_id, item_index, status, execution_id, attempt, epoch
		) VALUES (?, 1, ?, ?, 'enqueued', ?, 1, 0)`,
			run.ID, nodeID, itemIdx, execID); err != nil {
			t.Fatalf("insert loop_generation_outputs error = %v", err)
		}
		meta, err := json.Marshal(map[string]any{
			"generation": 1, "node_id": nodeID, "item_index": idx, "attempt": 1, "epoch": 0,
		})
		if err != nil {
			t.Fatalf("json.Marshal(meta) error = %v", err)
		}
		execRow := execution.Execution{
			ID:          execID,
			ProfileID:   profileID,
			WorkspaceID: workspaceID,
			LoopRunID:   string(run.ID),
			Kind:        execution.KindWorker,
			Generation:  &gen,
			NodeID:      &nodeID,
			ItemIndex:   &itemIdx,
			Attempt:     1,
			CellEpoch:   0,
			Status:      execution.StatusQueued,
			Metadata:    meta,
			QueuedAt:    now.Add(time.Duration(idx) * time.Second),
		}
		seedLoopExecutionForTest(ctx, t, globalDB, &execRow)
		execs = append(execs, execRow)
	}
	return execs
}

func assertExecLeaseRejectsWrongTokens(
	ctx context.Context,
	t *testing.T,
	globalDB *GlobalDB,
	svc *execution.Service,
	claim *execution.Claim,
	now time.Time,
) {
	t.Helper()

	wrongFence := execution.Fence{
		Key:        claim.Lease.Key,
		ClaimToken: "compozy_claim_wrong",
	}
	principal := coordinatorActorContextForTest()
	checks := []struct {
		name string
		run  func() error
	}{
		{
			name: "heartbeat",
			run: func() error {
				_, err := svc.Heartbeat(ctx, wrongFence, execution.Usage{LeaseDuration: time.Minute})
				return err
			},
		},
		{
			name: "release",
			run: func() error {
				_, err := svc.Release(ctx, wrongFence, "wrong-token", principal)
				return err
			},
		},
		{
			name: "complete",
			run: func() error {
				_, err := svc.Complete(ctx, wrongFence, execution.Completion{
					Result: json.RawMessage(`{"ok":false}`),
					At:     now,
				}, principal)
				return err
			},
		},
		{
			name: "fail",
			run: func() error {
				_, err := svc.Fail(ctx, wrongFence, execution.Failure{
					Error: "wrong token should not fail execution",
					At:    now,
				}, principal)
				return err
			},
		},
	}
	for _, check := range checks {
		if err := check.run(); !errors.Is(err, execution.ErrInvalidClaimToken) {
			t.Fatalf("%s wrong-token error = %v, want %v", check.name, err, execution.ErrInvalidClaimToken)
		}
	}
	stored, err := globalDB.GetExecution(ctx, claim.Lease.ExecutionID)
	if err != nil {
		t.Fatalf("GetExecution(after wrong-token attempts) error = %v", err)
	}
	if stored.Status != execution.StatusClaimed || stored.ClaimTokenHash != claim.Lease.ClaimTokenHash {
		t.Fatalf("stored after wrong-token attempts = %#v, want original active lease", stored)
	}
}

func isExpectedExecLeaseRaceError(err error) bool {
	return errors.Is(err, execution.ErrInvalidClaimToken) ||
		errors.Is(err, execution.ErrInvalidStatusTransition) ||
		errors.Is(err, execution.ErrConflict) ||
		errors.Is(err, execution.ErrSettlementInProgress)
}

func assertExecLeaseRaceWinner(
	ctx context.Context,
	t *testing.T,
	globalDB *GlobalDB,
	winner *execTransitionResult,
) {
	t.Helper()

	stored, err := globalDB.GetExecution(ctx, winner.execID)
	if err != nil {
		t.Fatalf("GetExecution(%q) error = %v", winner.execID, err)
	}
	switch winner.name {
	case "release":
		if stored.Status != execution.StatusQueued || stored.SessionID != "" || stored.ClaimTokenHash != "" {
			t.Fatalf("release winner stored execution = %#v, want queued and unowned", stored)
		}
	case "complete":
		if stored.Status != execution.StatusCompleted || len(stored.ResultValue()) == 0 {
			t.Fatalf("complete winner stored execution = %#v, want completed with result", stored)
		}
	case "fail":
		if stored.Status != execution.StatusFailed || stored.Error != "worker failed during race" {
			t.Fatalf("fail winner stored execution = %#v, want failed with race error", stored)
		}
	default:
		t.Fatalf("unexpected race winner %q", winner.name)
	}
}
