package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/procutil"
)

func TestOperationAcquisitionAndFencing(t *testing.T) {
	// A runtime restart can recover a dead executor after the swap and preserve the journal.
	t.Run("Should permit manual restart recovery after a restarting executor loses its lease", func(t *testing.T) {
		t.Parallel()
		store, paths, _ := newOperationTestStore(t)
		ctx := t.Context()
		request := operationTestRequest(testOperationNow)
		request.Holder.LeaseExpiresAt = testOperationNow.Add(time.Minute)
		operation, err := store.Acquire(ctx, request)
		if err != nil {
			t.Fatal(err)
		}
		running := DaemonIdentity{PID: 42, StartedAt: testOperationNow.Add(-time.Hour)}
		for _, phase := range []OperationPhase{PhaseDownloading, PhaseVerifying, PhaseSwapping, PhaseRestarting} {
			transition := Transition{
				Kind:    TransitionPhase,
				Actor:   ActorCLI,
				Target:  TargetRuntime,
				Phase:   phase,
				Percent: -1,
			}
			if phase == PhaseSwapping {
				transition.BackupPath = filepath.Join(paths.HomeDir, "runtime-backup")
			}
			if phase == PhaseRestarting {
				transition.RestartFrom = running
			}
			operation, err = store.Transition(
				ctx,
				operation.ID,
				request.Holder.ExecutorGeneration,
				operation.Revision,
				transition,
			)
			if err != nil {
				t.Fatalf("Transition(%s) error = %v", phase, err)
			}
		}
		signals := 0
		signal := func() error { signals++; return nil }
		if err := store.WithDaemonRestart(ctx, running, signal); !errors.Is(err, ErrOperationBlocked) || signals != 0 {
			t.Fatalf("manual restart with a live holder = %v, signals=%d, want blocked", err, signals)
		}
		store.now = func() time.Time { return request.Holder.LeaseExpiresAt }
		authorized := WithRestartExecutor(ctx, request.Holder.ExecutorGeneration)
		if err := store.WithDaemonRestart(
			authorized,
			running,
			signal,
		); !errors.Is(err, ErrExecutorFenced) ||
			signals != 0 {
			t.Fatalf("coordinator restart with an expired holder = %v, signals=%d, want fenced", err, signals)
		}
		if err := store.WithDaemonRestart(ctx, running, signal); err != nil || signals != 1 {
			t.Fatalf("manual restart with an expired holder = %v, signals=%d, want one signal", err, signals)
		}
		live, err := store.Read(ctx)
		if err != nil || live == nil || live.ID != operation.ID || live.Revision != operation.Revision ||
			live.Holder == nil || live.Holder.ExecutorGeneration != request.Holder.ExecutorGeneration {
			t.Fatalf("Read() after manual restart = %#v, %v, want unchanged recoverable operation", live, err)
		}
	})

	t.Run("Should publish one complete operation and block a competing acquisition", func(t *testing.T) {
		t.Parallel()

		store, paths, events := newOperationTestStore(t)
		request := operationTestRequest(testOperationNow)
		operation, err := store.Acquire(t.Context(), request)
		if err != nil {
			t.Fatalf("Acquire() error = %v", err)
		}
		if operation.Revision != 1 || operation.Runtime == nil || operation.Runtime.Digest != "sha256:runtime" {
			t.Fatalf("Acquire() operation = %#v, want complete revision 1 runtime identity", operation)
		}

		_, err = store.Acquire(t.Context(), request)
		blocked, blockedOK := errors.AsType[*BlockedError](err)
		if !blockedOK || blocked.Operation.ID != operation.ID {
			t.Fatalf("second Acquire() error = %v, want BlockedError for %q", err, operation.ID)
		}

		data, err := os.ReadFile(paths.UpdateOperationFile)
		if err != nil {
			t.Fatalf("ReadFile(operation) error = %v", err)
		}
		var persisted Operation
		if err := json.Unmarshal(data, &persisted); err != nil {
			t.Fatalf("Unmarshal(operation) error = %v", err)
		}
		if persisted.ID != operation.ID || len(events.snapshot()) != 2 {
			t.Fatalf("persisted/event contract = %#v/%#v, want acquired then blocked", persisted, events.snapshot())
		}
	})

	t.Run("Should reject stale revisions and expired executor generations", func(t *testing.T) {
		t.Parallel()

		store, _, _ := newOperationTestStore(t)
		operation, err := store.Acquire(t.Context(), operationTestRequest(testOperationNow))
		if err != nil {
			t.Fatalf("Acquire() error = %v", err)
		}
		transition := Transition{
			Kind:    TransitionPhase,
			Actor:   ActorCLI,
			Target:  TargetRuntime,
			Phase:   PhaseDownloading,
			Percent: 0,
		}
		_, err = store.Transition(t.Context(), operation.ID, "generation-1", operation.Revision+1, transition)
		if !errors.Is(err, ErrOperationConflict) {
			t.Fatalf("Transition(stale revision) error = %v, want ErrOperationConflict", err)
		}
		_, err = store.Transition(t.Context(), operation.ID, "generation-2", operation.Revision, transition)
		if !errors.Is(err, ErrExecutorFenced) {
			t.Fatalf("Transition(stale generation) error = %v, want ErrExecutorFenced", err)
		}
	})

	t.Run("Should reject trailing and oversized operation journals", func(t *testing.T) {
		t.Parallel()

		store, paths, _ := newOperationTestStore(t)
		if _, err := store.Acquire(t.Context(), operationTestRequest(testOperationNow)); err != nil {
			t.Fatalf("Acquire() error = %v", err)
		}
		valid, err := os.ReadFile(paths.UpdateOperationFile)
		if err != nil {
			t.Fatalf("ReadFile(operation) error = %v", err)
		}
		if err := os.WriteFile(paths.UpdateOperationFile, append(valid, []byte("{}")...), 0o600); err != nil {
			t.Fatalf("WriteFile(trailing operation) error = %v", err)
		}
		if _, err := store.Read(t.Context()); err == nil || !strings.Contains(err.Error(), "multiple JSON values") {
			t.Fatalf("Read(trailing operation) error = %v, want trailing-value refusal", err)
		}
		if err := os.WriteFile(
			paths.UpdateOperationFile,
			bytes.Repeat([]byte("x"), int(maxOperationBytes+1)),
			0o600,
		); err != nil {
			t.Fatalf("WriteFile(oversized operation) error = %v", err)
		}
		if _, err := store.Read(t.Context()); err == nil || !strings.Contains(err.Error(), "limit is") {
			t.Fatalf("Read(oversized operation) error = %v, want size-limit refusal", err)
		}
	})

	t.Run("Should reject a journal whose target state is missing", func(t *testing.T) {
		t.Parallel()

		store, paths, _ := newOperationTestStore(t)
		operation, err := store.Acquire(t.Context(), operationTestRequest(testOperationNow))
		if err != nil {
			t.Fatalf("Acquire() error = %v", err)
		}
		operation.Runtime = nil
		data, err := json.Marshal(operation)
		if err != nil {
			t.Fatalf("Marshal(operation) error = %v", err)
		}
		if err := os.WriteFile(paths.UpdateOperationFile, data, 0o600); err != nil {
			t.Fatalf("WriteFile(operation) error = %v", err)
		}
		if _, err := store.Read(t.Context()); err == nil ||
			!strings.Contains(err.Error(), "target state does not match") {
			t.Fatalf("Read(incomplete operation) error = %v, want target-state refusal", err)
		}
	})
}

