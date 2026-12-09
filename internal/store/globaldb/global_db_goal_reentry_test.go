package globaldb

import (
	"encoding/json"
	"encoding/json/jsontext"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/execution"
	goalpkg "github.com/compozy/compozy/internal/loop/goal"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func TestGlobalDBReactivateGoalRunShouldEnqueueOneEpochScopedSuccessor(t *testing.T) {
	// Invariant: resume reuses unclaimed work but never replays a terminal ambiguous operation, even when a pause owns the cause.
	// Owner: Goal re-entry persistence; canonical epoch-scoped successor suite.
	for _, tc := range []struct {
		name     string
		terminal bool
	}{
		{name: "Should make concurrent plain resumes idempotent in one transaction"},
		{name: "Should discard a terminal ambiguous operation when resuming a pause", terminal: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			globalDB := openLoopTestGlobalDB(t)
			ctx := testutil.Context(t)
			now := time.Date(2026, 7, 10, 20, 0, 0, 978822482, time.UTC)
			resumeAt := now.Add(3 * time.Minute)
			globalDB.now = func() time.Time { return resumeAt }
			loopRun, err := globalDB.CreateLoopRunForStart(
				ctx,
				testLoopRun("looprun-goal-reentry", now, looppkg.StatusRunning),
				dsl.ConcurrencyAllow,
			)
			if err != nil {
				t.Fatalf("CreateLoopRunForStart() error = %v", err)
			}
			initialRunID := looppkg.GoalSegmentRunID(loopRun.ID, 1, "converge", 0, 1)
			initialKey := execution.Key{
				ReadScope:   actor.ReadScope{ProfileID: loopRun.ProfileID},
				WorkspaceID: string(loopRun.WorkspaceID),
				RunID:       string(loopRun.ID),
				ExecutionID: initialRunID,
			}
			execSvc := newExecutionServiceForTest(t, globalDB, func() time.Time { return now })
			gen := int64(1)
			itemIdx := int64(0)
			goalEpoch := int64(1)
			metadata := jsontext.Value(
				`{"generation":1,"node_id":"converge","item_index":0,"attempt":1,"epoch":0,"goal_segment_epoch":1}`,
			)
			if _, err := execSvc.Reserve(ctx, execution.Reservation{
				Key:              initialKey,
				Kind:             execution.KindGoalSegment,
				Generation:       &gen,
				NodeID:           "converge",
				ItemIndex:        &itemIdx,
				Attempt:          1,
				CellEpoch:        0,
				GoalControlEpoch: &goalEpoch,
				Origin:           actor.Origin{Kind: actor.OriginKindDaemon, Ref: "loop"},
				IdempotencyKey:   looppkg.GoalSegmentIdempotencyKey(loopRun.ID, 1, "converge", 0, 1),
				Metadata:         metadata,
				QueuedAt:         now,
			}, coordinatorActorContextForTest()); err != nil {
				t.Fatalf("Reserve(initial Goal segment) error = %v", err)
			}
			if _, err := globalDB.db.ExecContext(
				ctx,
				`INSERT INTO loop_generation_outputs (
				loop_run_id, generation, node_id, item_index, status, execution_id,
				goal_status, goal_turns_used, goal_turn_limit, first_scheduled_at
			) VALUES (?, 1, 'converge', 0, 'enqueued', ?, 'active', 2, 10, ?)`,
				string(loopRun.ID),
				initialRunID,
				now.Add(-time.Minute),
			); err != nil {
				t.Fatalf("insert Goal generation output error = %v", err)
			}
			if err := globalDB.RegisterSession(ctx, new(SessionInfo{
				ID:            "session-goal-reentry",
				ProfileID:     store.DefaultProfileID,
				AgentName:     "codex",
				RuntimeStatus: store.SessionRuntimeUnbound,
				WorkspaceID:   string(loopRun.WorkspaceID),
				State:         "active",
				CreatedAt:     now,
				UpdatedAt:     now,
			})); err != nil {
				t.Fatalf("RegisterSession() error = %v", err)
			}
			if _, err := globalDB.db.ExecContext(
				ctx,
				`INSERT INTO loop_session_bindings (
				loop_run_id, handle, binding_epoch, binding_attempt_id, session_id, workspace_id,
				creation_profile_ref, policy_spec_digest, creation_digest, ownership, state,
				created_at, activated_at
			) VALUES (?, 'goal:reentry', 1, 'binding-reentry-1', 'session-goal-reentry', ?,
				'profile-reentry', 'policy-reentry', 'creation-reentry', 'run-owned', 'active', ?, ?)`,
				string(loopRun.ID),
				string(loopRun.WorkspaceID),
				store.FormatTimestamp(now),
				store.FormatTimestamp(now),
			); err != nil {
				t.Fatalf("insert active Goal reentry binding error = %v", err)
			}
			key := goalpkg.TurnKey{
				WorkspaceID: loopRun.WorkspaceID,
				LoopRunID:   loopRun.ID,
				Generation:  1,
				NodeID:      "converge",
			}
			if _, err := globalDB.CreateCheckpoint(ctx, goalpkg.CreateCheckpointRequest{
				Checkpoint: goalpkg.Checkpoint{
					Key:               key,
					ControlEpoch:      1,
					Phase:             "idle",
					Status:            "active",
					TurnsUsed:         2,
					TurnLimit:         10,
					ExecutionID:       initialRunID,
					SessionID:         "session-goal-reentry",
					BindingHandle:     "goal:reentry",
					BindingEpoch:      1,
					ContextState:      "unknown",
					ContextNudgeRatio: 0.8,
					UpdatedAt:         now,
				},
			}); err != nil {
				t.Fatalf("CreateCheckpoint() error = %v", err)
			}
			ticket, err := globalDB.PrepareGoalPrompt(ctx, goalpkg.PreparePromptRequest{
				Key:                  key,
				ExpectedControlEpoch: 1,
				ExecutionID:          initialRunID,
				QueueEntryID:         "queue-goal-reentry",
				PromptID:             "prompt-goal-reentry",
				PromptKind:           "work",
				SessionID:            "session-goal-reentry",
				BindingHandle:        "goal:reentry",
				BindingEpoch:         1,
				Message:              "Continue after a safe pause",
				PreparedAt:           now,
			})
			if err != nil {
				t.Fatalf("PrepareGoalPrompt() error = %v", err)
			}
			if _, err := globalDB.db.ExecContext(
				ctx,
				`UPDATE session_input_queue
			 SET fence_kind = 'control-fenced', fence_disposition = 'paused',
			     fence_reason_code = 'operator_resume', fenced_at = ?
			 WHERE id = ?`,
				now.Format(time.RFC3339Nano),
				ticket.QueueEntryID,
			); err != nil {
				t.Fatalf("fence prepared Goal prompt error = %v", err)
			}
			if tc.terminal {
				if _, err := globalDB.db.ExecContext(ctx, `UPDATE session_input_queue
				SET status = 'failed', dispatchable = 1, terminal_kind = 'ambiguous',
				terminal_reason_code = 'goal_control_revoked_in_flight', terminal_at = ?,
				fence_kind = NULL, fence_disposition = NULL, fence_reason_code = NULL, fenced_at = NULL
				WHERE id = ?`, store.FormatTimestamp(now), ticket.QueueEntryID); err != nil {
					t.Fatal(err)
				}
			}
			claim, err := execSvc.Claim(ctx, execution.ClaimRequest{
				Key:           initialKey,
				CellEpoch:     0,
				LeaseDuration: time.Minute,
				At:            now,
			}, coordinatorActorContextForTest())
			if err != nil {
				t.Fatalf("Claim() error = %v", err)
			}
			controlPayload, err := json.Marshal(looppkg.ActionControl{
				Disposition:  looppkg.ActionDispositionPaused,
				GoalStatus:   "paused",
				Cause:        "operator_pause",
				CheckpointID: "checkpoint-goal-reentry",
			})
			if err != nil {
				t.Fatalf("json.Marshal(control) error = %v", err)
			}
			controlResult, err := json.Marshal(execution.ControlResult{
				Kind:    "loop_action",
				Payload: controlPayload,
			})
			if err != nil {
				t.Fatalf("json.Marshal(controlResult) error = %v", err)
			}
			if _, err := execSvc.Complete(ctx, claimFenceForTest(claim), execution.Completion{
				Result:         controlResult,
				ControlPending: true,
				At:             now.Add(time.Second),
			}, coordinatorActorContextForTest()); err != nil {
				t.Fatalf("Complete() error = %v", err)
			}
			if _, err := globalDB.db.ExecContext(
				ctx,
				`UPDATE loop_generation_outputs SET status = 'awaiting_goal'
			 WHERE loop_run_id = ? AND execution_id = ?`,
				string(loopRun.ID),
				initialRunID,
			); err != nil {
				t.Fatalf("settle Goal output error = %v", err)
			}
			if _, err := globalDB.db.ExecContext(
				ctx,
				`UPDATE loop_runs SET status = 'paused' WHERE id = ?`,
				string(loopRun.ID),
			); err != nil {
				t.Fatalf("settle paused Run error = %v", err)
			}
			if _, err := globalDB.db.ExecContext(
				ctx,
				`UPDATE loop_goal_checkpoints
			 SET phase = 'awaiting_control', goal_status = 'paused', control_cause = 'operator_resume',
			     control_actor_kind = 'human', control_actor_id = 'user:goal-operator',
			     control_requested_at = ?, updated_at = ?
			 WHERE loop_run_id = ? AND generation = 1 AND node_id = 'converge'`,
				// Preserve the driver's historical timestamp encoding as well as canonical text.
				now.Add(time.Second),
				now.Add(2*time.Second).Format(time.RFC3339Nano),
				string(loopRun.ID),
			); err != nil {
				t.Fatalf("settle paused Goal checkpoint error = %v", err)
			}

			state, found, err := globalDB.LoadAwaitingGoalControl(ctx, loopRun.WorkspaceID, loopRun.ID)
			if err != nil {
				t.Fatalf("LoadAwaitingGoalControl() error = %v", err)
			}
			if !found || state.ControlEpoch != 1 || state.Cause != "operator_resume" {
				t.Fatalf("awaiting state = %#v, found=%t", state, found)
			}
			actorCtx := operatorActorContextForTest("user:goal-operator")
			req := looppkg.GoalReactivationRequest{
				State: state,
				Kind:  looppkg.GoalGrantPlainResume,
				Scope: looppkg.GoalGrantScopeReactivate,
				Actor: actorCtx,
			}
			const attempts = 8
			results := make([]looppkg.GoalReactivationResult, attempts)
			errs := make([]error, attempts)
			var wg sync.WaitGroup
			wg.Add(attempts)
			for idx := range attempts {
				go func() {
					defer wg.Done()
					results[idx], errs[idx] = globalDB.ReactivateGoalRun(ctx, req)
				}()
			}
			wg.Wait()
			for idx, err := range errs {
				if err != nil {
					t.Fatalf("ReactivateGoalRun(attempt=%d) error = %v", idx, err)
				}
			}
			successorRunID := looppkg.GoalSegmentRunID(loopRun.ID, 1, "converge", 0, 2)
			for idx, result := range results {
				if result.Run.ID != successorRunID || result.ControlEpoch != 2 || result.GrantID != 1 {
					t.Fatalf("result[%d] = %#v, want one epoch-2 successor", idx, result)
				}
			}
			var successorCount int
			if err := globalDB.db.QueryRowContext(
				ctx,
				`SELECT COUNT(*) FROM loop_executions WHERE id = ?`,
				successorRunID,
			).Scan(&successorCount); err != nil {
				t.Fatalf("count successor runs error = %v", err)
			}
			if successorCount != 1 {
				t.Fatalf("successor run count = %d, want 1", successorCount)
			}
			successor, err := globalDB.GetExecution(ctx, successorRunID)
			if err != nil {
				t.Fatalf("GetExecution(successor) error = %v", err)
			}
			if successor.Kind != execution.KindGoalSegment || !successor.IsLoopWorker() ||
				successor.LoopRunID != string(loopRun.ID) {
				t.Fatalf("successor activation identity = %#v", successor)
			}
			var successorMetadata struct {
				Generation       int    `json:"generation"`
				NodeID           string `json:"node_id"`
				ItemIndex        int    `json:"item_index"`
				GoalSegmentEpoch int64  `json:"goal_segment_epoch"`
			}
			if err := json.Unmarshal(successor.Metadata, &successorMetadata); err != nil {
				t.Fatalf("json.Unmarshal(successor metadata) error = %v", err)
			}
			if successorMetadata.Generation != 1 || successorMetadata.NodeID != "converge" ||
				successorMetadata.ItemIndex != 0 || successorMetadata.GoalSegmentEpoch != 2 {
				t.Fatalf("successor metadata = %#v", successorMetadata)
			}
			checkpoint, err := globalDB.LoadCheckpoint(ctx, key)
			if err != nil {
				t.Fatalf("LoadCheckpoint() error = %v", err)
			}
			if checkpoint.ControlEpoch != 2 || checkpoint.ExecutionID != successorRunID ||
				checkpoint.ControlGrant == nil || !checkpoint.ControlGrant.Consumed {
				t.Fatalf("checkpoint after reentry = %#v", checkpoint)
			}
			var promptExecutionID string
			var ownerEpoch int64
			var fenceKind *string
			if err := globalDB.db.QueryRowContext(
				ctx,
				`SELECT execution_id, owner_epoch, fence_kind FROM session_input_queue WHERE id = ?`,
				ticket.QueueEntryID,
			).Scan(&promptExecutionID, &ownerEpoch, &fenceKind); err != nil {
				t.Fatalf("query reactivated Goal prompt error = %v", err)
			}
			wantPromptOwner, wantOwnerEpoch := successorRunID, int64(2)
			if tc.terminal {
				wantPromptOwner, wantOwnerEpoch = initialRunID, 1
				if checkpoint.Phase != "idle" || checkpoint.QueueEntryID != "" || checkpoint.PromptID != "" {
					t.Fatalf("terminal operation retained after resume: %#v", checkpoint)
				}
				var terminalRows int
				if err := globalDB.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM session_input_queue
					WHERE id = ? AND status = 'failed' AND terminal_kind = 'ambiguous' AND terminal_at = ?`,
					ticket.QueueEntryID, store.FormatTimestamp(now)).Scan(&terminalRows); err != nil {
					t.Fatal(err)
				}
				if terminalRows != 1 {
					t.Fatal("resume changed the terminal Goal prompt")
				}
			}
			if promptExecutionID != wantPromptOwner || ownerEpoch != wantOwnerEpoch || fenceKind != nil {
				t.Fatalf("reactivated prompt = exec:%q epoch:%d fence:%v", promptExecutionID, ownerEpoch, fenceKind)
			}
			storedRun, err := globalDB.GetLoopRunByID(ctx, loopRun.ID)
			if err != nil {
				t.Fatalf("GetLoopRunByID() error = %v", err)
			}
			var firstScheduledAt time.Time
			if err := globalDB.db.QueryRowContext(ctx, `SELECT first_scheduled_at
			FROM loop_generation_outputs WHERE loop_run_id = ? AND generation = 1
			AND node_id = 'converge' AND item_index = 0`, loopRun.ID).Scan(&firstScheduledAt); err != nil {
				t.Fatalf("read Goal reentry clock error = %v", err)
			}
			parkedFor := resumeAt.Sub(now.Add(time.Second))
			if storedRun.Status != looppkg.StatusRunning || storedRun.ActiveGateID != "" ||
				!storedRun.StartedAt.Equal(now.Add(parkedFor)) ||
				!firstScheduledAt.Equal(now.Add(-time.Minute).Add(parkedFor)) {
				t.Fatalf("Run after reentry = %#v", storedRun)
			}
		})
	}
}
