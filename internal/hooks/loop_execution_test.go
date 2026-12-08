package hooks

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestLoopExecutionHooks(t *testing.T) {
	t.Parallel()

	t.Run("Should dispatch pre_claim deny, criteria narrowing, and guard rejection", func(t *testing.T) {
		t.Parallel()

		minPriority := 5
		decls := []HookDecl{
			{
				Name:          "narrow-criteria",
				Event:         HookLoopExecutionPreClaim,
				Mode:          HookModeSync,
				HookPlacement: &HookPlacement{ProfileID: "profile-a"},
				ExecutorKind:  HookExecutorNative,
				Matcher:       HookMatcher{WorkspaceID: "ws-a"},
			},
			{
				Name:          "foreign-profile",
				Event:         HookLoopExecutionPreClaim,
				Mode:          HookModeSync,
				HookPlacement: &HookPlacement{ProfileID: "profile-b"},
				ExecutorKind:  HookExecutorNative,
				Matcher:       HookMatcher{WorkspaceID: "ws-a"},
			},
		}
		executors := map[string]Executor{
			"narrow-criteria": NewTypedNativeExecutor(
				func(
					_ context.Context,
					_ RegisteredHook,
					_ LoopExecutionPreClaimPayload,
				) (LoopExecutionPreClaimPatch, error) {
					return LoopExecutionPreClaimPatch{
						AddRequiredCapabilities: []string{"gpu"},
						PriorityMin:             &minPriority,
					}, nil
				},
			),
			"foreign-profile": NewTypedNativeExecutor(
				func(
					_ context.Context,
					_ RegisteredHook,
					_ LoopExecutionPreClaimPayload,
				) (LoopExecutionPreClaimPatch, error) {
					return LoopExecutionPreClaimPatch{
						ControlPatch: ControlPatch{Deny: true, DenyReason: "wrong profile"},
					}, nil
				},
			),
		}
		runtime := newTestHooks(t, WithNativeDeclarations(decls), WithExecutorResolver(testExecutorResolver(executors)))
		if err := runtime.Rebuild(t.Context()); err != nil {
			t.Fatalf("Rebuild() error = %v", err)
		}

		payload := LoopExecutionPreClaimPayload{
			PayloadBase: PayloadBase{
				Event:     HookLoopExecutionPreClaim,
				Timestamp: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
			},
			LoopExecutionClaimContext: LoopExecutionClaimContext{
				ProfileID:   "profile-a",
				WorkspaceID: "ws-a",
				ExecutionID: "exec-1",
				LoopRunID:   "lr-1",
				LoopName:    "delivery",
				NodeID:      "build",
				Kind:        "worker",
				Attempt:     1,
				SessionID:   "sess-1",
			},
			Criteria: LoopExecutionClaimCriteria{
				RequiredCapabilities: []string{"docker"},
				PriorityMin:          2,
			},
		}
		got, err := runtime.DispatchLoopExecutionPreClaim(t.Context(), payload)
		if err != nil {
			t.Fatalf("DispatchLoopExecutionPreClaim() error = %v", err)
		}
		if got.Denied {
			t.Fatalf("got.Denied = true, want false")
		}
		wantCaps := []string{"docker", "gpu"}
		if got.Criteria.PriorityMin != 5 || !reflect.DeepEqual(got.Criteria.RequiredCapabilities, wantCaps) {
			t.Fatalf("got.Criteria = %+v, want priority=5 capabilities=%v", got.Criteria, wantCaps)
		}
	})

	t.Run("Should observe all committed loop.execution lifecycle events", func(t *testing.T) {
		t.Parallel()

		at := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
		observed := make([]HookEvent, 0, 8)
		claimCtx := LoopExecutionClaimContext{
			ProfileID:   "profile-a",
			WorkspaceID: "ws-a",
			ExecutionID: "exec-1",
			LoopRunID:   "lr-1",
			LoopName:    "delivery",
			NodeID:      "build",
			Kind:        "worker",
			Attempt:     2,
			SessionID:   "sess-1",
			AgentName:   "coder",
			ActorKind:   "daemon",
			ActorID:     "loop-runtime",
			OriginKind:  "loop",
			OriginRef:   "lr-1",
		}
		matcher := HookMatcher{
			WorkspaceID: "ws-a",
			AgentName:   "coder",
			Autonomy:    &AutonomyMatcher{LoopRunID: "lr-1", NodeID: "build"},
		}
		newDecl := func(name string, event HookEvent) HookDecl {
			return HookDecl{
				Name:          name,
				Event:         event,
				Mode:          HookModeSync,
				HookPlacement: &HookPlacement{ProfileID: "profile-a"},
				ExecutorKind:  HookExecutorNative,
				Matcher:       matcher,
			}
		}
		decls := []HookDecl{
			newDecl("on-enqueued", HookLoopExecutionEnqueued),
			newDecl("on-claimed", HookLoopExecutionClaimed),
			newDecl("on-extended", HookLoopExecutionLeaseExtended),
			newDecl("on-expired", HookLoopExecutionLeaseExpired),
			newDecl("on-recovered", HookLoopExecutionLeaseRecovered),
			newDecl("on-released", HookLoopExecutionReleased),
			newDecl("on-completed", HookLoopExecutionCompleted),
			newDecl("on-failed", HookLoopExecutionFailed),
		}
		executors := map[string]Executor{
			"on-enqueued": NewTypedNativeExecutor(
				func(_ context.Context, h RegisteredHook, _ LoopExecutionEnqueuedPayload) (LoopObservationPatch, error) {
					observed = append(observed, h.Event)
					return LoopObservationPatch{}, nil
				},
			),
			"on-claimed": NewTypedNativeExecutor(
				func(_ context.Context, h RegisteredHook, _ LoopExecutionClaimedPayload) (LoopObservationPatch, error) {
					observed = append(observed, h.Event)
					return LoopObservationPatch{}, nil
				},
			),
			"on-extended": NewTypedNativeExecutor(
				func(
					_ context.Context,
					h RegisteredHook,
					_ LoopExecutionLeaseExtendedPayload,
				) (LoopObservationPatch, error) {
					observed = append(observed, h.Event)
					return LoopObservationPatch{}, nil
				},
			),
			"on-expired": NewTypedNativeExecutor(
				func(
					_ context.Context,
					h RegisteredHook,
					_ LoopExecutionLeaseExpiredPayload,
				) (LoopObservationPatch, error) {
					observed = append(observed, h.Event)
					return LoopObservationPatch{}, nil
				},
			),
			"on-recovered": NewTypedNativeExecutor(
				func(
					_ context.Context,
					h RegisteredHook,
					_ LoopExecutionLeaseRecoveredPayload,
				) (LoopObservationPatch, error) {
					observed = append(observed, h.Event)
					return LoopObservationPatch{}, nil
				},
			),
			"on-released": NewTypedNativeExecutor(
				func(_ context.Context, h RegisteredHook, _ LoopExecutionReleasedPayload) (LoopObservationPatch, error) {
					observed = append(observed, h.Event)
					return LoopObservationPatch{}, nil
				},
			),
			"on-completed": NewTypedNativeExecutor(
				func(_ context.Context, h RegisteredHook, _ LoopExecutionTerminalPayload) (LoopObservationPatch, error) {
					observed = append(observed, h.Event)
					return LoopObservationPatch{}, nil
				},
			),
			"on-failed": NewTypedNativeExecutor(
				func(_ context.Context, h RegisteredHook, _ LoopExecutionTerminalPayload) (LoopObservationPatch, error) {
					observed = append(observed, h.Event)
					return LoopObservationPatch{}, nil
				},
			),
		}
		runtime := newTestHooks(t, WithNativeDeclarations(decls), WithExecutorResolver(testExecutorResolver(executors)))
		if err := runtime.Rebuild(t.Context()); err != nil {
			t.Fatalf("Rebuild() error = %v", err)
		}

		if _, err := runtime.DispatchLoopExecutionEnqueued(t.Context(), LoopExecutionEnqueuedPayload{
			PayloadBase:               PayloadBase{Event: HookLoopExecutionEnqueued, Timestamp: at},
			LoopExecutionClaimContext: claimCtx,
			QueuedAt:                  at,
		}); err != nil {
			t.Fatalf("DispatchLoopExecutionEnqueued() error = %v", err)
		}
		if _, err := runtime.DispatchLoopExecutionClaimed(t.Context(), LoopExecutionClaimedPayload{
			PayloadBase:               PayloadBase{Event: HookLoopExecutionClaimed, Timestamp: at},
			LoopExecutionClaimContext: claimCtx,
			ClaimedAt:                 at,
			LeaseUntil:                at.Add(time.Minute),
		}); err != nil {
			t.Fatalf("DispatchLoopExecutionClaimed() error = %v", err)
		}
		if _, err := runtime.DispatchLoopExecutionLeaseExtended(t.Context(), LoopExecutionLeaseExtendedPayload{
			PayloadBase: PayloadBase{Event: HookLoopExecutionLeaseExtended, Timestamp: at},
			ProfileID:   claimCtx.ProfileID,
			WorkspaceID: claimCtx.WorkspaceID,
			ExecutionID: claimCtx.ExecutionID,
			LoopRunID:   claimCtx.LoopRunID,
			LoopName:    claimCtx.LoopName,
			NodeID:      claimCtx.NodeID,
			Kind:        claimCtx.Kind,
			Attempt:     claimCtx.Attempt,
			SessionID:   claimCtx.SessionID,
			AgentName:   claimCtx.AgentName,
			Status:      "running",
			LeaseUntil:  at.Add(2 * time.Minute),
			TokensUsed:  512,
		}); err != nil {
			t.Fatalf("DispatchLoopExecutionLeaseExtended() error = %v", err)
		}
		if _, err := runtime.DispatchLoopExecutionLeaseExpired(t.Context(), LoopExecutionLeaseExpiredPayload{
			PayloadBase:               PayloadBase{Event: HookLoopExecutionLeaseExpired, Timestamp: at},
			LoopExecutionClaimContext: claimCtx,
			Status:                    "queued",
			PreviousStatus:            "running",
			PreviousSessionID:         claimCtx.SessionID,
			PreviousLeaseUntil:        at,
			ExpiredAt:                 at,
			RecoveryCount:             1,
			Reason:                    "lease_expired",
		}); err != nil {
			t.Fatalf("DispatchLoopExecutionLeaseExpired() error = %v", err)
		}
		if _, err := runtime.DispatchLoopExecutionLeaseRecovered(t.Context(), LoopExecutionLeaseRecoveredPayload{
			PayloadBase:               PayloadBase{Event: HookLoopExecutionLeaseRecovered, Timestamp: at},
			LoopExecutionClaimContext: claimCtx,
			Status:                    "queued",
			PreviousStatus:            "running",
			PreviousSessionID:         claimCtx.SessionID,
			PreviousLeaseUntil:        at,
			RecoveredAt:               at,
			RecoveryAction:            "requeue",
			RecoveryReason:            "lease_expired",
			RecoveryCount:             1,
		}); err != nil {
			t.Fatalf("DispatchLoopExecutionLeaseRecovered() error = %v", err)
		}
		if _, err := runtime.DispatchLoopExecutionReleased(t.Context(), LoopExecutionReleasedPayload{
			PayloadBase:               PayloadBase{Event: HookLoopExecutionReleased, Timestamp: at},
			LoopExecutionClaimContext: claimCtx,
			Status:                    "queued",
			PreviousStatus:            "running",
			PreviousLeaseUntil:        at.Add(time.Minute),
			Reason:                    "shutdown",
		}); err != nil {
			t.Fatalf("DispatchLoopExecutionReleased() error = %v", err)
		}
		terminal := LoopExecutionTerminalPayload{
			PayloadBase:     PayloadBase{Event: HookLoopExecutionCompleted, Timestamp: at},
			ProfileID:       claimCtx.ProfileID,
			WorkspaceID:     claimCtx.WorkspaceID,
			ExecutionID:     claimCtx.ExecutionID,
			LoopRunID:       claimCtx.LoopRunID,
			LoopName:        claimCtx.LoopName,
			NodeID:          claimCtx.NodeID,
			Kind:            claimCtx.Kind,
			Attempt:         claimCtx.Attempt,
			SessionID:       claimCtx.SessionID,
			AgentName:       claimCtx.AgentName,
			Status:          "completed",
			TokensUsed:      1024,
			ActorKind:       claimCtx.ActorKind,
			ActorID:         claimCtx.ActorID,
			OriginKind:      claimCtx.OriginKind,
			OriginRef:       claimCtx.OriginRef,
			FailureMetadata: json.RawMessage(`{"kind":"none"}`),
		}
		if _, err := runtime.DispatchLoopExecutionCompleted(t.Context(), terminal); err != nil {
			t.Fatalf("DispatchLoopExecutionCompleted() error = %v", err)
		}
		terminal.Event = HookLoopExecutionFailed
		terminal.Status = "failed"
		terminal.Error = "verification failed"
		if _, err := runtime.DispatchLoopExecutionFailed(t.Context(), terminal); err != nil {
			t.Fatalf("DispatchLoopExecutionFailed() error = %v", err)
		}

		want := []HookEvent{
			HookLoopExecutionEnqueued,
			HookLoopExecutionClaimed,
			HookLoopExecutionLeaseExtended,
			HookLoopExecutionLeaseExpired,
			HookLoopExecutionLeaseRecovered,
			HookLoopExecutionReleased,
			HookLoopExecutionCompleted,
			HookLoopExecutionFailed,
		}
		if !reflect.DeepEqual(observed, want) {
			t.Fatalf("observed events = %v, want %v", observed, want)
		}
	})
}

