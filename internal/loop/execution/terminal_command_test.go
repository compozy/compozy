package execution

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/hooks"
)

type recordingStopper struct {
	calls []struct {
		sessionID string
		reason    StopReason
	}
	err error
}

func (s *recordingStopper) StopExecutionSession(
	_ context.Context,
	sessionID string,
	reason StopReason,
) error {
	s.calls = append(s.calls, struct {
		sessionID string
		reason    StopReason
	}{sessionID: sessionID, reason: reason})
	return s.err
}

func TestTerminalCommandLifecycle(t *testing.T) {
	t.Parallel()

	t.Run("Should round-trip persisted records, enforce phase order, and compare semantic intent", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
		principal := mustDaemonActor(t)
		rawToken, err := actor.NewClaimToken()
		if err != nil {
			t.Fatalf("NewClaimToken() error = %v", err)
		}
		tokenHash, err := actor.ClaimTokenHash(rawToken)
		if err != nil {
			t.Fatalf("ClaimTokenHash() error = %v", err)
		}
		exec := Execution{
			ID: "exec-tc-1", ProfileID: "profile-a", WorkspaceID: "ws-1", LoopRunID: "run-1",
			Kind: KindWorker, Status: StatusRunning, SessionID: "sess-tc-1",
			ClaimTokenHash: tokenHash, LeaseUntil: now.Add(time.Minute),
		}
		cmd, err := NewCompletionTerminalCommand("cmd-1", &exec, json.RawMessage(`{"ok":true}`), principal, now)
		if err != nil {
			t.Fatalf("NewCompletionTerminalCommand() error = %v", err)
		}
		if !cmd.StopRequired() || cmd.Phase() != TerminalCommandPhaseAdmitted {
			t.Fatalf("cmd stop=%t phase=%q, want stop=true phase=admitted", cmd.StopRequired(), cmd.Phase())
		}
		rec, err := cmd.Record()
		if err != nil {
			t.Fatalf("Record() error = %v", err)
		}
		restored, err := RestoreTerminalCommand(rec)
		if err != nil {
			t.Fatalf("RestoreTerminalCommand() error = %v", err)
		}
		if !restored.SameIntent(cmd) {
			t.Fatal("RestoreTerminalCommand().SameIntent() = false, want true")
		}
		// Skipping stop_requested -> stop_confirmed directly must fail.
		if _, err := cmd.Advance(TerminalCommandPhaseStopConfirmed, now.Add(time.Second)); !errors.Is(
			err,
			ErrInvalidStatusTransition,
		) {
			t.Fatalf("Advance(admitted -> stop_confirmed) error = %v, want ErrInvalidStatusTransition", err)
		}
		req, err := cmd.Advance(TerminalCommandPhaseStopRequested, now.Add(time.Second))
		if err != nil {
			t.Fatalf("Advance(stop_requested) error = %v", err)
		}
		confirmed, err := req.Advance(TerminalCommandPhaseStopConfirmed, now.Add(2*time.Second))
		if err != nil || confirmed.Phase() != TerminalCommandPhaseStopConfirmed {
			t.Fatalf("Advance(stop_confirmed) = %q, %v", confirmed.Phase(), err)
		}
	})

	t.Run("Should stop bound session, consume terminal command, and reject conflicting intent", func(t *testing.T) {
		t.Parallel()

		store := newInMemoryStore()
		clock := newTestClock(time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))
		stopper := &recordingStopper{}
		hookSink := &recordingHooks{}
		svc, err := NewService(
			WithStore(store),
			WithClock(clock.now),
			WithSessionStopper(stopper),
			WithHookDispatcher(hookSink),
		)
		if err != nil {
			t.Fatalf("NewService() error = %v", err)
		}
		principal := mustDaemonActor(t)
		res := workerReservation("exec-tc-run", clock.now())
		if _, err := svc.Reserve(t.Context(), res, principal); err != nil {
			t.Fatalf("Reserve() error = %v", err)
		}
		claim, err := svc.Claim(t.Context(), ClaimRequest{
			Key: res.Key, CellEpoch: 1, LeaseDuration: time.Minute,
		}, principal)
		if err != nil {
			t.Fatalf("Claim() error = %v", err)
		}
		fence := Fence{Key: res.Key, ClaimToken: claim.ClaimToken, CellEpoch: 1}
		if _, err := svc.StartAction(t.Context(), fence, principal); err != nil {
			t.Fatalf("StartAction() error = %v", err)
		}
		if err := svc.BindSession(t.Context(), fence, "sess-stop-1"); err != nil {
			t.Fatalf("BindSession() error = %v", err)
		}
		exec, err := svc.GetExecution(t.Context(), res.ExecutionID)
		if err != nil {
			t.Fatalf("GetExecution() error = %v", err)
		}
		cmd, err := NewFailureTerminalCommand(
			"cmd-fail-1",
			&exec,
			Failure{Error: "worker crashed"},
			principal,
			clock.now(),
			true,
			&RecoveryAudit{
				Action:            BootRecoveryFail,
				Reason:            "session_unresponsive",
				StopRequired:      true,
				PreviousStatus:    StatusRunning,
				PreviousSessionID: "sess-stop-1",
			},
		)
		if err != nil {
			t.Fatalf("NewFailureTerminalCommand() error = %v", err)
		}

		// Execute succeeds: stops session with StopReasonRecovery, settles failed, emits failed + lease_recovered.
		settlement, err := svc.ExecuteTerminalCommand(t.Context(), cmd)
		if err != nil || settlement.Execution.Status != StatusFailed {
			t.Fatalf("ExecuteTerminalCommand() = %#v, %v; want failed", settlement, err)
		}
		if len(stopper.calls) != 1 ||
			stopper.calls[0].sessionID != "sess-stop-1" ||
			stopper.calls[0].reason != StopReasonRecovery {
			t.Fatalf("stopper calls = %#v, want 1 recovery stop for sess-stop-1", stopper.calls)
		}
		sawFailed, sawRecovered := false, false
		for _, ev := range hookSink.events {
			if ev == hooks.HookLoopExecutionFailed {
				sawFailed = true
			}
			if ev == hooks.HookLoopExecutionLeaseRecovered {
				sawRecovered = true
			}
		}
		if !sawFailed || !sawRecovered {
			t.Fatalf("hook events = %v, want failed and lease_recovered", hookSink.events)
		}
	})

	t.Run(
		"Should replay pending terminal commands on boot and reject ambiguous or mismatched evidence",
		func(t *testing.T) {
			t.Parallel()

			store := newInMemoryStore()
			clock := newTestClock(time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))
			stopper := &recordingStopper{}
			svc, err := NewService(WithStore(store), WithClock(clock.now), WithSessionStopper(stopper))
			if err != nil {
				t.Fatalf("NewService() error = %v", err)
			}
			principal := mustDaemonActor(t)
			res := workerReservation("exec-tc-boot", clock.now())
			if _, err := svc.Reserve(t.Context(), res, principal); err != nil {
				t.Fatalf("Reserve() error = %v", err)
			}
			claim, err := svc.Claim(t.Context(), ClaimRequest{
				Key: res.Key, CellEpoch: 1, LeaseDuration: time.Minute,
			}, principal)
			if err != nil {
				t.Fatalf("Claim() error = %v", err)
			}
			fence := Fence{Key: res.Key, ClaimToken: claim.ClaimToken, CellEpoch: 1}
			if _, err := svc.StartAction(t.Context(), fence, principal); err != nil {
				t.Fatalf("StartAction() error = %v", err)
			}
			if err := svc.BindSession(t.Context(), fence, "sess-boot-tc"); err != nil {
				t.Fatalf("BindSession() error = %v", err)
			}
			exec, err := svc.GetExecution(t.Context(), res.ExecutionID)
			if err != nil {
				t.Fatalf("GetExecution() error = %v", err)
			}
			cmd, err := NewCancellationTerminalCommand(
				"cmd-cancel-boot",
				&exec,
				CancellationIntent{Reason: "operator cancel"},
				principal,
				clock.now(),
			)
			if err != nil {
				t.Fatalf("NewCancellationTerminalCommand() error = %v", err)
			}
			if _, _, err := store.ReserveTerminalCommand(t.Context(), cmd); err != nil {
				t.Fatalf("ReserveTerminalCommand() error = %v", err)
			}

			// Conflicting intent is rejected.
			otherCmd, err := NewNeedsAttentionTerminalCommand(
				"cmd-other", &exec, "needs review", principal, clock.now(),
			)
			if err != nil {
				t.Fatalf("NewNeedsAttentionTerminalCommand() error = %v", err)
			}
			if _, err := svc.ExecuteTerminalCommand(t.Context(), otherCmd); !errors.Is(
				err,
				ErrTerminalCommandInProgress,
			) {
				t.Fatalf("ExecuteTerminalCommand(conflicting) error = %v, want ErrTerminalCommandInProgress", err)
			}

			pending, err := svc.ListPendingTerminalCommands(t.Context(), principal)
			if err != nil || len(pending) != 1 || pending[0].ExecutionID != res.ExecutionID {
				t.Fatalf("ListPendingTerminalCommands() = %#v, %v", pending, err)
			}

			// Mismatched session rejected.
			if _, err := svc.RecoverTerminalCommandOnBoot(t.Context(), TerminalRecoveryEvidence{
				ExecutionID: res.ExecutionID,
				SessionID:   "wrong-session",
				State:       "stopped",
				Disposition: TerminalRecoveryStopObserved,
			}, principal); !errors.Is(err, ErrInvalidStatusTransition) {
				t.Fatalf("RecoverTerminalCommandOnBoot(wrong session) error = %v, want ErrInvalidStatusTransition", err)
			}

			// Ambiguous evidence keeps command pending.
			if _, err := svc.RecoverTerminalCommandOnBoot(t.Context(), TerminalRecoveryEvidence{
				ExecutionID: res.ExecutionID,
				SessionID:   "sess-boot-tc",
				State:       "unknown",
				Disposition: TerminalRecoveryAmbiguous,
			}, principal); !errors.Is(err, ErrTerminalCommandInProgress) {
				t.Fatalf("RecoverTerminalCommandOnBoot(ambiguous) error = %v, want ErrTerminalCommandInProgress", err)
			}

			// Observed stop finishes settlement without invoking stopper.
			settled, err := svc.RecoverTerminalCommandOnBoot(t.Context(), TerminalRecoveryEvidence{
				ExecutionID: res.ExecutionID,
				SessionID:   "sess-boot-tc",
				State:       "stopped",
				Disposition: TerminalRecoveryStopObserved,
			}, principal)
			if err != nil || settled.Status != StatusCanceled {
				t.Fatalf("RecoverTerminalCommandOnBoot(stop_observed) = %#v, %v; want canceled", settled, err)
			}
			if len(stopper.calls) != 0 {
				t.Fatalf("stopper calls = %d, want 0 for observed-stop replay", len(stopper.calls))
			}
		})

	t.Run("Should retain normalized redacted terminal command intent and redact execution errors", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
		principal := mustDaemonActor(t)
		rawToken, err := actor.NewClaimToken()
		if err != nil {
			t.Fatalf("NewClaimToken() error = %v", err)
		}
		tokenHash, err := actor.ClaimTokenHash(rawToken)
		if err != nil {
			t.Fatalf("ClaimTokenHash() error = %v", err)
		}
		exec := Execution{
			ID: "exec-tc-redact", ProfileID: "profile-a", WorkspaceID: "ws-1", LoopRunID: "run-1",
			Kind: KindWorker, Status: StatusRunning, SessionID: "sess-tc-redact",
			ClaimTokenHash: tokenHash, LeaseUntil: now.Add(time.Minute),
			Error: "boom with " + rawToken,
		}
		recView := exec.ToRecord()
		if recView.Error == nil || strings.Contains(*recView.Error, rawToken) ||
			actor.ContainsRawClaimToken(*recView.Error) {
			t.Fatalf("ToRecord().Error = %v, want raw claim token redacted", recView.Error)
		}

		// Completion command with raw claim token inside result string retains redacted normalized JSON.
		rawResult := json.RawMessage(`{"summary":"leaked ` + rawToken + `"}`)
		cmd, err := NewCompletionTerminalCommand("cmd-redact-complete", &exec, rawResult, principal, now)
		if err != nil {
			t.Fatalf("NewCompletionTerminalCommand() error = %v", err)
		}
		persisted, err := cmd.Record()
		if err != nil {
			t.Fatalf("Record() error = %v", err)
		}
		if strings.Contains(string(persisted.IntentJSON), rawToken) ||
			actor.ContainsRawClaimToken(string(persisted.IntentJSON)) {
			t.Fatalf("persisted IntentJSON leaked raw claim token: %s", persisted.IntentJSON)
		}
		if strings.Contains(string(cmd.ResultPayload()), rawToken) {
			t.Fatalf("ResultPayload() leaked raw claim token: %s", cmd.ResultPayload())
		}

		// Cancellation metadata with raw claim token retains redacted normalized JSON.
		cancelCmd, err := NewCancellationTerminalCommand(
			"cmd-redact-cancel",
			&exec,
			CancellationIntent{
				Reason:   "cancel " + rawToken,
				Metadata: json.RawMessage(`{"note":"secret ` + rawToken + `"}`),
			},
			principal,
			now,
		)
		if err != nil {
			t.Fatalf("NewCancellationTerminalCommand() error = %v", err)
		}
		cancelRec, err := cancelCmd.Record()
		if err != nil {
			t.Fatalf("cancelCmd.Record() error = %v", err)
		}
		if strings.Contains(string(cancelRec.IntentJSON), rawToken) ||
			actor.ContainsRawClaimToken(string(cancelRec.IntentJSON)) {
			t.Fatalf("cancel IntentJSON leaked raw claim token: %s", cancelRec.IntentJSON)
		}

		// Explicit claim_token key in completion result is rejected.
		if _, err := NewCompletionTerminalCommand(
			"cmd-reject-field",
			&exec,
			json.RawMessage(`{"claim_token":"`+rawToken+`"}`),
			principal,
			now,
		); !errors.Is(err, ErrValidation) {
			t.Fatalf("NewCompletionTerminalCommand(claim_token field) error = %v, want ErrValidation", err)
		}
	})
}