func TestOperationDormancyAndArchive(t *testing.T) {
	t.Run(
		"Should retain a live applying installer past its deadline until its process identity is gone",
		func(t *testing.T) {
			t.Parallel()
			store, _, _ := newOperationTestStore(t)
			store.holderLive = holderProcessIsLive
			request := operationTestRequest(testOperationNow)
			request.Targets = []Target{TargetApp}
			request.Runtime = nil
			started, err := procutil.StartedAt(os.Getpid())
			if err != nil {
				t.Fatal(err)
			}
			request.Holder.PID = os.Getpid()
			request.Holder.PIDStartTime = started
			token, err := procutil.ProcessToken(os.Getpid())
			if err != nil {
				t.Fatal(err)
			}
			request.Holder.ProcessToken = token
			if token != "" {
				request.Holder.PIDStartTime = started.Add(-24 * time.Hour)
			}
			request.Holder.LeaseExpiresAt = request.Deadline.Add(time.Minute)
			operation, err := store.Acquire(t.Context(), request)
			if err != nil {
				t.Fatal(err)
			}
			operation.App.Phase = PhaseApplying
			if err := store.replaceUnlocked(operation); err != nil {
				t.Fatal(err)
			}
			store.now = func() time.Time { return request.Deadline }
			live, err := store.Read(t.Context())
			if err != nil || live == nil || live.ID != operation.ID || live.App.Phase != PhaseApplying {
				t.Fatalf("live installer = %#v, %v", live, err)
			}
			if err := store.Fence(
				t.Context(),
				operation.ID,
				operation.Holder.ExecutorGeneration,
				operation.Revision,
			); err != nil {
				t.Fatalf("live installer fence = %v", err)
			}
			competing := request
			competing.Holder.ExecutorGeneration = "competing-installer"
			if _, err := store.Acquire(t.Context(), competing); !errors.Is(err, ErrOperationBlocked) {
				t.Fatalf("competing acquisition = %v", err)
			}
			operation.Holder.LeaseExpiresAt = request.Deadline.Add(-time.Second)
			if err := store.replaceUnlocked(operation); err != nil {
				t.Fatal(err)
			}
			if live, err := store.Read(t.Context()); err != nil || live == nil {
				t.Fatalf("live process with expired lease = %#v, %v", live, err)
			}
			operation.Holder.PIDStartTime = started.Add(-time.Hour)
			if operation.Holder.ProcessToken != "" {
				operation.Holder.ProcessToken += "0"
			}
			if err := store.replaceUnlocked(operation); err != nil {
				t.Fatal(err)
			}
			if live, err := store.Read(t.Context()); err != nil || live != nil {
				t.Fatalf("replaced holder = %#v, %v", live, err)
			}
			archived, err := store.ReadArchived(t.Context(), operation.ID)
			if err != nil || archived == nil || archived.App.Phase != PhaseFailed || archived.Holder != nil {
				t.Fatalf("settled installer = %#v, %v", archived, err)
			}
		},
	)
	t.Run("Should archive expired app phases without a new executor", func(t *testing.T) {
		t.Parallel()
		for _, phase := range []OperationPhase{PhasePending, PhaseStaged, PhaseApplying} {
			t.Run("Should settle "+string(phase), func(t *testing.T) {
				t.Parallel()
				store, _, _ := newOperationTestStore(t)
				request := operationTestRequest(testOperationNow)
				request.Targets = []Target{TargetApp}
				request.Runtime = nil
				operation, err := store.Acquire(t.Context(), request)
				if err != nil {
					t.Fatal(err)
				}
				operation.App.Phase = phase
				if phase == PhaseStaged {
					operation.ActiveTarget = ""
					operation.Waiting = WaitingForApp
					operation.Holder = nil
				}
				if err := store.replaceUnlocked(operation); err != nil {
					t.Fatal(err)
				}
				store.now = func() time.Time { return request.Deadline }
				for range 2 {
					live, err := store.Read(t.Context())
					if err != nil || live != nil {
						t.Fatalf("Read() = %#v, %v", live, err)
					}
				}
				archived, err := store.ReadArchived(t.Context(), operation.ID)
				if err != nil || archived == nil || archived.App.Phase != PhaseFailed || archived.Holder != nil ||
					archived.Outcome != "failed" ||
					!archived.UpdatedAt.Equal(request.Deadline) {
					t.Fatalf("archived = %#v, %v", archived, err)
				}
			})
		}
	})
	t.Run("Should cancel applying after the recorded child process exits", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("Unix process fixture")
		}
		command := exec.CommandContext(t.Context(), "sleep", "30")
		if err := command.Start(); err != nil {
			t.Fatal(err)
		}
		started, startErr := procutil.StartedAt(command.Process.Pid)
		killErr := command.Process.Kill()
		waitErr := command.Wait()
		if startErr != nil || killErr != nil {
			t.Fatalf("process identity=%v kill=%v wait=%v", startErr, killErr, waitErr)
		}
		if waitErr == nil {
			t.Fatal("killed process unexpectedly succeeded")
		}
		store, _, _ := newOperationTestStore(t)
		store.holderLive = holderProcessIsLive
		request := operationTestRequest(testOperationNow)
		request.Targets = []Target{TargetApp}
		request.Runtime = nil
		request.Holder.PID = command.Process.Pid
		request.Holder.PIDStartTime = started
		operation, err := store.Acquire(t.Context(), request)
		if err != nil {
			t.Fatal(err)
		}
		operation.App.Phase = PhaseApplying
		if err := store.replaceUnlocked(operation); err != nil {
			t.Fatal(err)
		}
		canceled, err := store.Transition(
			t.Context(),
			operation.ID,
			"",
			operation.Revision,
			Transition{Kind: TransitionCancel, Actor: ActorCLI, Target: TargetApp, Percent: -1},
		)
		if err != nil || canceled == nil || canceled.Outcome != operationOutcomeCanceled {
			t.Fatalf("dead process cancel=%#v, %v", canceled, err)
		}
	})
	t.Run("Should cancel applying only when the actual holder identity is gone", func(t *testing.T) {
		t.Parallel()
		store, _, _ := newOperationTestStore(t)
		store.holderLive = holderProcessIsLive
		request := operationTestRequest(testOperationNow)
		request.Targets = []Target{TargetApp}
		request.Runtime = nil
		started, err := procutil.StartedAt(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		request.Holder.PID = os.Getpid()
		request.Holder.PIDStartTime = started
		operation, err := store.Acquire(t.Context(), request)
		if err != nil {
			t.Fatal(err)
		}
		operation.App.Phase = PhaseApplying
		if err := store.replaceUnlocked(operation); err != nil {
			t.Fatal(err)
		}
		transition := Transition{Kind: TransitionCancel, Actor: ActorCLI, Target: TargetApp, Percent: -1}
		if _, err := store.Transition(
			t.Context(),
			operation.ID,
			"",
			operation.Revision,
			transition,
		); !errors.Is(
			err,
			ErrOperationNotCancelable,
		) {
			t.Fatalf("live cancel = %v", err)
		}
		operation.Holder.PIDStartTime = started.Add(-time.Hour)
		if err := store.replaceUnlocked(operation); err != nil {
			t.Fatal(err)
		}
		canceled, err := store.Transition(t.Context(), operation.ID, "", operation.Revision, transition)
		if err != nil || canceled == nil || canceled.Outcome != operationOutcomeCanceled {
			t.Fatalf("stale cancel = %#v, %v", canceled, err)
		}
	})
	t.Run("Should treat dead and reused process identities as expired holders", func(t *testing.T) {
		t.Parallel()

		paths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		store, err := NewOperationStore(paths, nil)
		if err != nil {
			t.Fatalf("NewOperationStore() error = %v", err)
		}
		startedAt, err := procutil.StartedAt(os.Getpid())
		if err != nil {
			t.Fatalf("procutil.StartedAt() error = %v", err)
		}
		live := Holder{PID: os.Getpid(), PIDStartTime: startedAt, LeaseExpiresAt: time.Now().UTC().Add(time.Minute)}
		if live, err := store.HolderLive(&live); err != nil || !live {
			t.Fatal("HolderLive(current process) = false, want true")
		}
		dead := live
		dead.PID = 99999999
		if live, err := store.HolderLive(&dead); err != nil || live {
			t.Fatal("HolderLive(dead process) = true, want false")
		}
		reused := live
		reused.PIDStartTime = startedAt.Add(-time.Hour)
		if live, err := store.HolderLive(&reused); err != nil || live {
			t.Fatal("HolderLive(reused process identity) = true, want false")
		}
	})

	t.Run("Should transfer a live lease to the detached executor without changing its generation", func(t *testing.T) {
		t.Parallel()

		store, _, _ := newOperationTestStore(t)
		operation, err := store.Acquire(t.Context(), operationTestRequest(testOperationNow))
		if err != nil {
			t.Fatalf("Acquire() error = %v", err)
		}
		holder := *operation.Holder
		holder.PID = 7777
		holder.PIDStartTime = testOperationNow.Add(time.Second)
		holder.Surface = ActorDaemon
		holder.LeaseExpiresAt = testOperationNow.Add(2 * time.Hour)
		transferred, err := store.Transition(
			t.Context(), operation.ID, operation.Holder.ExecutorGeneration, operation.Revision,
			Transition{
				Kind: TransitionRenewLease, Actor: ActorDaemon, Target: TargetRuntime,
				Holder: &holder, Percent: operation.Percent,
			},
		)
		if err != nil {
			t.Fatalf("Transition(transfer lease) error = %v", err)
		}
		if transferred.Holder == nil || transferred.Holder.PID != 7777 ||
			transferred.Holder.ExecutorGeneration != operation.Holder.ExecutorGeneration {
			t.Fatalf("transferred holder = %#v, want detached PID with original generation", transferred.Holder)
		}
	})

	t.Run("Should allow exactly one dormant resume and preserve the operation id", func(t *testing.T) {
		t.Parallel()

		store, _, _ := newOperationTestStore(t)
		request := operationTestRequest(testOperationNow)
		request.Targets = []Target{TargetApp}
		request.Runtime = nil
		operation, err := store.Acquire(t.Context(), request)
		if err != nil {
			t.Fatalf("Acquire() error = %v", err)
		}
		staged, err := store.Transition(
			t.Context(),
			operation.ID,
			"generation-1",
			operation.Revision,
			Transition{
				Kind: TransitionPhase, Actor: ActorCLI, Target: TargetApp, Phase: PhaseStaged, Percent: 100,
			},
		)
		if err != nil {
			t.Fatalf("Transition(staged) error = %v", err)
		}
		waiting, err := store.Transition(
			t.Context(),
			operation.ID,
			"generation-1",
			staged.Revision,
			Transition{
				Kind: TransitionWaitForApp, Actor: ActorCLI, Target: TargetApp, Percent: -1,
			},
		)
		if err != nil {
			t.Fatalf("Transition(waiting) error = %v", err)
		}
		if waiting.Holder != nil || waiting.Waiting != WaitingForApp {
			t.Fatalf("waiting operation = %#v, want dormant waiting-for-app", waiting)
		}

		resumeRequest := request
		resumeRequest.RequestedBy = ActorShell
		resumeRequest.Holder = operationTestHolder("generation-2", testOperationNow.Add(time.Minute))
		resumed, err := store.Acquire(t.Context(), resumeRequest)
		if err != nil {
			t.Fatalf("Acquire(resume) error = %v", err)
		}
		if resumed.ID != operation.ID || resumed.Revision != waiting.Revision+1 || resumed.ActiveTarget != TargetApp {
			t.Fatalf("resumed operation = %#v, want same id and next revision", resumed)
		}
		competingRequest := resumeRequest
		competingRequest.Holder = operationTestHolder("generation-3", testOperationNow.Add(2*time.Minute))
		_, err = store.Acquire(t.Context(), competingRequest)
		blocked, blockedOK := errors.AsType[*BlockedError](err)
		if !blockedOK || blocked.Operation.ID != resumed.ID {
			t.Fatalf("second resumed Acquire() error = %v, want BlockedError for %q", err, resumed.ID)
		}
	})

	t.Run("Should cancel only dormant operations and archive the terminal record once", func(t *testing.T) {
		t.Parallel()

		store, paths, _ := newOperationTestStore(t)
		request := operationTestRequest(testOperationNow)
		request.Targets = []Target{TargetApp}
		request.Runtime = nil
		operation, err := store.Acquire(t.Context(), request)
		if err != nil {
			t.Fatalf("Acquire() error = %v", err)
		}
		_, err = store.Transition(t.Context(), operation.ID, "", operation.Revision, Transition{
			Kind: TransitionCancel, Actor: ActorCLI, Target: TargetApp,
		})
		if !errors.Is(err, ErrOperationNotCancelable) {
			t.Fatalf("Transition(cancel live) error = %v, want ErrOperationNotCancelable", err)
		}

		store.now = func() time.Time { return testOperationNow.Add(2 * time.Hour) }
		canceled, err := store.Transition(t.Context(), operation.ID, "", operation.Revision, Transition{
			Kind: TransitionCancel, Actor: ActorCLI, Target: TargetApp,
		})
		if err != nil {
			t.Fatalf("Transition(cancel dormant) error = %v", err)
		}
		if canceled.Outcome != "canceled" {
			t.Fatalf("canceled outcome = %q, want canceled", canceled.Outcome)
		}
		if _, err := os.Stat(paths.UpdateOperationFile); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Stat(live operation) error = %v, want not exist", err)
		}
		history, err := os.ReadFile(paths.UpdateHistoryFile)
		if err != nil {
			t.Fatalf("ReadFile(history) error = %v", err)
		}
		if occurrences := countOperationHistoryRecords(t, history, operation.ID); occurrences != 1 {
			t.Fatalf("history occurrences = %d, want 1", occurrences)
		}
		archived, err := store.ReadArchived(t.Context(), operation.ID)
		if err != nil {
			t.Fatalf("ReadArchived() error = %v", err)
		}
		if archived == nil || archived.ID != operation.ID || archived.Outcome != "canceled" {
			t.Fatalf("ReadArchived() = %#v, want canceled operation", archived)
		}
	})
}

