// Suite: tool process registry
// Invariant: persisted process ownership is reconciled without leaking or adopting prior-daemon work.
// Boundary IN: registry lifecycle, validation, interruption, and persisted checkpoints.
// Boundary OUT: operating-system process signaling, owned by procutil suites.
package toolruntime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/testutil"
)

func TestRegistryCheckpointsProcessLifecycle(t *testing.T) {
	t.Parallel()

	t.Run("Should checkpoint and complete one process lifecycle", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		store := NewMemoryStore()
		now := fixedClock(time.Date(2026, 4, 24, 10, 0, 0, 0, time.UTC))
		registry := NewRegistry(store, WithNow(now), WithDaemonPID(4242))

		handle, err := registry.Register(ctx, RegisterConfig{
			ID:      "proc-test",
			Source:  ProcessSourceHook,
			Owner:   ProcessOwner{SessionID: "sess-1", TurnID: "turn-1", HookName: "hook.alpha"},
			Command: "hook-runner",
			Args:    []string{"--secret-token=redacted-by-bound", "ok"},
			Cwd:     "/workspace",
		})
		if err != nil {
			t.Fatalf("Register() error = %v", err)
		}

		nextOwner := ProcessOwner{SessionID: "sess-1", TurnID: "turn-2", ToolCallID: "tool-1", HookName: "hook.alpha"}
		if err := handle.Checkpoint(ctx, ProcessCheckpoint{Owner: &nextOwner, Error: "running tool"}); err != nil {
			t.Fatalf("Checkpoint() error = %v", err)
		}
		exitCode := 7
		if err := handle.Complete(ctx, ProcessCompletion{ExitCode: &exitCode}); err != nil {
			t.Fatalf("Complete() error = %v", err)
		}

		records := listAllRecords(t, store)
		if got, want := len(records), 1; got != want {
			t.Fatalf("records = %d, want %d", got, want)
		}
		record := records[0]
		if record.ID != "proc-test" || record.State != ProcessStateCompleted {
			t.Fatalf("record = %#v, want completed proc-test", record)
		}
		if record.Owner.ToolCallID != "tool-1" || record.Owner.TurnID != "turn-2" {
			t.Fatalf("record.Owner = %#v, want updated owner", record.Owner)
		}
		if record.ExitCode == nil || *record.ExitCode != exitCode {
			t.Fatalf("record.ExitCode = %v, want %d", record.ExitCode, exitCode)
		}
		if record.StartedByPID != 4242 {
			t.Fatalf("record.StartedByPID = %d, want 4242", record.StartedByPID)
		}
		if record.CompletedAt == nil {
			t.Fatal("record.CompletedAt = nil, want completion timestamp")
		}
	})

	t.Run("Should checkpoint no secret of a command or its arguments", func(t *testing.T) {
		t.Parallel()

		const registered = "opaque-registered-credential"
		t.Cleanup(redact.RegisterDynamicSecret(registered))

		store := NewMemoryStore()
		if _, err := NewRegistry(store).Register(t.Context(), RegisterConfig{
			ID:      "proc-secrets",
			Source:  ProcessSourceTerminal,
			Owner:   ProcessOwner{SessionID: "sess-1"},
			Command: "DEPLOY_TOKEN=opaque-command-credential",
			Args: []string{
				"-H", "Authorization: Bearer opaque-header-credential",
				"-c", "export API_TOKEN=opaque-script-credential; make visible-target",
				"SERVICE_TOKEN=opaque-variable-credential",
				"-password", "opaque-flag-credential",
				"upload " + registered,
				strings.Repeat("x ", 118) + "API_TOKEN=opaque-credential-behind-the-size-bound",
			},
		}); err != nil {
			t.Fatalf("Register() error = %v", err)
		}

		record := listAllRecords(t, store)[0]
		persisted := strings.Join(append([]string{record.Command}, record.Args...), "\n")
		if strings.Contains(persisted, "opaque") {
			t.Fatalf("persisted command keeps a secret:\n%s", persisted)
		}
		if !strings.Contains(persisted, "make visible-target") {
			t.Fatalf("persisted command lost its harmless text:\n%s", persisted)
		}
	})
}