func TestHookRetirementContracts(t *testing.T) {
	t.Parallel()

	t.Run("Should accept retired hook events in ValidateStored and reject unknown ones", func(t *testing.T) {
		t.Parallel()

		if err := HookEvent("task.run.completed").ValidateStored(); err != nil {
			t.Fatalf("ValidateStored(task.run.completed) error = %v", err)
		}
		if err := HookEvent("coordinator.spawned").ValidateStored(); err != nil {
			t.Fatalf("ValidateStored(coordinator.spawned) error = %v", err)
		}
		if err := HookEvent("unknown.hook.event").ValidateStored(); err == nil {
			t.Fatal("ValidateStored(unknown) error = nil, want non-nil")
		}
	})

	t.Run("Should expose structured hook_event_retired error and retired matcher detection", func(t *testing.T) {
		t.Parallel()

		err := &RetiredHookEventError{Event: "task.run.pre_claim", Replacement: "loop.execution.pre_claim"}
		if !errors.Is(err, ErrHookEventRetired) || err.Code() != ErrCodeHookEventRetired {
			t.Fatalf("RetiredHookEventError = %v (code=%q), want %q", err, err.Code(), ErrCodeHookEventRetired)
		}
		if !strings.Contains(err.Error(), "v0.9.0") || !strings.Contains(err.Error(), "loop.execution.pre_claim") {
			t.Fatalf("RetiredHookEventError.Error() = %q, want version and replacement", err.Error())
		}

		fields := RetiredMatcherFields(HookMatcher{
			Autonomy: &AutonomyMatcher{
				TaskID:               "t-1",
				RunID:                "r-1",
				WorkflowID:           "wf-1",
				CoordinatorSessionID: "sess-coord",
				LoopRunID:            "lr-1",
			},
		})
		want := []string{"task_id", "run_id", "workflow_id", "coordinator_session_id"}
		if !reflect.DeepEqual(fields, want) {
			t.Fatalf("RetiredMatcherFields() = %v, want %v", fields, want)
		}
	})
}