func TestOperationPhaseMatrix(t *testing.T) {
	t.Run("Should journal app watchdog and failure metadata with its phase transition", func(t *testing.T) {
		t.Parallel()

		store, _, _ := newOperationTestStore(t)
		request := operationTestRequest(testOperationNow)
		request.Targets = []Target{TargetApp}
		request.Runtime = nil
		operation, err := store.Acquire(t.Context(), request)
		if err != nil {
			t.Fatalf("Acquire() error = %v", err)
		}
		staged, err := store.Transition(
			t.Context(), operation.ID, operation.Holder.ExecutorGeneration, operation.Revision,
			Transition{
				Kind: TransitionPhase, Actor: ActorShell, Target: TargetApp,
				Phase: PhaseStaged, Percent: 100,
			},
		)
		if err != nil {
			t.Fatalf("Transition(staged) error = %v", err)
		}
		watchdog := testOperationNow.Add(5 * time.Minute)
		applying, err := store.Transition(
			t.Context(), staged.ID, staged.Holder.ExecutorGeneration, staged.Revision,
			Transition{
				Kind: TransitionPhase, Actor: ActorShell, Target: TargetApp,
				Phase: PhaseApplying, Percent: 0, AppWatchdogDeadline: &watchdog,
			},
		)
		if err != nil {
			t.Fatalf("Transition(applying) error = %v", err)
		}
		if applying.App == nil || !applying.App.WatchdogDeadline.Equal(watchdog) {
			t.Fatalf("applying app metadata = %#v, want watchdog", applying.App)
		}
		failed, err := store.Transition(
			t.Context(), applying.ID, applying.Holder.ExecutorGeneration, applying.Revision,
			Transition{
				Kind: TransitionPhase, Actor: ActorShell, Target: TargetApp,
				Phase: PhaseFailed, Percent: -1, IncrementAppFailures: true,
			},
		)
		if err != nil {
			t.Fatalf("Transition(failed) error = %v", err)
		}
		if failed.App == nil || failed.App.ConsecutiveFailures != 1 {
			t.Fatalf("failed app metadata = %#v, want one failure", failed.App)
		}
		archived, err := store.LatestArchivedApp(t.Context())
		if err != nil {
			t.Fatalf("LatestArchivedApp() error = %v", err)
		}
		if archived == nil || archived.ID != failed.ID || archived.App == nil ||
			archived.App.Phase != PhaseFailed || archived.App.ConsecutiveFailures != 1 {
			t.Fatalf("LatestArchivedApp() = %#v, want failed app operation", archived)
		}
	})

	t.Run("Should reject an app mutation before the runtime track finalizes", func(t *testing.T) {
		t.Parallel()

		store, _, _ := newOperationTestStore(t)
		operation, err := store.Acquire(t.Context(), operationTestRequest(testOperationNow))
		if err != nil {
			t.Fatalf("Acquire() error = %v", err)
		}
		_, err = store.Transition(t.Context(), operation.ID, "generation-1", operation.Revision, Transition{
			Kind: TransitionPhase, Actor: ActorShell, Target: TargetApp, Phase: PhaseStaged, Percent: 100,
		})
		if err == nil || !strings.Contains(err.Error(), "phase transition does not match the active target") {
			t.Fatalf("Transition(app before runtime) error = %v, want active-target rejection", err)
		}
	})

	t.Run("Should refuse dormant cancellation after an irreversible phase starts", func(t *testing.T) {
		t.Parallel()

		store, _, _ := newOperationTestStore(t)
		request := operationTestRequest(testOperationNow)
		request.Targets = []Target{TargetApp}
		request.Runtime = nil
		operation, err := store.Acquire(t.Context(), request)
		if err != nil {
			t.Fatalf("Acquire() error = %v", err)
		}
		for _, phase := range []OperationPhase{PhaseStaged, PhaseApplying, PhaseInstallerHandoff} {
			t.Run("Should enter "+string(phase), func(t *testing.T) {
				operation, err = store.Transition(
					t.Context(), operation.ID, operation.Holder.ExecutorGeneration, operation.Revision,
					Transition{
						Kind: TransitionPhase, Actor: ActorShell, Target: TargetApp,
						Phase: phase, Percent: -1,
					},
				)
				if err != nil {
					t.Fatalf("Transition(%s) error = %v", phase, err)
				}
			})
		}
		store.now = func() time.Time { return testOperationNow.Add(2 * time.Hour) }
		_, err = store.Transition(t.Context(), operation.ID, "", operation.Revision, Transition{
			Kind: TransitionCancel, Actor: ActorCLI, Target: TargetApp, Percent: -1,
		})
		if !errors.Is(err, ErrOperationNotCancelable) {
			t.Fatalf("Transition(cancel installer handoff) error = %v, want ErrOperationNotCancelable", err)
		}
	})

	t.Run("Should reject a canceled outcome on a live phase transition", func(t *testing.T) {
		t.Parallel()

		store, _, _ := newOperationTestStore(t)
		request := operationTestRequest(testOperationNow)
		request.Targets = []Target{TargetApp}
		request.Runtime = nil
		operation, err := store.Acquire(t.Context(), request)
		if err != nil {
			t.Fatalf("Acquire() error = %v", err)
		}
		_, err = store.Transition(t.Context(), operation.ID, "generation-1", operation.Revision, Transition{
			Kind: TransitionPhase, Actor: ActorShell, Target: TargetApp,
			Phase: PhaseStaged, Percent: 100, Outcome: operationOutcomeCanceled,
		})
		if err == nil || !strings.Contains(err.Error(), "only a cancel transition") {
			t.Fatalf("Transition(canceled phase) error = %v, want canceled-outcome refusal", err)
		}
	})

	t.Run("Should emit the canonical event for every allowed journaled phase transition", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name   string
			target Target
			phase  OperationPhase
			want   OperationEventName
		}{
			{
				name: "Should map runtime downloading", target: TargetRuntime,
				phase: PhaseDownloading, want: EventDownloadProgress,
			},
			{
				name: "Should map runtime verifying", target: TargetRuntime,
				phase: PhaseVerifying, want: EventVerifyCompleted,
			},
			{
				name: "Should map runtime swapping", target: TargetRuntime,
				phase: PhaseSwapping, want: EventSwapCompleted,
			},
			{
				name: "Should map runtime restarting", target: TargetRuntime,
				phase: PhaseRestarting, want: EventRestartCompleted,
			},
			{
				name: "Should map runtime health checking", target: TargetRuntime,
				phase: PhaseHealthChecking, want: EventHealthCompleted,
			},
			{
				name: "Should map runtime finalized", target: TargetRuntime,
				phase: PhaseFinalized, want: EventFinalized,
			},
			{
				name: "Should map runtime rolled back", target: TargetRuntime,
				phase: PhaseRolledBack, want: EventRolledBack,
			},
			{
				name: "Should map runtime failed", target: TargetRuntime,
				phase: PhaseFailed, want: EventFinalized,
			},
			{
				name: "Should map app staged", target: TargetApp,
				phase: PhaseStaged, want: EventAppStaged,
			},
			{
				name: "Should map app applying", target: TargetApp,
				phase: PhaseApplying, want: EventAppApplying,
			},
			{
				name: "Should map app installer handoff", target: TargetApp,
				phase: PhaseInstallerHandoff, want: EventAppInstallerHandoff,
			},
			{
				name: "Should map app restarted", target: TargetApp,
				phase: PhaseRestarted, want: EventRestartCompleted,
			},
			{
				name: "Should map app verified", target: TargetApp,
				phase: PhaseVerified, want: EventAppVerified,
			},
			{
				name: "Should map app failed", target: TargetApp,
				phase: PhaseFailed, want: EventAppFailed,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				transition := Transition{
					Kind: TransitionPhase, Actor: ActorCLI, Target: tc.target,
					Phase: tc.phase, Percent: -1,
				}
				got, err := eventNameForTransition(transition, nil)
				if err != nil {
					t.Fatalf("eventNameForTransition(%q, %q) error = %v", tc.target, tc.phase, err)
				}
				if got != tc.want {
					t.Fatalf("eventNameForTransition(%q, %q) = %q, want %q", tc.target, tc.phase, got, tc.want)
				}
			})
		}
	})

	t.Run("Should report lease expiry before recovery with complete correlation", func(t *testing.T) {
		t.Parallel()

		store, _, events := newOperationTestStore(t)
		operation, err := store.Acquire(t.Context(), operationTestRequest(testOperationNow))
		if err != nil {
			t.Fatalf("Acquire() error = %v", err)
		}
		store.now = func() time.Time { return testOperationNow.Add(2 * time.Hour) }
		holder := operationTestHolder("generation-2", testOperationNow.Add(2*time.Hour))
		recovered, err := store.Transition(
			t.Context(), operation.ID, "", operation.Revision,
			Transition{
				Kind: TransitionRecover, Actor: ActorDaemon, Target: TargetRuntime,
				Holder: &holder, Percent: operation.Percent, Outcome: "recovered",
			},
		)
		if err != nil {
			t.Fatalf("Transition(recover) error = %v", err)
		}
		got := events.snapshot()
		if len(got) != 3 || got[1].Name != EventLeaseExpired || got[2].Name != EventOperationRecovered {
			t.Fatalf("events = %#v, want acquired, lease-expired, recovered", got)
		}
		for _, event := range got[1:] {
			if event.OperationID != operation.ID || event.Revision < operation.Revision ||
				event.Target != TargetRuntime || event.InstallMethod == "" || event.FromVersion == "" ||
				event.ToVersion == "" || event.Actor != ActorDaemon || event.Outcome == "" {
				t.Fatalf("event correlation = %#v, want complete safe fields", event)
			}
		}
		if recovered.Holder == nil || recovered.Holder.ExecutorGeneration != "generation-2" {
			t.Fatalf("recovered holder = %#v, want generation-2", recovered.Holder)
		}
	})
}