// Invariant: a process record keeps no credential of the command line.
func TestRegistryRedactsStoredArguments(t *testing.T) {
	t.Parallel()

	token := "glpat-" + strings.Repeat("a1", 10)
	store := NewMemoryStore()
	registry := NewRegistry(store, WithDaemonPID(4242))
	if _, err := registry.Register(t.Context(), RegisterConfig{
		ID: "proc-args", Source: ProcessSourceHook, Command: "curl",
		Owner: ProcessOwner{SessionID: "sess-1", TurnID: "turn-1", HookName: "hook.alpha"},
		Args: []string{
			"-H", "Authorization: Bearer opaque-value", "--passphrase", "opaque-value",
			strings.Repeat("x", maxCommandLength-10) + " " + token, "https://example.invalid/items",
		},
		Cwd: "/workspace",
	}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	args := listAllRecords(t, store)[0].Args
	stored := strings.Join(args, " ")
	if strings.Contains(stored, "opaque-value") || strings.Contains(stored, "glpat-") {
		t.Fatalf("stored arguments = %q, want no credential", stored)
	}
	if args[0] != "-H" || args[len(args)-1] != "https://example.invalid/items" {
		t.Fatalf("stored arguments = %q, want the harmless arguments", args)
	}
}

func TestRegistryRegisterValidatesPIDStartTime(t *testing.T) {
	t.Parallel()

	t.Run("Should reject PID backed registrations when start time cannot be observed", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		store := NewMemoryStore()
		registry := NewRegistry(store)
		_, err := registry.Register(ctx, RegisterConfig{
			ID:      "proc-missing-pid",
			Source:  ProcessSourceSubprocess,
			Owner:   ProcessOwner{SessionID: "sess-1"},
			PID:     999999999,
			Command: "missing",
		})
		if err == nil {
			t.Fatal("Register() error = nil, want start-time lookup failure")
		}
		if records := listAllRecords(t, store); len(records) != 0 {
			t.Fatalf("records = %#v, want none", records)
		}
	})
}

