package globaldb

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

type recordingSessionStopper struct {
	mu          sync.Mutex
	calls       []execution.StopReason
	entered     chan struct{}
	release     chan struct{}
	stopErr     error
	enteredOnce sync.Once
}

func (s *recordingSessionStopper) StopExecutionSession(
	ctx context.Context,
	_ string,
	reason execution.StopReason,
) error {
	s.mu.Lock()
	s.calls = append(s.calls, reason)
	s.mu.Unlock()
	if s.entered != nil {
		s.enteredOnce.Do(func() { close(s.entered) })
	}
	if s.release != nil {
		select {
		case <-s.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return s.stopErr
}

func (s *recordingSessionStopper) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.calls)
}

func seedRunningWorkerExecutionForTerminalCommand(
	ctx context.Context,
	t *testing.T,
	globalDB *GlobalDB,
	suffix string,
	now time.Time,
) (looppkg.Run, execution.Execution, actor.Context) {
	t.Helper()

	ws := registerWorkspaceForGlobalTests(t, globalDB, "term-"+suffix, t.TempDir())
	run := seedAdversarialLoopRun(ctx, t, globalDB, "looprun-term-"+suffix, ws, store.DefaultProfileID, now)
	sessionID := "sess-term-" + suffix
	execID := "exec-term-" + suffix
	nodeID := "work-" + suffix
	gen := int64(1)
	itemIdx := int64(0)
	if _, err := globalDB.DB().ExecContext(ctx, `INSERT INTO loop_generations (
		loop_run_id, generation, parent_generation, origin, created_at
	) VALUES (?, 1, 0, 'initial', ?) ON CONFLICT DO NOTHING`,
		run.ID, store.FormatTimestamp(now.UTC())); err != nil {
		t.Fatalf("insert loop_generation error = %v", err)
	}
	if _, err := globalDB.DB().ExecContext(ctx, `INSERT INTO loop_generation_outputs (
		loop_run_id, generation, node_id, item_index, status, execution_id, attempt, epoch
	) VALUES (?, 1, ?, 0, 'running', ?, 1, 0)`, run.ID, nodeID, execID); err != nil {
		t.Fatalf("insert loop_generation_outputs error = %v", err)
	}
	meta, err := json.Marshal(map[string]any{
		"generation": 1, "node_id": nodeID, "item_index": 0, "attempt": 1, "epoch": 0,
	})
	if err != nil {
		t.Fatalf("json.Marshal(meta) error = %v", err)
	}
	rawToken, err := actor.NewClaimToken()
	if err != nil {
		t.Fatalf("actor.NewClaimToken() error = %v", err)
	}
	hash, err := actor.ClaimTokenHash(rawToken)
	if err != nil {
		t.Fatalf("actor.ClaimTokenHash() error = %v", err)
	}
	execRow := execution.Execution{
		ID:             execID,
		ProfileID:      store.DefaultProfileID,
		WorkspaceID:    ws,
		LoopRunID:      string(run.ID),
		Kind:           execution.KindWorker,
		Generation:     &gen,
		NodeID:         &nodeID,
		ItemIndex:      &itemIdx,
		Attempt:        1,
		CellEpoch:      0,
		Status:         execution.StatusRunning,
		ClaimTokenHash: hash,
		LeaseUntil:     now.Add(5 * time.Minute),
		SessionID:      sessionID,
		Metadata:       meta,
		QueuedAt:       now.Add(-2 * time.Minute),
		ClaimedAt:      now.Add(-time.Minute),
		StartedAt:      now.Add(-30 * time.Second),
	}
	seedLoopExecutionForTest(ctx, t, globalDB, &execRow)
	stored, err := globalDB.GetExecution(ctx, execID)
	if err != nil {
		t.Fatalf("GetExecution(%q) error = %v", execID, err)
	}
	return run, stored, coordinatorActorContextForTest()
}