func TestRequestAppApply(t *testing.T) {
	t.Run("Should persist the verified asset identity before returning accepted", func(t *testing.T) {
		t.Parallel()

		store, _, _ := newOperationTestStore(t)
		request := operationTestRequest(testOperationNow)
		result, err := store.RequestAppApply(t.Context(), AppApplyRequest{
			RequestedBy: ActorWeb,
			App:         *request.App,
			Holder:      request.Holder,
			Deadline:    request.Deadline,
		})
		if err != nil {
			t.Fatalf("RequestAppApply() error = %v", err)
		}
		if result.Status != ApplyStatusAccepted || result.OperationID == "" {
			t.Fatalf("RequestAppApply() = %#v, want accepted operation id", result)
		}
		operation, err := store.Read(t.Context())
		if err != nil {
			t.Fatalf("Read() error = %v", err)
		}
		if operation == nil || operation.App == nil || operation.App.AttemptID != "attempt-1" ||
			operation.App.Asset != "CompozyOS-1.1.0-arm64.dmg" || operation.App.Digest != "sha256:app" {
			t.Fatalf("persisted app request = %#v, want verified identity and attempt", operation)
		}
	})

	t.Run("Should return the current holder when another operation blocks app acquisition", func(t *testing.T) {
		t.Parallel()

		store, _, _ := newOperationTestStore(t)
		request := operationTestRequest(testOperationNow)
		operation, err := store.Acquire(t.Context(), request)
		if err != nil {
			t.Fatalf("Acquire() error = %v", err)
		}
		result, err := store.RequestAppApply(t.Context(), AppApplyRequest{
			RequestedBy: ActorWeb,
			App:         *request.App,
			Holder:      request.Holder,
			Deadline:    request.Deadline,
		})
		if err != nil {
			t.Fatalf("RequestAppApply(blocked) error = %v", err)
		}
		if result.Status != ApplyStatusBlocked || result.OperationID != operation.ID || result.Holder == nil {
			t.Fatalf("RequestAppApply(blocked) = %#v, want operation and holder", result)
		}
	})
}