func TestRegistryCompletionPersistsBeforeRetiringActiveHandle(t *testing.T) {
	t.Parallel()

	t.Run("Should let a different process complete during a blocked durable update", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			store := &gatedUpdateStore{
				MemoryStore: NewMemoryStore(),
				release:     make(chan struct{}),
				waiting:     make(chan struct{}),
			}
			registry := NewRegistry(store)
			register := func(id string) *Handle {
				t.Helper()
				handle, err := registry.Register(
					t.Context(),
					RegisterConfig{ID: id, Source: ProcessSourceSubprocess, Owner: ProcessOwner{RunID: id}},
				)
				if err != nil {
					t.Fatal(err)
				}
				return handle
			}
			held, other := register("held"), register("other")
			done := make(chan error, 2)
			go func() { done <- held.Complete(t.Context(), ProcessCompletion{}) }()
			<-store.waiting
			waitCtx, cancel := context.WithCancel(t.Context())
			waiter := make(chan error, 1)
			go func() { waiter <- held.Checkpoint(waitCtx, ProcessCheckpoint{}) }()
			synctest.Wait()
			cancel()
			synctest.Wait()
			select {
			case err := <-waiter:
				if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "held") {
					t.Errorf("blocked checkpoint = %v, want cancellation for held", err)
				}
			default:
				t.Error("canceled checkpoint still holds a gate reference")
			}
			go func() { done <- other.Complete(t.Context(), ProcessCompletion{}) }()
			synctest.Wait()
			if len(done) != 1 {
				t.Error("an unrelated record was blocked")
			}
			close(store.release)
			for range 2 {
				if err := <-done; err != nil {
					t.Fatal(err)
				}
			}
			synctest.Wait()
			if len(registry.mutations) != 0 {
				t.Fatalf("retained gates: %d", len(registry.mutations))
			}
		})
	})
	// Invariant: unfinished cleanup remains recoverable, but a changed process
	// identity is never signaled. Owner: toolruntime registry lifecycle suite.
	for _, mode := range []string{"live retry", "boot retry", "stale identity", "periodic stale identity"} {
		t.Run("Should retain pending cleanup for "+mode, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			store := NewMemoryStore()
			interrupter := &recordingInterrupter{}
			valid := true
			options := []Option{
				WithVerifier(func(_ int, _ time.Time) bool { return valid }),
				WithInterrupter(interrupter),
			}
			registry := NewRegistry(store, options...)
			handle, err := registry.Register(ctx, RegisterConfig{
				ID: "pending-cleanup", Source: ProcessSourceSubprocess,
				Owner: ProcessOwner{RunID: "loop-cleanup"}, PID: 123, ProcessGroupID: 123,
				StartedAt: time.Date(2026, 4, 24, 9, 0, 0, 0, time.UTC),
				Interrupt: func(context.Context, ProcessRecord) error {
					t.Fatal("finished execution callback was retained")
					return nil
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			cleanupErr := errors.New("group cleanup failed")
			if err := handle.Complete(ctx, ProcessCompletion{
				Err: cleanupErr, ExitCode: new(3), CleanupPending: true,
			}); err != nil {
				t.Fatal(err)
			}
			record := listAllRecords(t, store)[0]
			if record.State != ProcessStateInterrupting || record.CompletedAt != nil ||
				record.Error != cleanupErr.Error() {
				t.Fatalf("pending record = %#v", record)
			}
			valid = !strings.Contains(mode, "stale identity")
			resolvedRegistry := registry
			switch mode {
			case "boot retry":
				resolvedRegistry = NewRegistry(store, options...)
				report, err := resolvedRegistry.ReconcileBoot(ctx)
				if err != nil || report.Interrupted != 1 {
					t.Fatalf("ReconcileBoot() = %#v, %v", report, err)
				}
			case "periodic stale identity":
				if err := registry.Reconcile(ctx); err != nil {
					t.Fatal(err)
				}
			default:
				if _, err := registry.Interrupt(ctx, InterruptScope{ProcessID: handle.ID()}); err != nil {
					t.Fatal(err)
				}
			}
			record = listAllRecords(t, store)[0]
			wantState, wantCalls := ProcessStateInterrupted, 1
			if !valid {
				wantState, wantCalls = ProcessStateStale, 0
			}
			if record.State != wantState || record.CompletedAt == nil || interrupter.calls != wantCalls {
				t.Fatalf(
					"resolved record = %#v, signals = %d; want %q, %d",
					record,
					interrupter.calls,
					wantState,
					wantCalls,
				)
			}
			if !strings.Contains(record.Error, cleanupErr.Error()) || record.ExitCode == nil || *record.ExitCode != 3 {
				t.Fatalf("recovery erased execution evidence: %#v", record)
			}
			resolvedRegistry.mu.RLock()
			retained := len(resolvedRegistry.active)
			resolvedRegistry.mu.RUnlock()
			if retained != 0 {
				t.Fatalf("retired process handles = %d, want none after terminal cleanup", retained)
			}
		})
	}

	t.Run("Should allow completion retry after transient store update failure", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		store := &failOnceUpdateStore{
			MemoryStore: NewMemoryStore(),
			err:         errors.New("update failed"),
		}
		registry := NewRegistry(store)
		handle, err := registry.Register(ctx, RegisterConfig{
			ID:     "proc-retry-complete",
			Source: ProcessSourceHook,
			Owner:  ProcessOwner{HookName: "hook.retry"},
		})
		if err != nil {
			t.Fatalf("Register() error = %v", err)
		}

		if err := handle.Complete(ctx, ProcessCompletion{}); !errors.Is(err, store.err) {
			t.Fatalf("Complete(first) error = %v, want %v", err, store.err)
		}
		records := listAllRecords(t, store.MemoryStore)
		if got, want := records[0].State, ProcessStateRunning; got != want {
			t.Fatalf("state after failed Complete() = %q, want %q", got, want)
		}

		if err := handle.Complete(ctx, ProcessCompletion{}); err != nil {
			t.Fatalf("Complete(retry) error = %v", err)
		}
		records = listAllRecords(t, store.MemoryStore)
		if got, want := records[0].State, ProcessStateCompleted; got != want {
			t.Fatalf("state after retry Complete() = %q, want %q", got, want)
		}
		if records[0].CompletedAt == nil {
			t.Fatal("CompletedAt after retry Complete() = nil, want timestamp")
		}
	})

	t.Run("Should settle a process whose record left with its deleted session", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		registry := NewRegistry(&failOnceUpdateStore{MemoryStore: NewMemoryStore(), err: ErrProcessNotFound})
		handle, err := registry.Register(ctx, RegisterConfig{
			ID:     "proc-deleted-session",
			Source: ProcessSourceTerminal,
			Owner:  ProcessOwner{SessionID: "sess-deleted"},
		})
		if err != nil {
			t.Fatalf("Register() error = %v", err)
		}
		if err := handle.Complete(ctx, ProcessCompletion{}); err != nil {
			t.Fatalf("Complete(deleted record) error = %v, want nil", err)
		}
		if live := registry.SessionProcessObservations(); len(live) != 0 {
			t.Fatalf("live processes after completion = %#v, want none", live)
		}
	})
}

