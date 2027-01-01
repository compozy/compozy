package globaldb

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

type failingLoopFinalizer struct{ err error }

func (f failingLoopFinalizer) WriteGenerationSnapshot(
	context.Context,
	looppkg.Tx,
	looppkg.GenerationSnapshot,
) error {
	return f.err
}

func TestGlobalDBApplyLoopCoordinatorPlanAtomicityAndFencing(t *testing.T) {
	t.Parallel()

	t.Run("Should rollback coordinator settlement and cells when finalizer fails", func(t *testing.T) {
		t.Parallel()

		globalDB := openLoopTestGlobalDB(t)
		ctx := testutil.Context(t)
		now := time.Date(2026, time.August, 2, 15, 5, 0, 0, time.UTC)
		loopRun, err := globalDB.CreateLoopRunForStart(
			ctx,
			testLoopRun("looprun-coord-rollback", now, looppkg.StatusRunning),
			dsl.ConcurrencyAllow,
		)
		if err != nil {
			t.Fatalf("CreateLoopRunForStart() error = %v", err)
		}
		claim, coordExec := claimCoordinatorExecutionForTest(ctx, t, globalDB, loopRun.ID, now)
		finalizerErr := errors.New("injected finalizer rollback")
		_, err = globalDB.ApplyLoopCoordinatorPlan(ctx, &looppkg.CoordinatorPlanMutation{
			Fence: claimFenceForTest(claim),
			Actor: coordinatorActorContextForTest(),
			At:    now.Add(time.Second),
			Plan: looppkg.CoordinatorCompletionPlan{
				NodeCells: []looppkg.CoordinatorCellSpec{{
					CellID:     "cell-rollback-1",
					Generation: 1,
					NodeID:     "work",
					ItemIndex:  0,
					Label:      "Work",
					Metadata:   json.RawMessage(`{"node_id":"work"}`),
				}},
				Snapshot: looppkg.GenerationSnapshot{
					LoopRunID:  string(loopRun.ID),
					Generation: 1,
					Payload:    looppkg.GenerationSnapshotPayload{},
				},
			},
		}, failingLoopFinalizer{err: finalizerErr})
		if !errors.Is(err, finalizerErr) {
			t.Fatalf("ApplyLoopCoordinatorPlan() error = %v, want %v", err, finalizerErr)
		}

		storedExec, err := globalDB.GetExecution(ctx, coordExec.ID)
		if err != nil {
			t.Fatalf("GetExecution() error = %v", err)
		}
		if storedExec.Status != execution.StatusClaimed {
			t.Fatalf("coordinator status after rollback = %q, want claimed", storedExec.Status)
		}
		var cellCount int
		if err := globalDB.DB().QueryRowContext(
			ctx, `SELECT COUNT(1) FROM loop_cell_state WHERE loop_run_id = ?`, loopRun.ID,
		).Scan(&cellCount); err != nil {
			t.Fatalf("count loop_cell_state error = %v", err)
		}
		if cellCount != 0 {
			t.Fatalf("loop_cell_state count after rollback = %d, want 0", cellCount)
		}
		storedLoop, err := globalDB.GetLoopRunByID(ctx, loopRun.ID)
		if err != nil {
			t.Fatalf("GetLoopRunByID() error = %v", err)
		}
		if storedLoop.Status != looppkg.StatusRunning {
			t.Fatalf("loop status after rollback = %q, want running", storedLoop.Status)
		}
	})

	t.Run("Should leave generation intent state untouched for a stale claim token", func(t *testing.T) {
		t.Parallel()

		globalDB := openLoopTestGlobalDB(t)
		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 4, 15, 5, 0, 0, time.UTC)
		loopRun, err := globalDB.CreateLoopRunForStart(
			ctx,
			testLoopRun("looprun-coord-stale-token", now, looppkg.StatusRunning),
			dsl.ConcurrencyAllow,
		)
		if err != nil {
			t.Fatalf("CreateLoopRunForStart() error = %v", err)
		}
		claim, _ := claimCoordinatorExecutionForTest(ctx, t, globalDB, loopRun.ID, now)
		staleFence := execution.Fence{Key: claim.Lease.Key, ClaimToken: "compozy_claim_stale_token"}
		_, err = globalDB.ApplyLoopCoordinatorPlan(ctx, &looppkg.CoordinatorPlanMutation{
			Fence: staleFence,
			Actor: coordinatorActorContextForTest(),
			At:    now.Add(time.Second),
			Plan: looppkg.CoordinatorCompletionPlan{
				Snapshot: looppkg.GenerationSnapshot{
					LoopRunID:  string(loopRun.ID),
					Generation: 1,
					Payload: looppkg.GenerationSnapshotPayload{
						Outputs: []looppkg.GenerationOutput{{
							Generation: 1, NodeID: "work", ItemIndex: 0, Status: "pending",
						}},
					},
				},
			},
		}, looppkg.NewStoreFinalizer())
		if !errors.Is(err, execution.ErrInvalidClaimToken) {
			t.Fatalf("ApplyLoopCoordinatorPlan(stale token) error = %v, want %v", err, execution.ErrInvalidClaimToken)
		}
		outputs, err := globalDB.ListGenerationOutputs(ctx, loopRun.WorkspaceID, loopRun.ID, 1)
		if err != nil {
			t.Fatalf("ListGenerationOutputs() error = %v", err)
		}
		if len(outputs) != 0 {
			t.Fatalf("generation outputs after stale token = %#v, want empty", outputs)
		}
	})

	t.Run("Should keep node outputs pending when pause boundary skips worker reservation", func(t *testing.T) {
		t.Parallel()

		globalDB := openLoopTestGlobalDB(t)
		ctx := testutil.Context(t)
		now := time.Date(2026, time.August, 2, 16, 0, 0, 0, time.UTC)
		loopRun, err := globalDB.CreateLoopRunForStart(
			ctx,
			testLoopRun("looprun-pause-skip-reserve", now, looppkg.StatusRunning),
			dsl.ConcurrencyAllow,
		)
		if err != nil {
			t.Fatalf("CreateLoopRunForStart() error = %v", err)
		}
		if err := globalDB.SetLoopRunPauseRequested(
			ctx, loopRun.WorkspaceID, loopRun.ID, true, operatorActorContextForTest("op-pause"),
		); err != nil {
			t.Fatalf("SetLoopRunPauseRequested() error = %v", err)
		}
		claim, _ := claimCoordinatorExecutionForTest(ctx, t, globalDB, loopRun.ID, now.Add(time.Second))
		gen := 1
		itemIdx := 0
		result, err := globalDB.ApplyLoopCoordinatorPlan(ctx, &looppkg.CoordinatorPlanMutation{
			Fence: claimFenceForTest(claim),
			Actor: coordinatorActorContextForTest(),
			At:    now.Add(2 * time.Second),
			Plan: looppkg.CoordinatorCompletionPlan{
				NodeExecutions: []looppkg.CoordinatorEnqueueSpec{{
					ExecutionID: "exec-should-not-enqueue",
					Kind:        execution.KindWorker,
					LoopRunID:   string(loopRun.ID),
					Generation:  &gen,
					NodeID:      "work",
					ItemIndex:   &itemIdx,
					Attempt:     1,
				}},
				Snapshot: looppkg.GenerationSnapshot{
					LoopRunID:  string(loopRun.ID),
					Generation: 1,
					Payload: looppkg.GenerationSnapshotPayload{
						Outputs: []looppkg.GenerationOutput{{
							Generation: 1, NodeID: "work", ItemIndex: 0, Status: "pending",
						}},
					},
				},
			},
		}, looppkg.NewStoreFinalizer())
		if err != nil {
			t.Fatalf("ApplyLoopCoordinatorPlan(pause boundary) error = %v", err)
		}
		if got := coordinatorResultStatus(t, &result); got != string(looppkg.StatusPaused) {
			t.Fatalf("coordinator result status = %q, want paused", got)
		}
		if _, err := globalDB.GetExecution(ctx, "exec-should-not-enqueue"); !errors.Is(err, execution.ErrNotFound) {
			t.Fatalf("GetExecution(skipped worker) error = %v, want ErrNotFound", err)
		}
	})

	t.Run("Should keep a gate verdict when a worker settles during the gate", func(t *testing.T) {
		t.Parallel()

		const workerID = "exec-settled-during-gate"
		cases := []struct {
			name           string
			controlPending bool
			// requeued moves the cell to a newer epoch, so the plan holds a real conflict.
			requeued   bool
			wantWorker string
			wantErr    error
		}{
			{name: "Should keep a succeeded worker", wantWorker: "succeeded"},
			{
				name:           "Should keep a Goal that waits for its control decision",
				controlPending: true,
				wantWorker:     looppkg.GenerationOutputStatusControlPending,
			},
			{
				name:       "Should refuse the plan after an operator moved the cell",
				requeued:   true,
				wantWorker: "pending",
				wantErr:    looppkg.ErrStaleGenerationOutput,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				globalDB := openLoopTestGlobalDB(t)
				ctx := testutil.Context(t)
				now := time.Date(2026, time.August, 3, 10, 0, 0, 0, time.UTC)
				loopRun, err := globalDB.CreateLoopRunForStart(
					ctx, testLoopRun("looprun-settle-during-gate", now, looppkg.StatusRunning), dsl.ConcurrencyAllow,
				)
				if err != nil {
					t.Fatalf("CreateLoopRunForStart() error = %v", err)
				}
				if _, err := globalDB.DB().ExecContext(ctx, `INSERT INTO loop_generations (
					loop_run_id, generation, parent_generation, origin, created_at
				) VALUES (?, 1, 0, 'initial', ?) ON CONFLICT DO NOTHING`,
					loopRun.ID, store.FormatTimestamp(now)); err != nil {
					t.Fatalf("insert generation error = %v", err)
				}
				if _, err := globalDB.DB().ExecContext(ctx, `INSERT INTO loop_generation_outputs (
					loop_run_id, generation, node_id, item_index, status, execution_id, attempt, epoch
				) VALUES (?, 1, 'work', 0, 'running', ?, 1, 1), (?, 1, 'check', 0, 'pending', NULL, 1, 0)`,
					loopRun.ID, workerID, loopRun.ID); err != nil {
					t.Fatalf("insert generation outputs error = %v", err)
				}
				generation, itemIndex, nodeID := int64(1), int64(0), "work"
				seedLoopExecutionForTest(ctx, t, globalDB, &execution.Execution{
					ID: workerID, ProfileID: loopRun.ProfileID, WorkspaceID: string(loopRun.WorkspaceID),
					LoopRunID: string(loopRun.ID), Kind: execution.KindWorker,
					Generation: &generation, NodeID: &nodeID, ItemIndex: &itemIndex, Attempt: 1, CellEpoch: 1,
					Status: execution.StatusQueued, QueuedAt: now,
				})
				coordinator, _ := claimCoordinatorExecutionForTest(ctx, t, globalDB, loopRun.ID, now)

				// The gate runs now. The worker settles its cell before the coordinator commits.
				settledAt := now.Add(time.Second)
				if tc.requeued {
					if _, err := globalDB.DB().ExecContext(ctx, `UPDATE loop_generation_outputs
						SET status = 'pending', execution_id = NULL, epoch = 2
						WHERE loop_run_id = ? AND node_id = 'work'`, loopRun.ID); err != nil {
						t.Fatalf("requeue worker cell error = %v", err)
					}
				} else {
					worker, _ := claimExactLoopExecutionForTest(ctx, t, globalDB, loopRun, workerID, now)
					svc := newExecutionServiceForTest(t, globalDB, func() time.Time { return settledAt })
					workerResult := json.RawMessage(`{"ok":true}`)
					if tc.controlPending {
						workerResult = json.RawMessage(
							`{"kind":"` + looppkg.CoordinatorControlKindLoopAction + `","payload":{"ok":true}}`,
						)
					}
					if _, err := svc.Complete(ctx, claimFenceForTest(worker), execution.Completion{
						Result: workerResult, ControlPending: tc.controlPending, At: settledAt,
					}, coordinatorActorContextForTest()); err != nil {
						t.Fatalf("Complete(worker) error = %v", err)
					}
					if err := globalDB.AdvanceLoopRunProgress(ctx, string(loopRun.ID), settledAt); err != nil {
						t.Fatalf("AdvanceLoopRunProgress() error = %v", err)
					}
				}

				result, err := globalDB.ApplyLoopCoordinatorPlan(ctx, &looppkg.CoordinatorPlanMutation{
					Fence: claimFenceForTest(coordinator),
					Actor: coordinatorActorContextForTest(),
					At:    now.Add(2 * time.Second),
					Plan: looppkg.CoordinatorCompletionPlan{
						GenerationInFlight: true,
						Yield:              true,
						Snapshot: looppkg.GenerationSnapshot{
							LoopRunID:  string(loopRun.ID),
							Generation: 1,
							Payload: looppkg.GenerationSnapshotPayload{Outputs: []looppkg.GenerationOutput{
								{
									Generation: 1,
									NodeID:     "check",
									Status:     "succeeded",
									OutputRef:  `{"outcome":"approved"}`,
								},
								{Generation: 1, NodeID: "work", Status: "running", ExecutionID: workerID, Epoch: 1},
							}},
						},
					},
				}, looppkg.NewStoreFinalizer())
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("ApplyLoopCoordinatorPlan() error = %v, want %v", err, tc.wantErr)
				}

				outputs, err := globalDB.ListGenerationOutputs(ctx, loopRun.WorkspaceID, loopRun.ID, 1)
				if err != nil {
					t.Fatalf("ListGenerationOutputs() error = %v", err)
				}
				statuses := make(map[string]string, len(outputs))
				for i := range outputs {
					statuses[outputs[i].NodeID] = outputs[i].Status
				}
				wantGate := "succeeded"
				if tc.wantErr != nil {
					wantGate = "pending"
				}
				if statuses["work"] != tc.wantWorker || statuses["check"] != wantGate {
					t.Fatalf("cell statuses = %v, want work %s and check %s", statuses, tc.wantWorker, wantGate)
				}
				if tc.wantErr != nil {
					return
				}
				if len(result.EnqueuedExecutions) != 1 ||
					result.EnqueuedExecutions[0].Kind != execution.KindCoordinator {
					t.Fatalf("enqueued = %#v, want one coordinator for the settled worker", result.EnqueuedExecutions)
				}
			})
		}
	})

	t.Run("Should count the judge tokens of a coordinator in its run", func(t *testing.T) {
		t.Parallel()

		const judgeTokens = 120
		cases := []struct {
			name       string
			budget     int
			failed     bool
			wantStatus looppkg.Status
		}{
			{name: "Should continue below the token budget", budget: 121, wantStatus: looppkg.StatusRunning},
			{name: "Should stop at the token budget", budget: 120, wantStatus: looppkg.StatusExhausted},
			{name: "Should count a failed coordinator", failed: true, wantStatus: looppkg.StatusFailed},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				globalDB := openLoopTestGlobalDB(t)
				ctx := testutil.Context(t)
				now := time.Date(2026, time.August, 3, 11, 0, 0, 0, time.UTC)
				run := testLoopRun("looprun-judge-tokens", now, looppkg.StatusRunning)
				run.BudgetTokens = tc.budget
				loopRun, err := globalDB.CreateLoopRunForStart(ctx, run, dsl.ConcurrencyAllow)
				if err != nil {
					t.Fatalf("CreateLoopRunForStart() error = %v", err)
				}
				claim, coordinator := claimCoordinatorExecutionForTest(ctx, t, globalDB, loopRun.ID, now)
				settledAt := now.Add(time.Second)
				if tc.failed {
					failure := execution.SafeCoordinatorFailure(errors.New("plan was refused"))
					failure.TokensUsed, failure.At = judgeTokens, settledAt
					svc := newExecutionServiceForTest(t, globalDB, func() time.Time { return settledAt })
					if _, err := svc.Fail(
						ctx, claimFenceForTest(claim), failure, coordinatorActorContextForTest(),
					); err != nil {
						t.Fatalf("Fail(coordinator) error = %v", err)
					}
				} else if _, err := globalDB.ApplyLoopCoordinatorPlan(ctx, &looppkg.CoordinatorPlanMutation{
					Fence: claimFenceForTest(claim), Actor: coordinatorActorContextForTest(), At: settledAt,
					TokensUsed: judgeTokens,
					Plan: looppkg.CoordinatorCompletionPlan{Snapshot: looppkg.GenerationSnapshot{
						LoopRunID: string(loopRun.ID), Generation: 1, Payload: looppkg.GenerationSnapshotPayload{},
					}},
				}, looppkg.NewStoreFinalizer()); err != nil {
					t.Fatalf("ApplyLoopCoordinatorPlan() error = %v", err)
				}

				var status string
				var runTokens, executionTokens int64
				if err := globalDB.DB().QueryRowContext(ctx, `SELECT lr.status, lr.tokens_used, le.tokens_used
					FROM loop_runs lr JOIN loop_executions le ON le.loop_run_id = lr.id
					WHERE lr.id = ? AND le.id = ?`, loopRun.ID, coordinator.ID,
				).Scan(&status, &runTokens, &executionTokens); err != nil {
					t.Fatalf("read settled tokens error = %v", err)
				}
				if status != string(tc.wantStatus) || runTokens != judgeTokens || executionTokens != judgeTokens {
					t.Fatalf("run = %s with %d tokens, coordinator = %d tokens; want %s with %d and %d",
						status, runTokens, executionTokens, tc.wantStatus, judgeTokens, judgeTokens)
				}
			})
		}
	})

	t.Run("Should commit retry attempt and schedule event atomically", func(t *testing.T) {
		t.Parallel()

		globalDB := openLoopTestGlobalDB(t)
		ctx := testutil.Context(t)
		now := time.Date(2026, time.August, 2, 23, 30, 0, 0, time.UTC)
		loopRun, err := globalDB.CreateLoopRunForStart(
			ctx,
			testLoopRun("looprun-retry-atomic", now, looppkg.StatusRunning),
			dsl.ConcurrencyAllow,
		)
		if err != nil {
			t.Fatalf("CreateLoopRunForStart() error = %v", err)
		}
		claim, _ := claimCoordinatorExecutionForTest(ctx, t, globalDB, loopRun.ID, now.Add(time.Millisecond))
		endedAt := now.Add(2 * time.Millisecond)
		nextAttemptAt := now.Add(time.Second)
		firstScheduledAt := now.Add(-time.Second)
		retryScheduledEvent := looppkg.GenerationLifecycleEventIntent{
			Kind:          looppkg.GenerationLifecycleEventNodeRetryScheduled,
			NodeID:        "work",
			ItemIndex:     0,
			Attempt:       1,
			IssuedEpoch:   1,
			NextAttemptAt: &nextAttemptAt,
			FailureClass:  looppkg.FailureTransport,
		}
		_, err = globalDB.ApplyLoopCoordinatorPlan(ctx, &looppkg.CoordinatorPlanMutation{
			Fence: claimFenceForTest(claim),
			Actor: coordinatorActorContextForTest(),
			At:    endedAt,
			Plan: looppkg.CoordinatorCompletionPlan{
				Yield: true,
				Snapshot: looppkg.GenerationSnapshot{
					LoopRunID:  string(loopRun.ID),
					Generation: 1,
					Payload: looppkg.GenerationSnapshotPayload{
						Outputs: []looppkg.GenerationOutput{{
							Generation:       1,
							NodeID:           "work",
							ItemIndex:        0,
							Status:           "retrying",
							Attempt:          1,
							NextAttemptAt:    &nextAttemptAt,
							FirstScheduledAt: &firstScheduledAt,
							Epoch:            1,
						}},
						Attempts: []looppkg.NodeAttempt{{
							Generation:    1,
							NodeID:        "work",
							ItemIndex:     0,
							Attempt:       1,
							FailureClass:  new(looppkg.FailureTransport),
							FailureCode:   "transport_timeout",
							Cause:         "timed out",
							Disposition:   looppkg.AttemptRetried,
							StartedAt:     firstScheduledAt,
							EndedAt:       &endedAt,
							NextAttemptAt: &nextAttemptAt,
						}},
						Events: []looppkg.GenerationLifecycleEventIntent{retryScheduledEvent},
					},
				},
			},
		}, looppkg.NewStoreFinalizer())
		if err != nil {
			t.Fatalf("ApplyLoopCoordinatorPlan(retry) error = %v", err)
		}
		attempts, err := globalDB.ListNodeAttempts(ctx, loopRun.WorkspaceID, loopRun.ID)
		if err != nil {
			t.Fatalf("ListNodeAttempts() error = %v", err)
		}
		if len(attempts) != 1 || attempts[0].Disposition != looppkg.AttemptRetried {
			t.Fatalf("attempts = %#v, want 1 retried attempt", attempts)
		}
		events, err := globalDB.ListLoopRunEvents(ctx, looppkg.RunEventQuery{
			ReadScope:   store.ReadScope{AllProfiles: true},
			WorkspaceID: loopRun.WorkspaceID,
			RunID:       loopRun.ID,
			AfterSeq:    0,
			Limit:       50,
		})
		if err != nil {
			t.Fatalf("ListLoopRunEvents() error = %v", err)
		}
		payload := loopEventPayloadForKind(t, events, loopRunEventNodeRetryScheduled)
		if payload[loopRunEventPayloadKeyNodeID] != "work" {
			t.Fatalf("retry scheduled payload = %#v, want node_id=work", payload)
		}
	})
}