func TestAppAttemptDigestBinding(t *testing.T) {
	t.Run("Should journal failure before a mismatched app artifact can install", func(t *testing.T) {
		t.Parallel()

		store, paths, _ := newOperationTestStore(t)
		request := operationTestRequest(testOperationNow)
		request.Targets = []Target{TargetApp}
		request.Runtime = nil
		operation, err := store.Acquire(t.Context(), request)
		if err != nil {
			t.Fatalf("Acquire() error = %v", err)
		}
		artifactPath := filepath.Join(t.TempDir(), "app.dmg")
		if err := os.WriteFile(artifactPath, []byte("different artifact"), 0o600); err != nil {
			t.Fatalf("WriteFile(artifact) error = %v", err)
		}
		err = store.VerifyAppArtifact(
			t.Context(), operation.ID, "generation-1", operation.Revision, "attempt-1", artifactPath,
		)
		if err == nil || !strings.Contains(err.Error(), "digest does not match") {
			t.Fatalf("VerifyAppArtifact() error = %v, want digest mismatch", err)
		}
		if _, err := os.Stat(paths.UpdateOperationFile); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Stat(operation) error = %v, want terminal journal archived", err)
		}
		archived, err := store.ReadArchived(t.Context(), operation.ID)
		if err != nil {
			t.Fatalf("ReadArchived() error = %v", err)
		}
		if archived == nil || archived.App == nil || archived.App.Phase != PhaseFailed ||
			archived.Outcome != operationOutcomeFailed || !strings.Contains(archived.LastError, "digest does not match") {
			t.Fatalf("ReadArchived() = %#v, want terminal digest failure", archived)
		}
	})

	t.Run("Should accept only the digest and attempt recorded by acquisition", func(t *testing.T) {
		t.Parallel()

		store, _, _ := newOperationTestStore(t)
		artifact := []byte("verified app artifact")
		sum := sha256.Sum256(artifact)
		request := operationTestRequest(testOperationNow)
		request.Targets = []Target{TargetApp}
		request.Runtime = nil
		request.App.Digest = "sha256:" + hex.EncodeToString(sum[:])
		operation, err := store.Acquire(t.Context(), request)
		if err != nil {
			t.Fatalf("Acquire() error = %v", err)
		}
		artifactPath := filepath.Join(t.TempDir(), "app.dmg")
		if err := os.WriteFile(artifactPath, artifact, 0o600); err != nil {
			t.Fatalf("WriteFile(artifact) error = %v", err)
		}
		if err := store.VerifyAppArtifact(
			t.Context(), operation.ID, "generation-1", operation.Revision, "attempt-1", artifactPath,
		); err != nil {
			t.Fatalf("VerifyAppArtifact() error = %v", err)
		}
		verified, err := store.Read(t.Context())
		if err != nil {
			t.Fatalf("Read() error = %v", err)
		}
		if verified == nil || verified.App == nil || !verified.App.DigestVerified {
			t.Fatalf("verified operation = %#v, want durable digest proof", verified)
		}
	})

	t.Run("Should refuse the verified phase before digest proof", func(t *testing.T) {
		t.Parallel()

		store, _, _ := newOperationTestStore(t)
		request := operationTestRequest(testOperationNow)
		request.Targets = []Target{TargetApp}
		request.Runtime = nil
		operation, err := store.Acquire(t.Context(), request)
		if err != nil {
			t.Fatalf("Acquire() error = %v", err)
		}
		for _, phase := range []OperationPhase{
			PhaseStaged,
			PhaseApplying,
			PhaseInstallerHandoff,
			PhaseRestarted,
		} {
			operation, err = store.Transition(t.Context(), operation.ID, "generation-1", operation.Revision, Transition{
				Kind: TransitionPhase, Actor: ActorShell, Target: TargetApp, Phase: phase, Percent: -1,
			})
			if err != nil {
				t.Fatalf("Transition(%s) error = %v", phase, err)
			}
		}
		_, err = store.Transition(t.Context(), operation.ID, "generation-1", operation.Revision, Transition{
			Kind: TransitionPhase, Actor: ActorShell, Target: TargetApp, Phase: PhaseVerified, Percent: -1,
		})
		if err == nil || !strings.Contains(err.Error(), "digest must be verified") {
			t.Fatalf("Transition(verified) error = %v, want digest-proof refusal", err)
		}
	})
}