func TestMemoryStoreProcessStateUpdateContract(t *testing.T) {
	t.Parallel()

	t.Run("Should reject state updates for missing records", func(t *testing.T) {
		t.Parallel()

		store := NewMemoryStore()
		err := store.UpdateProcessRecordState(t.Context(), ProcessStateUpdate{
			ID:        "proc-missing",
			State:     ProcessStateCompleted,
			UpdatedAt: time.Date(2026, 4, 24, 11, 0, 0, 0, time.UTC),
		})
		if !errors.Is(err, ErrProcessNotFound) {
			t.Fatalf("UpdateProcessRecordState(missing) error = %v, want ErrProcessNotFound", err)
		}
		if records := listAllRecords(t, store); len(records) != 0 {
			t.Fatalf("records = %#v, want none", records)
		}
	})
}

func TestRegistryReconcileBootRetiresPersistedPriorDaemonProcesses(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should interrupt valid records and mark invalid records stale regardless of starter PID",
		func(t *testing.T) {
			t.Parallel()

			ctx := t.Context()
			store := NewMemoryStore()
			startedAt := time.Date(2026, 4, 24, 9, 30, 0, 0, time.UTC)
			for _, record := range []ProcessRecord{
				{
					ID:             "proc-prior-valid",
					Source:         ProcessSourceSubprocess,
					Owner:          ProcessOwner{SessionID: "sess-prior"},
					PID:            12345,
					ProcessGroupID: 12345,
					StartedAt:      startedAt,
					StartedByPID:   111,
					State:          ProcessStateRunning,
					CreatedAt:      startedAt,
					UpdatedAt:      startedAt,
				},
				{
					ID:             "proc-prior-stale",
					Source:         ProcessSourceSubprocess,
					Owner:          ProcessOwner{SessionID: "sess-stale"},
					PID:            22222,
					ProcessGroupID: 22222,
					StartedAt:      startedAt,
					StartedByPID:   111,
					State:          ProcessStateRunning,
					CreatedAt:      startedAt,
					UpdatedAt:      startedAt,
				},
				{
					ID:             "proc-prior-with-reused-daemon-pid",
					Source:         ProcessSourceSubprocess,
					Owner:          ProcessOwner{SessionID: "sess-prior-reused-pid"},
					PID:            33333,
					ProcessGroupID: 33333,
					StartedAt:      startedAt,
					StartedByPID:   4242,
					State:          ProcessStateRunning,
					CreatedAt:      startedAt,
					UpdatedAt:      startedAt,
				},
			} {
				if err := store.UpsertProcessRecord(ctx, record); err != nil {
					t.Fatalf("UpsertProcessRecord(%q) error = %v", record.ID, err)
				}
			}

			interrupter := &recordingInterrupter{}
			registry := NewRegistry(
				store,
				WithDaemonPID(4242),
				WithVerifier(func(pid int, got time.Time) bool {
					return (pid == 12345 || pid == 33333) && got.Equal(startedAt)
				}),
				WithInterrupter(interrupter),
			)
			report, err := registry.ReconcileBoot(ctx)
			if err != nil {
				t.Fatalf("ReconcileBoot() error = %v", err)
			}
			if report.Checked != 3 || report.Interrupted != 2 || report.Stale != 1 {
				t.Fatalf("ReconcileBoot() = %#v, want checked:3 interrupted:2 stale:1", report)
			}
			if interrupter.calls != 2 || len(interrupter.records) != 2 {
				t.Fatalf("interrupter records = %#v, want two valid prior records", interrupter.records)
			}
			states := make(map[string]ProcessRecord)
			for _, record := range listAllRecords(t, store) {
				states[record.ID] = record
			}
			if states["proc-prior-valid"].State != ProcessStateInterrupted ||
				states["proc-prior-valid"].CompletedAt == nil {
				t.Fatalf("valid prior record = %#v, want terminal interrupted state", states["proc-prior-valid"])
			}
			if states["proc-prior-stale"].State != ProcessStateStale ||
				states["proc-prior-stale"].CompletedAt == nil {
				t.Fatalf("stale prior record = %#v, want terminal stale state", states["proc-prior-stale"])
			}
			if states["proc-prior-with-reused-daemon-pid"].State != ProcessStateInterrupted ||
				states["proc-prior-with-reused-daemon-pid"].CompletedAt == nil {
				t.Fatalf(
					"reused daemon PID record = %#v, want terminal interrupted state",
					states["proc-prior-with-reused-daemon-pid"],
				)
			}
		},
	)

	t.Run("Should mark a process stale and continue when ownership is lost after validation", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		store := NewMemoryStore()
		startedAt := time.Date(2026, 4, 24, 9, 30, 0, 0, time.UTC)
		if err := store.UpsertProcessRecord(ctx, ProcessRecord{
			ID:           "proc-ownership-lost",
			Source:       ProcessSourceSubprocess,
			Owner:        ProcessOwner{SessionID: "sess-ownership-lost"},
			PID:          12345,
			StartedAt:    startedAt,
			StartedByPID: 111,
			State:        ProcessStateRunning,
			CreatedAt:    startedAt,
			UpdatedAt:    startedAt,
		}); err != nil {
			t.Fatalf("UpsertProcessRecord() error = %v", err)
		}

		interrupter := &recordingInterrupter{
			err: fmt.Errorf(
				"%w: process exited before signaling",
				ErrOwnershipValidationFailed,
			),
		}
		registry := NewRegistry(
			store,
			WithVerifier(func(pid int, got time.Time) bool {
				return pid == 12345 && got.Equal(startedAt)
			}),
			WithInterrupter(interrupter),
		)

		report, err := registry.ReconcileBoot(ctx)
		if err != nil {
			t.Fatalf("ReconcileBoot() error = %v, want nil", err)
		}
		if report.Checked != 1 || report.Interrupted != 0 || report.Stale != 1 {
			t.Fatalf("ReconcileBoot() = %#v, want checked:1 interrupted:0 stale:1", report)
		}
		if interrupter.calls != 1 {
			t.Fatalf("interrupter.calls = %d, want 1", interrupter.calls)
		}

		records := listAllRecords(t, store)
		if got, want := len(records), 1; got != want {
			t.Fatalf("records = %d, want %d", got, want)
		}
		if records[0].State != ProcessStateStale || records[0].CompletedAt == nil {
			t.Fatalf("record = %#v, want terminal stale state", records[0])
		}
	})

	t.Run("Should return interruption failures unrelated to ownership validation", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		store := NewMemoryStore()
		startedAt := time.Date(2026, 4, 24, 9, 30, 0, 0, time.UTC)
		if err := store.UpsertProcessRecord(ctx, ProcessRecord{
			ID:           "proc-interrupt-failure",
			Source:       ProcessSourceSubprocess,
			Owner:        ProcessOwner{SessionID: "sess-interrupt-failure"},
			PID:          12345,
			StartedAt:    startedAt,
			StartedByPID: 111,
			State:        ProcessStateRunning,
			CreatedAt:    startedAt,
			UpdatedAt:    startedAt,
		}); err != nil {
			t.Fatalf("UpsertProcessRecord() error = %v", err)
		}

		wantErr := errors.New("interrupt failed")
		registry := NewRegistry(
			store,
			WithVerifier(func(pid int, got time.Time) bool {
				return pid == 12345 && got.Equal(startedAt)
			}),
			WithInterrupter(&recordingInterrupter{err: wantErr}),
		)

		report, err := registry.ReconcileBoot(ctx)
		if !errors.Is(err, wantErr) {
			t.Fatalf("ReconcileBoot() error = %v, want %v", err, wantErr)
		}
		if report.Checked != 1 || report.Interrupted != 0 || report.Stale != 0 {
			t.Fatalf("ReconcileBoot() = %#v, want checked:1 interrupted:0 stale:0", report)
		}

		records := listAllRecords(t, store)
		if got, want := len(records), 1; got != want {
			t.Fatalf("records = %d, want %d", got, want)
		}
		if got, want := records[0].State, ProcessStateInterrupting; got != want {
			t.Fatalf("record.State = %q, want %q", got, want)
		}
	})
}