func TestGlobalDBLoopExecutionTerminalCommandsShouldFenceAndRecover(t *testing.T) {
	t.Parallel()

	t.Run("Should admit exactly one terminal command against completion", func(t *testing.T) {
		t.Parallel()

		for _, contender := range []struct {
			name  string
			build func(*execution.Execution, actor.Context, time.Time) (execution.TerminalCommand, error)
		}{
			{
				name: "failure",
				build: func(
					exec *execution.Execution,
					principal actor.Context,
					at time.Time,
				) (execution.TerminalCommand, error) {
					return execution.NewFailureTerminalCommand(
						"cmd-fail", exec, execution.Failure{Error: "competing failure"}, principal, at, true, nil,
					)
				},
			},
			{
				name: "needs attention",
				build: func(
					exec *execution.Execution,
					principal actor.Context,
					at time.Time,
				) (execution.TerminalCommand, error) {
					return execution.NewNeedsAttentionTerminalCommand(
						"cmd-attn", exec, "competing diagnostic", principal, at,
					)
				},
			},
			{
				name: "cancellation",
				build: func(
					exec *execution.Execution,
					principal actor.Context,
					at time.Time,
				) (execution.TerminalCommand, error) {
					return execution.NewCancellationTerminalCommand(
						"cmd-cancel", exec, execution.CancellationIntent{Reason: "competing cancel"}, principal, at,
					)
				},
			},
		} {
			t.Run("Should reject "+contender.name, func(t *testing.T) {
				t.Parallel()

				ctx := testutil.Context(t)
				globalDB := openTestGlobalDB(t)
				now := time.Date(2026, 7, 19, 12, 0, 0, 0, time.UTC)
				_, execRow, principal := seedRunningWorkerExecutionForTerminalCommand(
					ctx, t, globalDB, "race-"+strings.ReplaceAll(contender.name, " ", "-"), now,
				)
				release := make(chan struct{})
				winnerStopper := &recordingSessionStopper{entered: make(chan struct{}), release: release}
				contenderStopper := &recordingSessionStopper{}
				winnerSvc := newExecutionServiceForTest(
					t, globalDB, func() time.Time { return now }, execution.WithSessionStopper(winnerStopper),
				)
				contenderSvc := newExecutionServiceForTest(
					t, globalDB, func() time.Time { return now }, execution.WithSessionStopper(contenderStopper),
				)
				completeCmd, err := execution.NewCompletionTerminalCommand(
					"cmd-complete", &execRow, json.RawMessage(`{"ok":true}`), principal, now,
				)
				if err != nil {
					t.Fatalf("NewCompletionTerminalCommand() error = %v", err)
				}
				contenderCmd, err := contender.build(&execRow, principal, now)
				if err != nil {
					t.Fatalf("build contender command error = %v", err)
				}

				done := make(chan error, 1)
				go func() {
					_, execErr := winnerSvc.ExecuteTerminalCommand(ctx, completeCmd)
					done <- execErr
				}()
				select {
				case <-winnerStopper.entered:
				case <-ctx.Done():
					t.Fatalf("winner did not reach session stop: %v", ctx.Err())
				}

				_, contendErr := contenderSvc.ExecuteTerminalCommand(ctx, contenderCmd)
				if !errors.Is(contendErr, execution.ErrTerminalCommandInProgress) {
					t.Fatalf(
						"%s contender error = %v, want %v",
						contender.name,
						contendErr,
						execution.ErrTerminalCommandInProgress,
					)
				}
				if contenderStopper.callCount() != 0 {
					t.Fatalf("losing contender stop calls = %d, want 0", contenderStopper.callCount())
				}

				close(release)
				if winErr := <-done; winErr != nil {
					t.Fatalf("ExecuteTerminalCommand(complete) error = %v", winErr)
				}
				stored, err := globalDB.GetExecution(ctx, execRow.ID)
				if err != nil {
					t.Fatalf("GetExecution() error = %v", err)
				}
				if stored.Status != execution.StatusCompleted {
					t.Fatalf("stored status = %q, want completed", stored.Status)
				}
				if winnerStopper.callCount() != 1 {
					t.Fatalf("winner stop calls = %d, want 1", winnerStopper.callCount())
				}
			})
		}
	})

	t.Run("Should retain and retry a stop-confirmed completion after settlement rollback", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		now := time.Date(2026, 7, 19, 12, 10, 0, 0, time.UTC)
		_, execRow, principal := seedRunningWorkerExecutionForTerminalCommand(ctx, t, globalDB, "rollback", now)
		stopper := &recordingSessionStopper{}
		svc := newExecutionServiceForTest(
			t, globalDB, func() time.Time { return now }, execution.WithSessionStopper(stopper),
		)
		if _, err := globalDB.DB().ExecContext(ctx, `CREATE TRIGGER fail_exec_completed_event
			BEFORE INSERT ON loop_run_events
			WHEN NEW.kind = 'execution.completed'
			BEGIN
				SELECT RAISE(ABORT, 'forced execution event failure');
			END`); err != nil {
			t.Fatalf("create failure trigger error = %v", err)
		}
		cmd, err := execution.NewCompletionTerminalCommand(
			"cmd-rollback", &execRow, json.RawMessage(`{"ok":true}`), principal, now,
		)
		if err != nil {
			t.Fatalf("NewCompletionTerminalCommand() error = %v", err)
		}
		if _, err := svc.ExecuteTerminalCommand(ctx, cmd); err == nil ||
			!strings.Contains(err.Error(), "forced execution event failure") {
			t.Fatalf("ExecuteTerminalCommand(rollback) error = %v, want forced failure", err)
		}
		stored, err := globalDB.GetExecution(ctx, execRow.ID)
		if err != nil {
			t.Fatalf("GetExecution() error = %v", err)
		}
		if stored.Status != execution.StatusRunning || !stored.EndedAt.IsZero() {
			t.Fatalf("stored after rollback = %#v, want running with no ended_at", stored)
		}
		commands, err := globalDB.ListTerminalCommands(ctx)
		if err != nil {
			t.Fatalf("ListTerminalCommands() error = %v", err)
		}
		if len(commands) != 1 || commands[0].Phase() != execution.TerminalCommandPhaseStopConfirmed {
			t.Fatalf("pending terminal commands = %#v, want one stop_confirmed command", commands)
		}
		if stopper.callCount() != 1 {
			t.Fatalf("stop calls = %d, want 1", stopper.callCount())
		}

		if _, err := globalDB.DB().ExecContext(ctx, `DROP TRIGGER fail_exec_completed_event`); err != nil {
			t.Fatalf("drop trigger error = %v", err)
		}
		settled, err := svc.ExecuteTerminalCommand(ctx, cmd)
		if err != nil {
			t.Fatalf("ExecuteTerminalCommand(retry) error = %v", err)
		}
		if settled.Execution.Status != execution.StatusCompleted {
			t.Fatalf("retry status = %q, want completed", settled.Execution.Status)
		}
		if stopper.callCount() != 1 {
			t.Fatalf("stop calls after retry = %d, want 1 (no second stop)", stopper.callCount())
		}
		commands, err = globalDB.ListTerminalCommands(ctx)
		if err != nil {
			t.Fatalf("ListTerminalCommands(after retry) error = %v", err)
		}
		if len(commands) != 0 {
			t.Fatalf("pending commands after retry = %#v, want empty", commands)
		}
	})

	t.Run("Should recover stop-requested intent across reopen without double-stopping", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		copyCurrentSchemaGlobalDBSeed(t, path)
		first := openGlobalDBForTest(t, path)
		now := time.Date(2026, 7, 19, 12, 20, 0, 0, time.UTC)
		_, execRow, principal := seedRunningWorkerExecutionForTerminalCommand(ctx, t, first, "reopen", now)

		stopErr := errors.New("session stop unavailable")
		failingStopper := &recordingSessionStopper{stopErr: stopErr}
		firstSvc := newExecutionServiceForTest(
			t, first, func() time.Time { return now }, execution.WithSessionStopper(failingStopper),
		)
		cmd, err := execution.NewCompletionTerminalCommand(
			"cmd-reopen", &execRow, json.RawMessage(`{"boot":true}`), principal, now,
		)
		if err != nil {
			t.Fatalf("NewCompletionTerminalCommand() error = %v", err)
		}
		if _, err := firstSvc.ExecuteTerminalCommand(ctx, cmd); !errors.Is(err, stopErr) {
			t.Fatalf("ExecuteTerminalCommand(stop error) = %v, want %v", err, stopErr)
		}
		failCmd, err := execution.NewFailureTerminalCommand(
			"cmd-competing-fail", &execRow, execution.Failure{Error: "other"}, principal, now, true, nil,
		)
		if err != nil {
			t.Fatalf("NewFailureTerminalCommand() error = %v", err)
		}
		if _, err := firstSvc.ExecuteTerminalCommand(ctx, failCmd); !errors.Is(
			err, execution.ErrTerminalCommandInProgress,
		) {
			t.Fatalf("competing failure error = %v, want ErrTerminalCommandInProgress", err)
		}
		if err := first.Close(ctx); err != nil {
			t.Fatalf("Close(first) error = %v", err)
		}

		second := openGlobalDBForTest(t, path)
		recoveryStopper := &recordingSessionStopper{}
		secondSvc := newExecutionServiceForTest(
			t, second, func() time.Time { return now.Add(time.Minute) }, execution.WithSessionStopper(recoveryStopper),
		)
		daemonActor, err := actor.DeriveDaemonContext("boot-recovery", "daemon.boot")
		if err != nil {
			t.Fatalf("DeriveDaemonContext() error = %v", err)
		}
		pending, err := secondSvc.ListPendingTerminalCommands(ctx, daemonActor)
		if err != nil {
			t.Fatalf("ListPendingTerminalCommands() error = %v", err)
		}
		if len(pending) != 1 || pending[0].Phase != execution.TerminalCommandPhaseStopRequested {
			t.Fatalf("pending after reopen = %#v, want one stop_requested", pending)
		}
		recovered, err := secondSvc.RecoverTerminalCommandOnBoot(ctx, execution.TerminalRecoveryEvidence{
			ExecutionID: execRow.ID,
			SessionID:   execRow.SessionID,
			State:       "stopped",
			Disposition: execution.TerminalRecoveryStopObserved,
		}, daemonActor)
		if err != nil {
			t.Fatalf("RecoverTerminalCommandOnBoot() error = %v", err)
		}
		if recovered.Status != execution.StatusCompleted || string(recovered.ResultValue()) != `{"boot":true}` {
			t.Fatalf("recovered execution = %#v, want original completion", recovered)
		}
		if recoveryStopper.callCount() != 0 {
			t.Fatalf("observed-stop recovery stop calls = %d, want 0", recoveryStopper.callCount())
		}
	})

	t.Run("Should stop a live orphan before committing boot failure across reopen", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		copyCurrentSchemaGlobalDBSeed(t, path)
		first := openGlobalDBForTest(t, path)
		now := time.Date(2026, 7, 19, 12, 30, 0, 0, time.UTC)
		_, execRow, _ := seedRunningWorkerExecutionForTerminalCommand(ctx, t, first, "orphan", now)
		daemonActor, err := actor.DeriveDaemonContext("boot-recovery", "daemon.boot")
		if err != nil {
			t.Fatalf("DeriveDaemonContext() error = %v", err)
		}
		stopErr := errors.New("orphan stop failed")
		firstSvc := newExecutionServiceForTest(
			t, first, func() time.Time { return now },
			execution.WithSessionStopper(&recordingSessionStopper{stopErr: stopErr}),
		)
		bootCmd, err := execution.NewFailureTerminalCommand(
			"cmd-orphan", &execRow, execution.Failure{Error: "daemon_restart"}, daemonActor, now, true,
			&execution.RecoveryAudit{
				Action: execution.BootRecoveryFail, Reason: "daemon_restart", SessionState: "stopped",
				Classification: "orphaned", Detail: "subprocess alive", StopRequired: true,
				PreviousStatus: execRow.Status, PreviousSessionID: execRow.SessionID,
			},
		)
		if err != nil {
			t.Fatalf("NewFailureTerminalCommand() error = %v", err)
		}
		if _, err := firstSvc.ExecuteTerminalCommand(ctx, bootCmd); !errors.Is(err, stopErr) {
			t.Fatalf("ExecuteTerminalCommand(orphan) = %v, want %v", err, stopErr)
		}
		if err := first.Close(ctx); err != nil {
			t.Fatalf("Close(first) error = %v", err)
		}

		second := openGlobalDBForTest(t, path)
		recoveryStopper := &recordingSessionStopper{}
		secondSvc := newExecutionServiceForTest(
			t, second, func() time.Time { return now.Add(time.Minute) }, execution.WithSessionStopper(recoveryStopper),
		)
		failed, err := secondSvc.RecoverTerminalCommandOnBoot(ctx, execution.TerminalRecoveryEvidence{
			ExecutionID: execRow.ID,
			SessionID:   execRow.SessionID,
			State:       "stopped-with-live-subprocess",
			Disposition: execution.TerminalRecoveryResumeStop,
		}, daemonActor)
		if err != nil {
			t.Fatalf("RecoverTerminalCommandOnBoot(resume stop) error = %v", err)
		}
		if failed.Status != execution.StatusFailed || recoveryStopper.callCount() != 1 {
			t.Fatalf("failed = %q, stop calls = %d, want failed / 1", failed.Status, recoveryStopper.callCount())
		}
	})

	t.Run("Should reject stale release after phase advance and preserve ambiguous boot evidence", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		now := time.Date(2026, 7, 19, 12, 40, 0, 0, time.UTC)
		_, execRow, principal := seedRunningWorkerExecutionForTerminalCommand(ctx, t, globalDB, "stale-phase", now)
		cmd, err := execution.NewCompletionTerminalCommand(
			"cmd-stale-phase", &execRow, json.RawMessage(`{"ok":true}`), principal, now,
		)
		if err != nil {
			t.Fatalf("NewCompletionTerminalCommand() error = %v", err)
		}
		reserved, inserted, err := globalDB.ReserveTerminalCommand(ctx, cmd)
		if err != nil || !inserted {
			t.Fatalf("ReserveTerminalCommand() = inserted:%t err:%v", inserted, err)
		}
		advanced, err := globalDB.AdvanceTerminalCommandPhase(
			ctx, reserved, execution.TerminalCommandPhaseStopRequested, now.Add(time.Second),
		)
		if err != nil {
			t.Fatalf("AdvanceTerminalCommandPhase() error = %v", err)
		}
		if err := globalDB.ReleaseTerminalCommand(ctx, reserved); !errors.Is(
			err, execution.ErrTerminalCommandInProgress,
		) {
			t.Fatalf("ReleaseTerminalCommand(stale) = %v, want ErrTerminalCommandInProgress", err)
		}

		svc := newExecutionServiceForTest(t, globalDB, func() time.Time { return now.Add(2 * time.Second) })
		daemonActor, err := actor.DeriveDaemonContext("boot-recovery", "daemon.boot")
		if err != nil {
			t.Fatalf("DeriveDaemonContext() error = %v", err)
		}
		if _, err := svc.RecoverTerminalCommandOnBoot(ctx, execution.TerminalRecoveryEvidence{
			ExecutionID: execRow.ID,
			SessionID:   execRow.SessionID,
			State:       "unknown",
			Disposition: execution.TerminalRecoveryAmbiguous,
		}, daemonActor); !errors.Is(err, execution.ErrTerminalCommandInProgress) {
			t.Fatalf("RecoverTerminalCommandOnBoot(ambiguous) = %v, want ErrTerminalCommandInProgress", err)
		}
		if err := globalDB.ReleaseTerminalCommand(ctx, advanced); err != nil {
			t.Fatalf("ReleaseTerminalCommand(advanced) error = %v", err)
		}
	})

	t.Run("Should project Loop node attention on needs_attention terminal command", func(t *testing.T) {
		t.Parallel()

		ctx := testutil.Context(t)
		globalDB := openTestGlobalDB(t)
		now := time.Date(2026, 7, 19, 12, 50, 0, 0, time.UTC)
		loopRun, execRow, principal := seedRunningWorkerExecutionForTerminalCommand(ctx, t, globalDB, "attn", now)
		svc := newExecutionServiceForTest(t, globalDB, func() time.Time { return now })
		cmd, err := execution.NewNeedsAttentionTerminalCommand(
			"cmd-attn-proj", &execRow, "subprocess unhealthy", principal, now,
		)
		if err != nil {
			t.Fatalf("NewNeedsAttentionTerminalCommand() error = %v", err)
		}
		settled, err := svc.ExecuteTerminalCommand(ctx, cmd)
		if err != nil {
			t.Fatalf("ExecuteTerminalCommand(needs_attention) error = %v", err)
		}
		if settled.Execution.Status != execution.StatusNeedsAttention {
			t.Fatalf("status = %q, want needs_attention", settled.Execution.Status)
		}
		var flag, reason string
		if err := globalDB.DB().QueryRowContext(
			ctx,
			`SELECT attention_flag, attention_reason FROM loop_node_controls WHERE loop_run_id = ? AND node_id = ?`,
			loopRun.ID, *execRow.NodeID,
		).Scan(&flag, &reason); err != nil {
			t.Fatalf("query loop_node_controls error = %v", err)
		}
		if flag != looppkg.AttentionWaitIntervention || reason != "subprocess unhealthy" {
			t.Fatalf(
				"node attention = (%q, %q), want (%q, %q)",
				flag, reason, looppkg.AttentionWaitIntervention, "subprocess unhealthy",
			)
		}
	})
}