var testOperationNow = time.Date(2026, time.August, 16, 12, 0, 0, 0, time.UTC)

type recordingOperationEvents struct {
	mu     sync.Mutex
	events []OperationEvent
}

func (r *recordingOperationEvents) EmitUpdateEvent(_ context.Context, event OperationEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, event)
}

func (r *recordingOperationEvents) snapshot() []OperationEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]OperationEvent(nil), r.events...)
}

func newOperationTestStore(
	t *testing.T,
) (*OperationStore, compozyconfig.HomePaths, *recordingOperationEvents) {
	t.Helper()
	paths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}
	events := &recordingOperationEvents{}
	store, err := NewOperationStore(paths, events)
	if err != nil {
		t.Fatalf("NewOperationStore() error = %v", err)
	}
	store.now = func() time.Time { return testOperationNow }
	store.holderLive = func(holder *Holder, now time.Time) (bool, error) {
		return holder != nil && holder.LeaseExpiresAt.After(now), nil
	}
	return store, paths, events
}

func operationTestRequest(now time.Time) OperationRequest {
	return OperationRequest{
		RequestedBy: ActorCLI,
		Targets:     []Target{TargetRuntime, TargetApp},
		Runtime: &RuntimeOperationState{
			FromVersion: "v1.0.0", ToVersion: "v1.1.0", ReleaseTag: "v1.1.0",
			Asset: "compozy_darwin_arm64.tar.gz", Digest: "sha256:runtime",
			InstallMethod: InstallMethodDirectBinary,
			Phase:         PhasePending,
		},
		App: &AppOperationState{
			FromVersion: "v1.0.0", ToVersion: "v1.1.0", ReleaseTag: "v1.1.0",
			Asset: "CompozyOS-1.1.0-arm64.dmg", Digest: "sha256:app",
			AttemptID: "attempt-1",
			Phase:     PhasePending,
		},
		Holder:   operationTestHolder("generation-1", now),
		Deadline: now.Add(30 * time.Minute),
	}
}