func TestRegistryScopedInterruptSignalsOnlyMatchingLiveRecord(t *testing.T) {
	t.Parallel()

	t.Run("Should keep run generation distinct from turn identity", func(t *testing.T) {
		t.Parallel()

		store := NewMemoryStore()
		registry := NewRegistry(store)
		signaled := make(map[string]int)
		for _, candidate := range []struct {
			id         string
			generation int64
		}{
			{id: "proc-generation-1", generation: 1},
			{id: "proc-generation-2", generation: 2},
		} {
			handle, err := registry.Register(t.Context(), RegisterConfig{
				ID: candidate.id, Source: ProcessSourceTerminal,
				Owner: ProcessOwner{
					SessionID: "sess-1", TurnID: "turn-1", RunID: "run-1", Generation: candidate.generation,
				},
				Interrupt: func(_ context.Context, record ProcessRecord) error {
					signaled[record.ID]++
					return nil
				},
			})
			if err != nil {
				t.Fatalf("Register(%s) error = %v", candidate.id, err)
			}
			t.Cleanup(func() {
				if err := handle.Complete(testutil.Context(t), ProcessCompletion{}); err != nil {
					t.Errorf("Complete(%s cleanup) error = %v", candidate.id, err)
				}
			})
		}

		report, err := registry.Interrupt(t.Context(), InterruptScope{
			SessionID: "sess-1", TurnID: "turn-1", RunID: "run-1", Generation: 2,
		})
		if err != nil {
			t.Fatalf("Interrupt(run generation 2) error = %v", err)
		}
		if report.Matched != 1 || report.Signaled != 1 ||
			signaled["proc-generation-1"] != 0 || signaled["proc-generation-2"] != 1 {
			t.Fatalf("Interrupt(run generation 2) = %#v signaled=%#v", report, signaled)
		}
	})

	t.Run("Should signal only matching live process records", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		store := NewMemoryStore()
		registry := NewRegistry(store)
		signaled := make(map[string]int)

		first, err := registry.Register(ctx, RegisterConfig{
			ID:     "proc-first",
			Source: ProcessSourceACPTerminal,
			Owner:  ProcessOwner{SessionID: "sess-1", TurnID: "turn-1", ToolCallID: "tool-a"},
			Interrupt: func(_ context.Context, record ProcessRecord) error {
				signaled[record.ID]++
				return nil
			},
		})
		if err != nil {
			t.Fatalf("Register(first) error = %v", err)
		}
		t.Cleanup(func() {
			if err := first.Complete(context.Background(), ProcessCompletion{}); err != nil {
				t.Fatalf("Complete(first cleanup) error = %v", err)
			}
		})

		second, err := registry.Register(ctx, RegisterConfig{
			ID:     "proc-second",
			Source: ProcessSourceACPTerminal,
			Owner:  ProcessOwner{SessionID: "sess-1", TurnID: "turn-1", ToolCallID: "tool-b"},
			Interrupt: func(_ context.Context, record ProcessRecord) error {
				signaled[record.ID]++
				return nil
			},
		})
		if err != nil {
			t.Fatalf("Register(second) error = %v", err)
		}
		t.Cleanup(func() {
			if err := second.Complete(context.Background(), ProcessCompletion{}); err != nil {
				t.Fatalf("Complete(second cleanup) error = %v", err)
			}
		})

		report, err := registry.Interrupt(
			ctx,
			InterruptScope{SessionID: "sess-1", TurnID: "turn-1", ToolCallID: "tool-b"},
		)
		if err != nil {
			t.Fatalf("Interrupt() error = %v", err)
		}
		if report.Matched != 1 || report.Signaled != 1 {
			t.Fatalf("Interrupt() = %#v, want one signaled match", report)
		}
		if signaled["proc-first"] != 0 || signaled["proc-second"] != 1 {
			t.Fatalf("signaled = %#v, want only proc-second", signaled)
		}

		records := listAllRecords(t, store)
		states := map[string]ProcessState{}
		for _, record := range records {
			states[record.ID] = record.State
		}
		if states["proc-first"] != ProcessStateRunning {
			t.Fatalf("proc-first state = %q, want running", states["proc-first"])
		}
		if states["proc-second"] != ProcessStateInterrupting {
			t.Fatalf("proc-second state = %q, want interrupting", states["proc-second"])
		}
	})
}