func TestGlobalDBLoopExecutionInvariantsAndLateArrivals(t *testing.T) {
	t.Parallel()

	t.Run("Should count control-pending tokens without marking node succeeded", func(t *testing.T) {
		t.Parallel()

		globalDB := openLoopTestGlobalDB(t)
		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 10, 17, 0, 0, 0, time.UTC)
		loopRun, err := globalDB.CreateLoopRunForStart(
			ctx,
			testLoopRun("looprun-control-pending", now, looppkg.StatusRunning),
			dsl.ConcurrencyAllow,
		)
		if err != nil {
			t.Fatalf("CreateLoopRunForStart() error = %v", err)
		}
		execID := "exec-control-pending"
		nodeID := "converge"
		gen := int64(1)
		itemIdx := int64(0)
		if _, err := globalDB.DB().ExecContext(ctx, `INSERT INTO loop_generations (
			loop_run_id, generation, parent_generation, origin, created_at
		) VALUES (?, 1, 0, 'initial', ?) ON CONFLICT DO NOTHING`,
			loopRun.ID, store.FormatTimestamp(now)); err != nil {
			t.Fatalf("insert generation error = %v", err)
		}
		if _, err := globalDB.DB().ExecContext(ctx, `INSERT INTO loop_generation_outputs (
			loop_run_id, generation, node_id, item_index, status, execution_id, attempt, epoch
		) VALUES (?, 1, ?, 0, 'running', ?, 1, 2)`, loopRun.ID, nodeID, execID); err != nil {
			t.Fatalf("insert generation output error = %v", err)
		}
		meta, _ := json.Marshal(map[string]any{
			"generation": 1, "node_id": nodeID, "item_index": 0, "attempt": 1, "epoch": 2,
		})
		seedLoopExecutionForTest(ctx, t, globalDB, &execution.Execution{
			ID: execID, ProfileID: loopRun.ProfileID, WorkspaceID: string(loopRun.WorkspaceID),
			LoopRunID: string(loopRun.ID), Kind: execution.KindWorker,
			Generation: &gen, NodeID: &nodeID, ItemIndex: &itemIdx, Attempt: 1, CellEpoch: 2,
			Status: execution.StatusQueued, Metadata: meta, QueuedAt: now,
		})
		claim, _ := claimExactLoopExecutionForTest(ctx, t, globalDB, loopRun, execID, now)
		svc := newExecutionServiceForTest(t, globalDB, func() time.Time { return now.Add(time.Second) })
		if _, err := svc.Complete(ctx, claimFenceForTest(claim), execution.Completion{
			Result:         json.RawMessage(`{"kind":"goal_checkpoint","payload":{"control":"pending"}}`),
			ControlPending: true,
			TokensUsed:     321,
			At:             now.Add(time.Second),
		}, coordinatorActorContextForTest()); err != nil {
			t.Fatalf("Complete(control_pending) error = %v", err)
		}
		var outputStatus string
		if err := globalDB.DB().QueryRowContext(
			ctx,
			`SELECT status FROM loop_generation_outputs WHERE loop_run_id = ? AND generation = 1 AND node_id = ?`,
			loopRun.ID, nodeID,
		).Scan(&outputStatus); err != nil {
			t.Fatalf("query generation output error = %v", err)
		}
		if outputStatus != looppkg.GenerationOutputStatusControlPending {
			t.Fatalf(
				"generation output status = %q, want %q (not succeeded on control_pending)",
				outputStatus,
				looppkg.GenerationOutputStatusControlPending,
			)
		}
		updatedLoop, err := globalDB.GetLoopRunByID(ctx, loopRun.ID)
		if err != nil {
			t.Fatalf("GetLoopRunByID() error = %v", err)
		}
		if updatedLoop.TokensUsed != 321 {
			t.Fatalf("loop TokensUsed = %d, want 321", updatedLoop.TokensUsed)
		}
	})

	t.Run(
		"Should keep late large results bounded without mutating newer cell while counting tokens",
		func(t *testing.T) {
			t.Parallel()

			globalDB := openLoopTestGlobalDB(t)
			ctx := testutil.Context(t)
			now := time.Date(2026, 7, 11, 17, 0, 0, 0, time.UTC)
			loopRun, err := globalDB.CreateLoopRunForStart(
				ctx,
				testLoopRun("looprun-late-large", now, looppkg.StatusRunning),
				dsl.ConcurrencyAllow,
			)
			if err != nil {
				t.Fatalf("CreateLoopRunForStart() error = %v", err)
			}
			lateID := "exec-late-epoch-1"
			newerID := "exec-newer-epoch-2"
			nodeID := "work"
			gen := int64(1)
			itemIdx := int64(0)
			if _, err := globalDB.DB().ExecContext(ctx, `INSERT INTO loop_generations (
			loop_run_id, generation, parent_generation, origin, created_at
		) VALUES (?, 1, 0, 'initial', ?) ON CONFLICT DO NOTHING`,
				loopRun.ID, store.FormatTimestamp(now)); err != nil {
				t.Fatalf("insert generation error = %v", err)
			}
			// Cell has already advanced to epoch=2 with newerID.
			if _, err := globalDB.DB().ExecContext(ctx, `INSERT INTO loop_generation_outputs (
			loop_run_id, generation, node_id, item_index, status, execution_id, attempt, epoch
		) VALUES (?, 1, ?, 0, 'running', ?, 2, 2)`, loopRun.ID, nodeID, newerID); err != nil {
				t.Fatalf("insert generation output error = %v", err)
			}
			meta, _ := json.Marshal(map[string]any{
				"generation": 1, "node_id": nodeID, "item_index": 0, "attempt": 1, "epoch": 1,
			})
			seedLoopExecutionForTest(ctx, t, globalDB, &execution.Execution{
				ID: lateID, ProfileID: loopRun.ProfileID, WorkspaceID: string(loopRun.WorkspaceID),
				LoopRunID: string(loopRun.ID), Kind: execution.KindWorker,
				Generation: &gen, NodeID: &nodeID, ItemIndex: &itemIdx, Attempt: 1, CellEpoch: 1,
				Status: execution.StatusQueued, Metadata: meta, QueuedAt: now,
			})
			claim, _ := claimExactLoopExecutionForTest(ctx, t, globalDB, loopRun, lateID, now)
			largeText := strings.Repeat("é", 4000)
			largePayload, _ := json.Marshal(map[string]string{"text": largeText})
			svc := newExecutionServiceForTest(t, globalDB, func() time.Time { return now.Add(time.Second) })
			if _, err := svc.Complete(ctx, claimFenceForTest(claim), execution.Completion{
				Result:     largePayload,
				TokensUsed: 777,
				At:         now.Add(time.Second),
			}, coordinatorActorContextForTest()); err != nil {
				t.Fatalf("Complete(late large result) error = %v", err)
			}

			// Newer cell stays untouched.
			var status, currentExecID string
			var epoch int64
			if err := globalDB.DB().QueryRowContext(
				ctx,
				`SELECT status, execution_id, epoch FROM loop_generation_outputs
			 WHERE loop_run_id = ? AND generation = 1 AND node_id = ? AND item_index = 0`,
				loopRun.ID, nodeID,
			).Scan(&status, &currentExecID, &epoch); err != nil {
				t.Fatalf("query cell error = %v", err)
			}
			if status != "running" || currentExecID != newerID || epoch != 2 {
				t.Fatalf(
					"cell mutated by late arrival: (%q, %q, %d), want (running, %q, 2)",
					status,
					currentExecID,
					epoch,
					newerID,
				)
			}
			// Late tokens STILL count.
			updatedLoop, err := globalDB.GetLoopRunByID(ctx, loopRun.ID)
			if err != nil {
				t.Fatalf("GetLoopRunByID() error = %v", err)
			}
			if updatedLoop.TokensUsed != 777 {
				t.Fatalf("loop TokensUsed = %d, want 777 from late arrival", updatedLoop.TokensUsed)
			}
			// UTF-8 edge paging works cleanly on original execution result.
			page, err := globalDB.ReadLoopExecutionResult(ctx, claim.Lease.Key, 0, 25)
			if err != nil {
				t.Fatalf("ReadLoopExecutionResult() error = %v", err)
			}
			if page.TotalBytes != int64(len(largePayload)) || page.EOF || page.DataBase64 == "" {
				t.Fatalf("ReadLoopExecutionResult() = %+v, want paged partial UTF-8 slice", page)
			}
			// Offset at TotalBytes returns EOF with empty data (UT-019).
			eofPage, err := globalDB.ReadLoopExecutionResult(ctx, claim.Lease.Key, page.TotalBytes, 64)
			if err != nil {
				t.Fatalf("ReadLoopExecutionResult(at EOF) error = %v", err)
			}
			if !eofPage.EOF || eofPage.DataBase64 != "" {
				t.Fatalf("ReadLoopExecutionResult(at EOF) = %+v, want eof=true empty data", eofPage)
			}
		})

	t.Run("Should keep watching Loops claimable for coordinators while workers stay parked", func(t *testing.T) {
		t.Parallel()

		globalDB := openLoopTestGlobalDB(t)
		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 12, 10, 0, 0, 0, time.UTC)
		ws := registerWorkspaceForGlobalTests(t, globalDB, "watching-claim", t.TempDir())
		run := seedAdversarialLoopRun(ctx, t, globalDB, "looprun-watching-claim", ws, store.DefaultProfileID, now)
		if _, err := globalDB.DB().ExecContext(
			ctx, `UPDATE loop_runs SET status = 'watching' WHERE id = ?`, run.ID,
		); err != nil {
			t.Fatalf("set watching error = %v", err)
		}
		coord := execution.Execution{
			ID: "exec-watch-coord", ProfileID: store.DefaultProfileID, WorkspaceID: ws,
			LoopRunID: string(run.ID), Kind: execution.KindCoordinator, Status: execution.StatusQueued, QueuedAt: now,
		}
		gen := int64(1)
		itemIdx := int64(0)
		nodeID := "work"
		worker := execution.Execution{
			ID: "exec-watch-worker", ProfileID: store.DefaultProfileID, WorkspaceID: ws,
			LoopRunID: string(run.ID), Kind: execution.KindWorker,
			Generation: &gen, NodeID: &nodeID, ItemIndex: &itemIdx, Attempt: 1, CellEpoch: 0,
			Status: execution.StatusQueued, QueuedAt: now,
		}
		seedLoopExecutionForTest(ctx, t, globalDB, &coord)
		seedLoopExecutionForTest(ctx, t, globalDB, &worker)

		nextCoord, err := globalDB.NextQueuedLoopCoordinator(ctx, execution.Scope{
			ReadScope:   actor.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: ws,
		})
		if err != nil {
			t.Fatalf("NextQueuedLoopCoordinator(watching) error = %v", err)
		}
		if nextCoord.ExecutionID != coord.ID {
			t.Fatalf("NextQueuedLoopCoordinator() = %q, want %q", nextCoord.ExecutionID, coord.ID)
		}
		svc := newExecutionServiceForTest(t, globalDB, func() time.Time { return now })
		if _, err := svc.Claim(ctx, execution.ClaimRequest{
			Key: worker.Key(), CellEpoch: 0, LeaseDuration: time.Minute, At: now,
		}, coordinatorActorContextForTest()); !errors.Is(err, execution.ErrNoClaimableExecution) {
			t.Fatalf("Claim(worker on watching Loop) error = %v, want ErrNoClaimableExecution", err)
		}
		if _, err := svc.Claim(ctx, execution.ClaimRequest{
			Key: coord.Key(), LeaseDuration: time.Minute, At: now,
		}, coordinatorActorContextForTest()); err != nil {
			t.Fatalf("Claim(coordinator on watching Loop) error = %v", err)
		}
	})

	t.Run("Should isolate a failed coordinator reservation and preserve the other profile", func(t *testing.T) {
		t.Parallel()
		db := openLoopTestGlobalDB(t)
		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 13, 10, 0, 0, 0, time.UTC)
		ws := registerWorkspaceForGlobalTests(t, db, "restore-profile", t.TempDir())
		owner := seedAdversarialProfile(ctx, t, db, "01ARZ3NDEKTSV4RRFFQ69G5FAW", now)
		for _, id := range []string{"bad", "healthy"} {
			seedAdversarialLoopRun(ctx, t, db, id, ws, owner, now)
		}
		seedAdversarialLoopRun(ctx, t, db, "other", ws, store.DefaultProfileID, now)
		var notifications []string
		db.SetLoopReservationCommitSignal(func(_ context.Context, exec *execution.Execution) {
			notifications = append(notifications, exec.LoopRunID)
		})
		if _, err := db.DB().ExecContext(ctx, `
			CREATE TRIGGER refuse_one_loop BEFORE INSERT ON loop_executions
			WHEN NEW.loop_run_id = 'bad' BEGIN SELECT RAISE(ABORT, 'bad run'); END`); err != nil {
			t.Fatal(err)
		}
		if err := db.ResumeProfileLoops(ctx, owner); err != nil {
			t.Fatal(err)
		}
		for id, want := range map[string]int{"healthy": 1, "bad": 0, "other": 0} {
			runs, err := db.ListLoopRunExecutions(ctx, id)
			if err != nil || len(runs) != want {
				t.Fatalf("executions for %q = %v, %v, want %d", id, runs, err, want)
			}
		}
		created, err := db.ReconcileLoopCoordinatorsOnBoot(ctx, coordinatorActorContextForTest().Origin, now)
		if err != nil || len(created) != 1 || created[0].LoopRunID != "other" {
			t.Fatalf("boot recovery = %v, %v, want only the other profile", created, err)
		}
		again, err := db.ReconcileLoopCoordinatorsOnBoot(ctx, coordinatorActorContextForTest().Origin, now)
		if err != nil || len(again) != 0 {
			t.Fatalf("repeated boot recovery = %v, %v, want no new reservations", again, err)
		}
		if len(notifications) != 2 || notifications[0] != "healthy" || notifications[1] != "other" {
			t.Fatalf("commit notifications = %v, want one per committed execution", notifications)
		}
	})

	t.Run("Should freeze queued claims when profile is archived and unfreeze when active", func(t *testing.T) {
		t.Parallel()

		globalDB := openLoopTestGlobalDB(t)
		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 13, 10, 0, 0, 0, time.UTC)
		ws := registerWorkspaceForGlobalTests(t, globalDB, "profile-freeze", t.TempDir())
		profileID := seedAdversarialProfile(ctx, t, globalDB, "01ARZ3NDEKTSV4RRFFQ69G5FAW", now)
		worker := seedAdversarialWorkerExecutions(ctx, t, globalDB, "prof-freeze", ws, profileID, 1, now)[0]
		svc := newExecutionServiceForTest(t, globalDB, func() time.Time { return now })

		if _, err := globalDB.DB().ExecContext(
			ctx, `UPDATE profiles SET state = 'archived', archived_at = ? WHERE id = ?`,
			store.FormatTimestamp(now.UTC()), profileID,
		); err != nil {
			t.Fatalf("archive profile error = %v", err)
		}
		if _, err := svc.Claim(ctx, execution.ClaimRequest{
			Key: worker.Key(), CellEpoch: worker.CellEpoch, LeaseDuration: time.Minute, At: now,
		}, coordinatorActorContextForTest()); !errors.Is(err, execution.ErrNoClaimableExecution) {
			t.Fatalf("Claim(archived profile) error = %v, want ErrNoClaimableExecution", err)
		}
		// The database refuses new executions for an archived profile, and an error here stops the daemon start.
		reconcile := func() []execution.Execution {
			t.Helper()
			enqueued, err := globalDB.ReconcileLoopCoordinatorsOnBoot(
				ctx, coordinatorActorContextForTest().Origin, now,
			)
			if err != nil {
				t.Fatalf("ReconcileLoopCoordinatorsOnBoot() error = %v", err)
			}
			return enqueued
		}
		if enqueued := reconcile(); len(enqueued) != 0 {
			t.Fatalf("boot reconcile of an archived profile = %#v, want its run to stay frozen", enqueued)
		}
		if _, err := globalDB.DB().ExecContext(
			ctx, `UPDATE profiles SET state = 'active', archived_at = NULL WHERE id = ?`, profileID,
		); err != nil {
			t.Fatalf("unarchive profile error = %v", err)
		}
		if _, err := svc.Claim(ctx, execution.ClaimRequest{
			Key: worker.Key(), CellEpoch: worker.CellEpoch, LeaseDuration: time.Minute, At: now,
		}, coordinatorActorContextForTest()); err != nil {
			t.Fatalf("Claim(reactivated profile) error = %v", err)
		}
		if enqueued := reconcile(); len(enqueued) != 1 || enqueued[0].LoopRunID != worker.LoopRunID {
			t.Fatalf("boot reconcile of the reactivated profile = %#v, want one coordinator", enqueued)
		}
	})

	t.Run("Should defer an expired lease only for the paused boot", func(t *testing.T) {
		t.Parallel()
		globalDB := openLoopTestGlobalDB(t)
		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 14, 10, 0, 0, 0, time.UTC)
		ws := registerWorkspaceForGlobalTests(t, globalDB, "deferred", t.TempDir())
		worker := seedAdversarialWorkerExecutions(ctx, t, globalDB, "deferred", ws, store.DefaultProfileID, 1, now)[0]
		clock := func() time.Time { return now }
		svc := newExecutionServiceForTest(t, globalDB, clock)
		actor := coordinatorActorContextForTest()
		_, err := svc.Claim(ctx, execution.ClaimRequest{
			Key: worker.Key(), CellEpoch: worker.CellEpoch, LeaseDuration: time.Minute, At: now,
		}, actor)
		if err != nil {
			t.Fatal(err)
		}
		worker, err = globalDB.GetExecution(ctx, worker.ID)
		if err != nil {
			t.Fatal(err)
		}
		svc.DeferLeaseRecovery(&worker)
		req := execution.ExpiredLeaseRecovery{Now: now.Add(2 * time.Minute), Reason: "lease_expired"}
		recovered, err := svc.RecoverExpired(ctx, req, actor)
		if err != nil || len(recovered) != 0 {
			t.Fatalf("paused recovery = %+v, %v", recovered, err)
		}
		next := newExecutionServiceForTest(t, globalDB, clock)
		recovered, err = next.RecoverExpired(ctx, req, actor)
		if err != nil || len(recovered) != 1 || recovered[0].Execution.ID != worker.ID ||
			recovered[0].Execution.Status != execution.StatusQueued {
			t.Fatalf("next boot recovery = %+v, %v", recovered, err)
		}
	})

	t.Run("Should block expired lease recovery while settlement is reserved then recover", func(t *testing.T) {
		t.Parallel()

		globalDB := openLoopTestGlobalDB(t)
		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 14, 10, 0, 0, 0, time.UTC)
		ws := registerWorkspaceForGlobalTests(t, globalDB, "settle-handshake", t.TempDir())
		worker := seedAdversarialWorkerExecutions(ctx, t, globalDB, "handshake", ws, store.DefaultProfileID, 1, now)[0]
		svc := newExecutionServiceForTest(t, globalDB, func() time.Time { return now })
		claim, err := svc.Claim(ctx, execution.ClaimRequest{
			Key: worker.Key(), CellEpoch: worker.CellEpoch, LeaseDuration: time.Minute, At: now,
		}, coordinatorActorContextForTest())
		if err != nil {
			t.Fatalf("Claim() error = %v", err)
		}
		releaseSettlement, err := svc.ReserveSettlement(
			ctx, claimFenceForTest(claim), now.Add(30*time.Second), coordinatorActorContextForTest(),
		)
		if err != nil {
			t.Fatalf("ReserveSettlement() error = %v", err)
		}
		recoveredWhileReserved, err := svc.RecoverExpired(ctx, execution.ExpiredLeaseRecovery{
			Now: now.Add(2 * time.Minute), Limit: 10, Reason: "lease_expired",
		}, coordinatorActorContextForTest())
		if err != nil {
			t.Fatalf("RecoverExpired(while reserved) error = %v", err)
		}
		if len(recoveredWhileReserved) != 0 {
			t.Fatalf("RecoverExpired(while reserved) = %#v, want 0 recovered", recoveredWhileReserved)
		}
		releaseSettlement()

		recovered, err := svc.RecoverExpired(ctx, execution.ExpiredLeaseRecovery{
			Now: now.Add(2 * time.Minute), Limit: 10, Reason: "lease_expired",
		}, coordinatorActorContextForTest())
		if err != nil {
			t.Fatalf("RecoverExpired(after release) error = %v", err)
		}
		if len(recovered) != 1 || recovered[0].Execution.ID != worker.ID ||
			recovered[0].Execution.Status != execution.StatusQueued {
			t.Fatalf("RecoverExpired(after release) = %#v, want 1 requeued execution", recovered)
		}
	})

	t.Run("Should fail node output and wake coordinator when expired worker lease exhausts", func(t *testing.T) {
		t.Parallel()

		globalDB := openLoopTestGlobalDB(t)
		ctx := testutil.Context(t)
		now := time.Date(2026, 7, 14, 11, 0, 0, 0, time.UTC)
		ws := registerWorkspaceForGlobalTests(t, globalDB, "exhaust-worker", t.TempDir())
		workers := seedAdversarialWorkerExecutions(
			ctx, t, globalDB, "exhaust", ws, store.DefaultProfileID, 1, now,
		)
		worker := workers[0]
		if _, err := globalDB.DB().ExecContext(
			ctx, `UPDATE loop_executions SET max_attempts = 1 WHERE id = ?`, worker.ID,
		); err != nil {
			t.Fatalf("update max_attempts error = %v", err)
		}
		svc := newExecutionServiceForTest(t, globalDB, func() time.Time { return now })
		if _, err := svc.Claim(ctx, execution.ClaimRequest{
			Key: worker.Key(), CellEpoch: worker.CellEpoch, LeaseDuration: time.Minute, At: now,
		}, coordinatorActorContextForTest()); err != nil {
			t.Fatalf("Claim() error = %v", err)
		}

		recovered, err := svc.RecoverExpired(ctx, execution.ExpiredLeaseRecovery{
			Now: now.Add(2 * time.Minute), Limit: 10, Reason: "lease_expired",
		}, coordinatorActorContextForTest())
		if err != nil {
			t.Fatalf("RecoverExpired(exhausted) error = %v", err)
		}
		if len(recovered) != 1 || !recovered[0].Exhausted ||
			recovered[0].Execution.Status != execution.StatusNeedsAttention ||
			recovered[0].Execution.Error != execution.LeaseRecoveryExhaustedReason {
			t.Fatalf("RecoverExpired(exhausted) = %#v, want 1 exhausted needs_attention", recovered)
		}
		var outStatus, outRef string
		if err := globalDB.DB().QueryRowContext(
			ctx,
			`SELECT status, output_ref FROM loop_generation_outputs
			 WHERE loop_run_id = ? AND generation = 1 AND node_id = ? AND item_index = 0`,
			worker.LoopRunID, *worker.NodeID,
		).Scan(&outStatus, &outRef); err != nil {
			t.Fatalf("query loop_generation_outputs error = %v", err)
		}
		if outStatus != loopNodeOutputFailed ||
			!strings.Contains(outRef, execution.LeaseRecoveryExhaustedReason) {
			t.Fatalf("node output = (%q, %q), want failed with %q",
				outStatus, outRef, execution.LeaseRecoveryExhaustedReason)
		}
		var queuedCoordinators int
		if err := globalDB.DB().QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM loop_executions
			 WHERE loop_run_id = ? AND kind = 'coordinator' AND status = 'queued'`,
			worker.LoopRunID,
		).Scan(&queuedCoordinators); err != nil {
			t.Fatalf("query queued coordinators error = %v", err)
		}
		if queuedCoordinators != 1 {
			t.Fatalf("queued coordinators = %d, want 1", queuedCoordinators)
		}
		events, err := globalDB.ListLoopRunEvents(ctx, looppkg.RunEventQuery{
			ReadScope:   store.ReadScope{AllProfiles: true},
			WorkspaceID: looppkg.WorkspaceID(ws),
			RunID:       looppkg.RunID(worker.LoopRunID),
			AfterSeq:    0,
			Limit:       50,
		})
		if err != nil {
			t.Fatalf("ListLoopRunEvents() error = %v", err)
		}
		payload := loopEventPayloadForKind(t, events, loopRunEventExecutionFailed)
		if payload["error"] != execution.LeaseRecoveryExhaustedReason {
			t.Fatalf("execution.failed payload = %#v, want error=%q",
				payload, execution.LeaseRecoveryExhaustedReason)
		}
	})
}