func operationTestHolder(generation string, now time.Time) Holder {
	return Holder{
		PID: 1234, PIDStartTime: now.Add(-time.Minute), Surface: ActorCLI,
		ExecutorGeneration: generation, LeaseExpiresAt: now.Add(time.Hour),
	}
}

func countOperationHistoryRecords(t *testing.T, data []byte, operationID string) int {
	t.Helper()
	count := 0
	for _, line := range splitNonEmptyLines(string(data)) {
		var record Operation
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("Unmarshal(history record) error = %v", err)
		}
		if record.ID == operationID {
			count++
		}
	}
	return count
}

func splitNonEmptyLines(value string) []string {
	var lines []string
	for line := range strings.SplitSeq(value, "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func TestOperationKernelIdentity(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve ownership when identity cannot be read", func(t *testing.T) {
		t.Parallel()
		store, _, _ := newOperationTestStore(t)
		request := operationTestRequest(testOperationNow)
		operation, err := store.Acquire(t.Context(), request)
		if err != nil {
			t.Fatal(err)
		}
		store.holderLive = func(*Holder, time.Time) (bool, error) { return false, os.ErrPermission }
		if err := store.Fence(
			t.Context(),
			operation.ID,
			"superseded-generation",
			operation.Revision,
		); !errors.Is(
			err,
			ErrExecutorFenced,
		) {
			t.Fatalf("superseded fence = %v", err)
		}
		if _, err := store.Transition(
			t.Context(),
			operation.ID,
			"superseded-generation",
			operation.Revision,
			Transition{Kind: TransitionProgress, Actor: ActorCLI, Target: TargetRuntime, Percent: 10},
		); !errors.Is(
			err,
			ErrExecutorFenced,
		) {
			t.Fatalf("superseded transition = %v", err)
		}

		if err := store.Fence(
			t.Context(),
			operation.ID,
			operation.Holder.ExecutorGeneration,
			operation.Revision,
		); !errors.Is(err, os.ErrPermission) ||
			errors.Is(err, ErrExecutorFenced) {
			t.Fatalf("fence = %v", err)
		}
		if _, err := store.Transition(
			t.Context(),
			operation.ID,
			"",
			operation.Revision,
			Transition{
				Kind:    TransitionRecover,
				Actor:   ActorDaemon,
				Holder:  new(operationTestHolder("recovery", testOperationNow)),
				Percent: -1,
			},
		); !errors.Is(
			err,
			os.ErrPermission,
		) {
			t.Fatalf("recovery = %v", err)
		}
		if _, err := store.Acquire(t.Context(), request); !errors.Is(err, os.ErrPermission) {
			t.Fatalf("acquisition = %v", err)
		}
		current, err := store.Read(t.Context())
		if err != nil || current.Revision != operation.Revision ||
			current.Holder.ExecutorGeneration != operation.Holder.ExecutorGeneration {
			t.Fatalf("ownership changed: %#v, %v", current, err)
		}
	})

	t.Run("Should reject recovery of a live holder despite timestamp drift", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS != "linux" {
			t.Skip("Linux kernel process identity")
		}
		token, err := procutil.ProcessToken(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		store, _, _ := newOperationTestStore(t)
		store.holderLive = holderProcessIsLive
		request := operationTestRequest(testOperationNow)
		request.Holder.PID = os.Getpid()
		request.Holder.ProcessToken = token
		request.Holder.PIDStartTime = testOperationNow.Add(-24 * time.Hour)
		operation, err := store.Acquire(t.Context(), request)
		if err != nil {
			t.Fatal(err)
		}
		if live, err := store.HolderLive(operation.Holder); err != nil || !live {
			t.Fatal("clock drift expired a live holder")
		}
		_, err = store.Transition(
			t.Context(),
			operation.ID,
			"",
			operation.Revision,
			Transition{
				Kind:    TransitionRecover,
				Actor:   ActorDaemon,
				Holder:  new(operationTestHolder("recovery", testOperationNow)),
				Percent: -1,
			},
		)
		if !errors.Is(err, ErrExecutorFenced) {
			t.Fatalf("recovery error = %v", err)
		}
		reused := *operation.Holder
		reused.ProcessToken += "0"
		if live, err := store.HolderLive(&reused); err != nil || live {
			t.Fatal("reused process was accepted")
		}
	})
}