func TestRegistryInterruptDoesNotSignalRecoveredStalePID(t *testing.T) {
	t.Parallel()

	t.Run("Should mark recovered stale PIDs without signaling", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		store := NewMemoryStore()
		startedAt := time.Date(2026, 4, 24, 9, 0, 0, 0, time.UTC)
		if err := store.UpsertProcessRecord(ctx, ProcessRecord{
			ID:        "proc-stale",
			Source:    ProcessSourceSubprocess,
			Owner:     ProcessOwner{SessionID: "sess-stale"},
			PID:       22222,
			StartedAt: startedAt,
			State:     ProcessStateRunning,
			CreatedAt: startedAt,
			UpdatedAt: startedAt,
		}); err != nil {
			t.Fatalf("UpsertProcessRecord() error = %v", err)
		}

		interrupter := &recordingInterrupter{}
		registry := NewRegistry(
			store,
			WithVerifier(func(int, time.Time) bool { return false }),
			WithInterrupter(interrupter),
		)
		report, err := registry.Interrupt(ctx, InterruptScope{ProcessID: "proc-stale"})
		if err != nil {
			t.Fatalf("Interrupt() error = %v", err)
		}
		if report.Matched != 1 || report.Stale != 1 || report.Signaled != 0 {
			t.Fatalf("Interrupt() = %#v, want one stale unsignaled record", report)
		}
		if interrupter.calls != 0 {
			t.Fatalf("interrupter.calls = %d, want 0", interrupter.calls)
		}
		if got := listAllRecords(t, store)[0].State; got != ProcessStateStale {
			t.Fatalf("record.State = %q, want stale", got)
		}
	})
}

func TestRegistryInterruptPropagatesLiveCallbackError(t *testing.T) {
	t.Parallel()

	t.Run("Should return live callback errors", func(t *testing.T) {
		t.Parallel()

		ctx := t.Context()
		registry := NewRegistry(NewMemoryStore())
		wantErr := errors.New("interrupt failed")
		_, err := registry.Register(ctx, RegisterConfig{
			ID:     "proc-error",
			Source: ProcessSourceHook,
			Owner:  ProcessOwner{HookName: "hook.error"},
			Interrupt: func(context.Context, ProcessRecord) error {
				return wantErr
			},
		})
		if err != nil {
			t.Fatalf("Register() error = %v", err)
		}

		_, err = registry.Interrupt(ctx, InterruptScope{HookName: "hook.error"})
		if !errors.Is(err, wantErr) {
			t.Fatalf("Interrupt() error = %v, want %v", err, wantErr)
		}
	})
}

type gatedUpdateStore struct {
	*MemoryStore
	release chan struct{}
	waiting chan struct{}
}

func (s *gatedUpdateStore) UpdateProcessRecordState(ctx context.Context, update ProcessStateUpdate) error {
	if update.ID == "held" {
		close(s.waiting)
		<-s.release
	}
	return s.MemoryStore.UpdateProcessRecordState(ctx, update)
}

type failOnceUpdateStore struct {
	*MemoryStore
	err       error
	remaining int
}

func (s *failOnceUpdateStore) UpdateProcessRecordState(ctx context.Context, update ProcessStateUpdate) error {
	if s.remaining == 0 {
		s.remaining++
		return s.err
	}
	return s.MemoryStore.UpdateProcessRecordState(ctx, update)
}

type recordingInterrupter struct {
	calls   int
	records []ProcessRecord
	err     error
}

func (i *recordingInterrupter) InterruptProcess(_ context.Context, record ProcessRecord) error {
	i.calls++
	i.records = append(i.records, record)
	return i.err
}

func fixedClock(value time.Time) func() time.Time {
	return func() time.Time { return value }
}

func listAllRecords(t *testing.T, store *MemoryStore) []ProcessRecord {
	t.Helper()
	records, err := store.ListProcessRecords(t.Context(), ProcessQuery{})
	if err != nil {
		t.Fatalf("ListProcessRecords() error = %v", err)
	}
	return records
}

// Invariant: only registry reconciliation renews PID evidence; reads and checkpoint identity changes cannot do so.
// Owner: toolruntime; canonical registry lifecycle suite (UT-124).
func TestRegistryObservationsRequireFreshIdentityVerification(t *testing.T) {
	now := time.Date(2026, 9, 6, 0, 0, 0, 0, time.UTC)
	identityLive := true
	verifications := 0
	registry := NewRegistry(
		NewMemoryStore(),
		WithNow(func() time.Time { return now }),
		WithVerifier(func(int, time.Time) bool {
			verifications++
			return identityLive
		}),
	)
	handle, err := registry.Register(t.Context(), RegisterConfig{
		ID: "tool", Source: ProcessSourceACPTerminal, Owner: ProcessOwner{SessionID: "session"},
		PID: 1234, StartedAt: now.Add(-time.Minute), Command: "long-tool",
	})
	if err != nil {
		t.Fatal(err)
	}
	initial := registry.Observations("session")
	if len(initial) != 1 || !initial[0].VerifiedAt.Equal(now) {
		t.Fatalf("initial evidence = %#v", initial)
	}
	now = now.Add(3 * SweepInterval)
	for range 3 {
		observation := registry.Observations("session")
		if len(observation) != 1 || !observation[0].VerifiedAt.Equal(initial[0].VerifiedAt) {
			t.Fatal("read renewed evidence")
		}
	}
	if verifications != 1 {
		t.Fatalf("reads verified PID %d times", verifications)
	}
	if err := registry.Reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !registry.Observations("session")[0].VerifiedAt.Equal(now) {
		t.Fatal("reconciliation did not refresh identity")
	}
	if err := handle.Checkpoint(t.Context(), ProcessCheckpoint{PID: new(4567)}); err != nil {
		t.Fatal(err)
	}
	if !registry.Observations("session")[0].VerifiedAt.IsZero() {
		t.Fatal("new PID inherited old verification")
	}
	identityLive = false
	if err := registry.Reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(registry.Observations("session")) != 0 {
		t.Fatal("exited process still counts as work")
	}
}

// Invariant: an inspection of an old identity cannot retire its replacement.
// Owner: toolruntime; canonical registry lifecycle suite.
func TestRegistryReconcileFencesReplacedIdentity(t *testing.T) {
	t.Parallel()
	entered, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	now := time.Now().UTC()
	registry := NewRegistry(NewMemoryStore(), WithVerifier(func(_ int, _ time.Time) bool {
		if calls.Add(1) == 2 {
			close(entered)
			<-release
			return false
		}
		return true
	}))
	handle, err := registry.Register(t.Context(), RegisterConfig{ID: "tool", Source: ProcessSourceACPTerminal,
		Owner: ProcessOwner{SessionID: "session"}, PID: 1234, StartedAt: now, Command: "tool"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- registry.Reconcile(t.Context()) }()
	<-entered
	pid := 4567
	if err := handle.Checkpoint(t.Context(), ProcessCheckpoint{PID: &pid}); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	observations := registry.Observations("session")
	if len(observations) != 1 || observations[0].Record.PID != pid || !observations[0].VerifiedAt.IsZero() {
		t.Fatalf("replacement evidence = %#v", observations)
	}
	if err := registry.Reconcile(t.Context()); err != nil {
		t.Fatal(err)
	}
	if registry.Observations("session")[0].VerifiedAt.IsZero() {
		t.Fatal("replacement did not receive its own verification")
	}
}
