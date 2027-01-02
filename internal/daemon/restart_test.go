package daemon

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/notifications"
	"github.com/compozy/compozy/internal/observe/attention"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/store/telemetrydb"
	"github.com/compozy/compozy/internal/terminal"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func TestRestartStoreRoundTripAndReadyTransition(t *testing.T) {
	t.Parallel()

	homePaths := testHomePaths(t)
	oldStartedAt := time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC)
	times := []time.Time{
		time.Date(2026, 4, 17, 12, 1, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 2, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 3, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 4, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 5, 0, 0, time.UTC),
	}
	store := newRestartStore(homePaths, sequentialTime(times))

	operation, err := store.Create(RestartOperation{
		OperationID:        "restart-roundtrip",
		Status:             RestartStatusPending,
		OldPID:             4242,
		OldStartedAt:       oldStartedAt,
		OldSocketPath:      homePaths.DaemonSocket,
		ActiveSessionCount: 3,
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	if got, want := operation.StartedAt, times[0]; !got.Equal(want) {
		t.Fatalf("Create() started_at = %v, want %v", got, want)
	}
	if got, want := operation.UpdatedAt, times[0]; !got.Equal(want) {
		t.Fatalf("Create() updated_at = %v, want %v", got, want)
	}

	for _, status := range []RestartStatus{
		RestartStatusStopping,
		RestartStatusWaitingRelease,
		RestartStatusStarting,
	} {
		operation, err = store.Transition(operation.OperationID, restartTransition{status: status})
		if err != nil {
			t.Fatalf("Transition(%s) error = %v", status, err)
		}
	}

	ready, err := store.Transition(operation.OperationID, restartTransition{
		status: RestartStatusReady,
		newPID: 9393,
	})
	if err != nil {
		t.Fatalf("Transition(ready) error = %v", err)
	}
	if ready.CompletedAt == nil {
		t.Fatal("ready.CompletedAt = nil, want populated completion timestamp")
	}
	if got, want := ready.NewPID, 9393; got != want {
		t.Fatalf("ready.NewPID = %d, want %d", got, want)
	}

	loaded, err := store.Get(operation.OperationID)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got, want := loaded.Status, RestartStatusReady; got != want {
		t.Fatalf("loaded.Status = %q, want %q", got, want)
	}
	if got, want := loaded.OldPID, 4242; got != want {
		t.Fatalf("loaded.OldPID = %d, want %d", got, want)
	}
	if got, want := loaded.ActiveSessionCount, 3; got != want {
		t.Fatalf("loaded.ActiveSessionCount = %d, want %d", got, want)
	}
	if got, want := loaded.NewPID, 9393; got != want {
		t.Fatalf("loaded.NewPID = %d, want %d", got, want)
	}
	if got, want := loaded.StartedAt, times[0]; !got.Equal(want) {
		t.Fatalf("loaded.StartedAt = %v, want %v", got, want)
	}
	if got, want := loaded.UpdatedAt, times[4]; !got.Equal(want) {
		t.Fatalf("loaded.UpdatedAt = %v, want %v", got, want)
	}
	if loaded.CompletedAt == nil || !loaded.CompletedAt.Equal(times[4]) {
		t.Fatalf("loaded.CompletedAt = %v, want %v", loaded.CompletedAt, times[4])
	}
}

// TestRestartMigrationProgress verifies that a migrating replacement publishes observable progress
// through the restart journal without outliving the operation it reports for.
func TestRestartMigrationProgress(t *testing.T) {
	t.Parallel()

	startingOperation := func(t *testing.T, store *restartStore, homePaths compozyconfig.HomePaths) {
		t.Helper()
		operation, err := store.Create(RestartOperation{
			OperationID:   "restart-migrating",
			OldPID:        4242,
			OldStartedAt:  time.Date(2026, 11, 4, 13, 0, 0, 0, time.UTC),
			OldSocketPath: homePaths.DaemonSocket,
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, status := range []RestartStatus{
			RestartStatusStopping,
			RestartStatusWaitingRelease,
			RestartStatusStarting,
		} {
			if _, err := store.Transition(operation.OperationID, restartTransition{status: status}); err != nil {
				t.Fatal(err)
			}
		}
	}
	replacement := func(homePaths compozyconfig.HomePaths, now func() time.Time) *Daemon {
		return &Daemon{
			homePaths: homePaths,
			now:       now,
			getenv: func(key string) string {
				if key == RestartOperationEnvKey {
					return "restart-migrating"
				}
				return ""
			},
		}
	}

	t.Run("Should publish throttled progress while starting and clear it when finished", func(t *testing.T) {
		t.Parallel()
		homePaths := testHomePaths(t)
		clock := time.Date(2026, 11, 4, 13, 1, 0, 0, time.UTC)
		now := func() time.Time { return clock }
		store := newRestartStore(homePaths, now)
		startingOperation(t, store, homePaths)
		report := replacement(homePaths, now).migrationProgressReporter()
		if report == nil {
			t.Fatal("migrationProgressReporter() = nil for a restart replacement")
		}
		journal := func() *RestartProgress {
			t.Helper()
			operation, err := store.Get("restart-migrating")
			if err != nil {
				t.Fatal(err)
			}
			return operation.Progress
		}

		report(globaldb.MigrationProgress{Stage: globaldb.MigrationStageTelemetryRelocation, Total: 3000})
		clock = clock.Add(100 * time.Millisecond)
		report(
			globaldb.MigrationProgress{Stage: globaldb.MigrationStageTelemetryRelocation, Completed: 1024, Total: 3000},
		)
		if got := journal(); got == nil || got.Completed != 0 || got.Phase != RestartPhaseMigrating {
			t.Fatalf("throttled progress = %#v, want the first 0/3000 report", got)
		}
		clock = clock.Add(restartProgressWriteInterval)
		report(
			globaldb.MigrationProgress{Stage: globaldb.MigrationStageTelemetryRelocation, Completed: 2048, Total: 3000},
		)
		if got := journal(); got == nil || got.Completed != 2048 || !got.UpdatedAt.Equal(clock) {
			t.Fatalf("advanced progress = %#v, want 2048/3000 at %v", got, clock)
		}
		clock = clock.Add(time.Millisecond)
		report(
			globaldb.MigrationProgress{Stage: globaldb.MigrationStageTelemetryRelocation, Completed: 3000, Total: 3000},
		)
		if got := journal(); got == nil || got.Completed != 3000 {
			t.Fatalf("completed progress = %#v, want an unthrottled 3000/3000 report", got)
		}

		clock = clock.Add(time.Millisecond)
		report(globaldb.MigrationProgress{Stage: globaldb.MigrationStageTelemetryRelocation, Done: true})
		if operation, err := store.Get("restart-migrating"); err != nil || operation.Progress != nil ||
			operation.Status != RestartStatusStarting {
			t.Fatalf("finished migration = %#v, %v; want progress cleared while still starting", operation, err)
		}
		report(globaldb.MigrationProgress{Stage: globaldb.MigrationStageSessionRecovery, Total: 4})
		if got := journal(); got == nil || got.Stage != globaldb.MigrationStageSessionRecovery || got.Total != 4 {
			t.Fatalf("next stage = %#v, want its first count at once", got)
		}

		if _, err := store.RecordProgress("restart-migrating", &RestartProgress{
			Stage: globaldb.MigrationStageTelemetryRelocation, Completed: 1, Total: 2,
		}); err != nil {
			t.Fatal(err)
		}
		ready, err := store.Transition("restart-migrating", restartTransition{status: RestartStatusReady, newPID: 99})
		if err != nil || ready.Progress != nil {
			t.Fatalf("ready transition = %#v, %v; want progress cleared", ready.Progress, err)
		}
		report(
			globaldb.MigrationProgress{Stage: globaldb.MigrationStageTelemetryRelocation, Completed: 3000, Total: 3000},
		)
		if got := journal(); got != nil {
			t.Fatalf("progress after readiness = %#v, want none", got)
		}
	})

	t.Run("Should leave a terminal operation untouched", func(t *testing.T) {
		t.Parallel()
		homePaths := testHomePaths(t)
		now := func() time.Time { return time.Date(2026, 11, 4, 13, 1, 0, 0, time.UTC) }
		store := newRestartStore(homePaths, now)
		startingOperation(t, store, homePaths)
		failed, err := store.Transition("restart-migrating", restartTransition{
			status:        RestartStatusFailed,
			failureReason: "superseded",
		})
		if err != nil {
			t.Fatal(err)
		}
		replacement(homePaths, now).migrationProgressReporter()(
			globaldb.MigrationProgress{Stage: globaldb.MigrationStageTelemetryRelocation, Total: 10},
		)
		loaded, err := store.Get("restart-migrating")
		if err != nil || loaded.Progress != nil || !loaded.UpdatedAt.Equal(failed.UpdatedAt) {
			t.Fatalf("terminal operation = %#v, %v; want unchanged", loaded, err)
		}
	})

	t.Run("Should not report outside a coordinated restart", func(t *testing.T) {
		t.Parallel()
		daemon := &Daemon{homePaths: testHomePaths(t), getenv: func(string) string { return "" }}
		if report := daemon.migrationProgressReporter(); report != nil {
			t.Fatal("migrationProgressReporter() reported without a restart operation")
		}
	})
}

func TestRestartOperationValidateRejectsInvalidShapes(t *testing.T) {
	t.Parallel()

	validBase := RestartOperation{
		OperationID:        "restart-validate",
		Status:             RestartStatusPending,
		OldPID:             4242,
		OldStartedAt:       time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC),
		OldSocketPath:      "/tmp/compozy.sock",
		ActiveSessionCount: 1,
		StartedAt:          time.Date(2026, 4, 17, 12, 1, 0, 0, time.UTC),
		UpdatedAt:          time.Date(2026, 4, 17, 12, 1, 0, 0, time.UTC),
	}

	testCases := []struct {
		name      string
		mutate    func(*RestartOperation)
		wantError string
	}{
		{
			name: "Should reject blank operation id",
			mutate: func(op *RestartOperation) {
				op.OperationID = ""
			},
			wantError: "restart operation id is required",
		},
		{
			name: "Should reject path separator in operation id",
			mutate: func(op *RestartOperation) {
				op.OperationID = "bad/id"
			},
			wantError: "contains path separators",
		},
		{
			name: "Should reject blank old socket path",
			mutate: func(op *RestartOperation) {
				op.OldSocketPath = ""
			},
			wantError: "old socket path is required",
		},
		{
			name: "Should reject non terminal new pid",
			mutate: func(op *RestartOperation) {
				op.NewPID = 9393
			},
			wantError: "must not set new_pid before ready",
		},
		{
			name: "Should reject ready without completed_at",
			mutate: func(op *RestartOperation) {
				op.Status = RestartStatusReady
				op.NewPID = 9393
			},
			wantError: "ready restart operation requires completed_at",
		},
		{
			name: "Should reject failed without reason",
			mutate: func(op *RestartOperation) {
				now := time.Date(2026, 4, 17, 12, 2, 0, 0, time.UTC)
				op.Status = RestartStatusFailed
				op.CompletedAt = &now
			},
			wantError: "failed restart operation requires failure_reason",
		},
		{
			name: "Should reject unknown status",
			mutate: func(op *RestartOperation) {
				op.Status = RestartStatus("mystery")
			},
			wantError: "unsupported restart status",
		},
		{
			name: "Should reject migration progress without a stage",
			mutate: func(op *RestartOperation) {
				op.Status = RestartStatusStarting
				op.Progress = &RestartProgress{Phase: RestartPhaseMigrating, UpdatedAt: op.UpdatedAt}
			},
			wantError: "restart progress stage is required",
		},
		{
			name: "Should reject migration progress on a ready operation",
			mutate: func(op *RestartOperation) {
				now := time.Date(2026, 4, 17, 12, 2, 0, 0, time.UTC)
				op.Status = RestartStatusReady
				op.NewPID = 9393
				op.CompletedAt = &now
				op.Progress = &RestartProgress{
					Phase: RestartPhaseMigrating, Stage: "telemetry_relocation", UpdatedAt: now,
				}
			},
			wantError: "must not carry migration progress",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			operation := validBase
			tc.mutate(&operation)
			err := operation.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("Validate() error = %v, want substring %q", err, tc.wantError)
			}
		})
	}
}

func TestRestartStoreRejectsRegressionsAndDoubleTerminalTransitions(t *testing.T) {
	t.Parallel()

	homePaths := testHomePaths(t)
	oldStartedAt := time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC)
	store := newRestartStore(homePaths, sequentialTime([]time.Time{
		time.Date(2026, 4, 17, 12, 1, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 2, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 3, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 4, 0, 0, time.UTC),
	}))

	operation, err := store.Create(RestartOperation{
		OperationID:        "restart-invalid-transition",
		Status:             RestartStatusPending,
		OldPID:             4242,
		OldStartedAt:       oldStartedAt,
		OldSocketPath:      homePaths.DaemonSocket,
		ActiveSessionCount: 1,
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	operation, err = store.Transition(operation.OperationID, restartTransition{status: RestartStatusStopping})
	if err != nil {
		t.Fatalf("Transition(stopping) error = %v", err)
	}
	operation, err = store.Transition(operation.OperationID, restartTransition{status: RestartStatusWaitingRelease})
	if err != nil {
		t.Fatalf("Transition(waiting_release) error = %v", err)
	}
	if _, err := store.Transition(
		operation.OperationID,
		restartTransition{status: RestartStatusStopping},
	); !errors.Is(
		err,
		errInvalidRestartTransition,
	) {
		t.Fatalf("Transition(regression) error = %v, want errInvalidRestartTransition", err)
	}

	failed, err := store.Transition(operation.OperationID, restartTransition{
		status:        RestartStatusFailed,
		failureReason: "replacement crashed",
	})
	if err != nil {
		t.Fatalf("Transition(failed) error = %v", err)
	}
	if got, want := failed.Status, RestartStatusFailed; got != want {
		t.Fatalf("failed.Status = %q, want %q", got, want)
	}

	if _, err := store.Transition(operation.OperationID, restartTransition{
		status: RestartStatusReady,
		newPID: 9393,
	}); !errors.Is(err, errInvalidRestartTransition) {
		t.Fatalf("Transition(double terminal) error = %v, want errInvalidRestartTransition", err)
	}
}

func TestRestartStoreDefaultsAndLookupErrors(t *testing.T) {
	t.Parallel()

	homePaths := testHomePaths(t)
	store := newRestartStore(homePaths, nil)
	if store.now == nil {
		t.Fatal("newRestartStore(nil now) left now function nil")
	}

	_, err := store.Get("missing-restart")
	if !errors.Is(err, ErrRestartOperationNotFound) {
		t.Fatalf("Get(missing) error = %v, want ErrRestartOperationNotFound", err)
	}

	if _, err := store.operationPath("bad/id"); err == nil || !strings.Contains(err.Error(), "path separators") {
		t.Fatalf("operationPath(bad/id) error = %v, want path separator validation", err)
	}

	operation, err := store.Create(RestartOperation{
		OperationID:        "restart-duplicate",
		Status:             RestartStatusPending,
		OldPID:             4242,
		OldStartedAt:       time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC),
		OldSocketPath:      homePaths.DaemonSocket,
		ActiveSessionCount: 1,
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if _, err := store.Create(operation); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("Create(duplicate) error = %v, want duplicate guard", err)
	}
}

func TestRequestRestartPersistsHelperLaunchFailure(t *testing.T) {
	t.Parallel()

	homePaths := testHomePaths(t)
	cfg := testConfig(t, homePaths)
	d := newTestDaemon(t, homePaths, &cfg)
	d.config = cfg
	d.startedAt = time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC)
	d.pid = func() int { return 4242 }
	d.sessions = &fakeSessionManager{
		infos: []*session.Info{{ID: "sess-a"}, {ID: "sess-b"}},
	}
	d.executable = func() (string, error) { return "/usr/bin/compozy", nil }
	d.startDetached = func(context.Context, detachedStartRequest) (restartProcess, error) {
		return nil, errors.New("helper exploded")
	}
	var missingContext context.Context
	if _, err := d.RequestRestart(missingContext); err == nil || !strings.Contains(err.Error(), "context is required") {
		t.Fatalf("RequestRestart(nil context) error = %v", err)
	}
	entries, readErr := os.ReadDir(homePaths.RestartsDir)
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		t.Fatalf("os.ReadDir(restarts after rejected request) error = %v", readErr)
	}
	if len(entries) != 0 {
		t.Fatalf("restart artifacts after rejected request = %d, want 0", len(entries))
	}

	operation, err := d.RequestRestart(testutil.Context(t))
	if err == nil || !strings.Contains(err.Error(), "spawn relaunch helper") {
		t.Fatalf("RequestRestart() error = %v, want helper spawn failure", err)
	}
	if got, want := operation.Status, RestartStatusFailed; got != want {
		t.Fatalf("operation.Status = %q, want %q", got, want)
	}

	persisted, err := d.GetRestartOperation(testutil.Context(t), operation.OperationID)
	if err != nil {
		t.Fatalf("GetRestartOperation() error = %v", err)
	}
	if got, want := persisted.OldPID, 4242; got != want {
		t.Fatalf("persisted.OldPID = %d, want %d", got, want)
	}
	if got, want := persisted.ActiveSessionCount, 2; got != want {
		t.Fatalf("persisted.ActiveSessionCount = %d, want %d", got, want)
	}
	if got := persisted.NewPID; got != 0 {
		t.Fatalf("persisted.NewPID = %d, want 0 before successful replacement boot", got)
	}
	if !strings.Contains(persisted.FailureReason, "helper exploded") {
		t.Fatalf("persisted.FailureReason = %q, want helper spawn context", persisted.FailureReason)
	}
	if persisted.CompletedAt == nil {
		t.Fatal("persisted.CompletedAt = nil, want terminal failure timestamp")
	}
}

func TestRequestRestartExecutableFailurePersistsFailedOperation(t *testing.T) {
	t.Parallel()

	homePaths := testHomePaths(t)
	cfg := testConfig(t, homePaths)
	d := newTestDaemon(t, homePaths, &cfg)
	d.config = cfg
	d.startedAt = time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC)
	d.pid = func() int { return 4242 }
	d.executable = func() (string, error) { return "", errors.New("no executable") }

	operation, err := d.RequestRestart(testutil.Context(t))
	if err == nil || !strings.Contains(err.Error(), "resolve relaunch helper executable") {
		t.Fatalf("RequestRestart() error = %v, want executable failure", err)
	}
	if got, want := operation.Status, RestartStatusFailed; got != want {
		t.Fatalf("operation.Status = %q, want %q", got, want)
	}
	if !strings.Contains(operation.FailureReason, "no executable") {
		t.Fatalf("operation.FailureReason = %q, want executable failure", operation.FailureReason)
	}
}

func TestFailRestartOperationSurfacesPersistenceFailures(t *testing.T) {
	t.Parallel()

	store := newRestartStore(testHomePaths(t), sequentialTime([]time.Time{
		time.Date(2026, 4, 17, 12, 1, 0, 0, time.UTC),
	}))
	actionErr := errors.New("signal failed")

	_, err := failRestartOperation(store, RestartOperation{OperationID: "bad/id"}, "signal daemon shutdown", actionErr)
	if err == nil {
		t.Fatal("failRestartOperation() error = nil, want joined action and persistence failures")
	}
	if !errors.Is(err, actionErr) {
		t.Fatalf("failRestartOperation() error = %v, want wrapped action error", err)
	}
	if !strings.Contains(err.Error(), `persist failed restart operation "bad/id"`) {
		t.Fatalf("failRestartOperation() error = %q, want persistence failure context", err.Error())
	}
}

func TestRequestRestartWritesOperationBeforeShutdownSignal(t *testing.T) {
	t.Parallel()

	homePaths := testHomePaths(t)
	cfg := testConfig(t, homePaths)
	d := newTestDaemon(t, homePaths, &cfg)
	d.config = cfg
	d.startedAt = time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC)
	d.pid = func() int { return 4242 }
	d.sessions = &fakeSessionManager{
		infos: []*session.Info{{ID: "sess-a"}, {ID: "sess-b"}, {ID: "sess-c"}},
	}
	d.executable = func() (string, error) { return "/usr/bin/compozy", nil }

	var helperRequest detachedStartRequest
	d.startDetached = func(_ context.Context, req detachedStartRequest) (restartProcess, error) {
		helperRequest = req
		return restartProcessStub{pid: 9001}, nil
	}

	signalObserved := false
	d.signalProcess = func(pid int, sig syscall.Signal) error {
		signalObserved = true
		if got, want := pid, 4242; got != want {
			t.Fatalf("signal pid = %d, want %d", got, want)
		}
		if got, want := sig, syscall.SIGTERM; got != want {
			t.Fatalf("signal = %v, want %v", got, want)
		}

		store := newRestartStore(homePaths, d.now)
		operationID := envValue(helperRequest.sandbox, RestartOperationEnvKey)
		if strings.TrimSpace(operationID) == "" {
			t.Fatal("helper launch env did not include restart operation id")
		}
		persisted, err := store.Get(operationID)
		if err != nil {
			t.Fatalf("store.Get(%q) error = %v", operationID, err)
		}
		if got, want := persisted.Status, RestartStatusStopping; got != want {
			t.Fatalf("persisted.Status = %q, want %q before shutdown signal", got, want)
		}
		if got, want := persisted.OldPID, 4242; got != want {
			t.Fatalf("persisted.OldPID = %d, want %d before shutdown signal", got, want)
		}
		if got, want := persisted.ActiveSessionCount, 3; got != want {
			t.Fatalf("persisted.ActiveSessionCount = %d, want %d", got, want)
		}
		if got, want := persisted.OldSocketPath, cfg.Daemon.Socket; got != want {
			t.Fatalf("persisted.OldSocketPath = %q, want %q", got, want)
		}
		return nil
	}

	operation, err := d.RequestRestart(testutil.Context(t))
	if err != nil {
		t.Fatalf("RequestRestart() error = %v", err)
	}
	if !signalObserved {
		t.Fatal("signalProcess() was not called")
	}
	if got, want := helperRequest.logPath, homePaths.DaemonStdioLogFile; got != want {
		t.Fatalf("relaunch helper log path = %q, want %q", got, want)
	}
	if got, want := operation.Status, RestartStatusStopping; got != want {
		t.Fatalf("operation.Status = %q, want %q", got, want)
	}
}

func TestRequestRestartSignalFailurePersistsFailedOperation(t *testing.T) {
	t.Parallel()

	homePaths := testHomePaths(t)
	cfg := testConfig(t, homePaths)
	d := newTestDaemon(t, homePaths, &cfg)
	d.config = cfg
	d.startedAt = time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC)
	d.pid = func() int { return 4242 }
	d.sessions = &fakeSessionManager{
		infos: []*session.Info{{ID: "sess-a"}},
	}
	d.executable = func() (string, error) { return "/usr/bin/compozy", nil }
	d.startDetached = func(context.Context, detachedStartRequest) (restartProcess, error) {
		return restartProcessStub{pid: 9001}, nil
	}
	d.signalProcess = func(int, syscall.Signal) error {
		return errors.New("signal failed")
	}

	operation, err := d.RequestRestart(testutil.Context(t))
	if err == nil || !strings.Contains(err.Error(), "signal daemon shutdown") {
		t.Fatalf("RequestRestart() error = %v, want signal failure", err)
	}
	if got, want := operation.Status, RestartStatusFailed; got != want {
		t.Fatalf("operation.Status = %q, want %q", got, want)
	}
	if !strings.Contains(operation.FailureReason, "signal failed") {
		t.Fatalf("operation.FailureReason = %q, want signal failure", operation.FailureReason)
	}
}

func TestRelaunchHelperWaitsForReleaseBeforeLaunchingReplacement(t *testing.T) {
	t.Parallel()

	homePaths := testHomePaths(t)
	oldStartedAt := time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC)
	store := newRestartStore(homePaths, sequentialTime([]time.Time{
		time.Date(2026, 4, 17, 12, 1, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 2, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 3, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 4, 0, 0, time.UTC),
	}))

	operation, err := store.Create(RestartOperation{
		OperationID:        "restart-release-wait",
		Status:             RestartStatusPending,
		OldPID:             4242,
		OldStartedAt:       oldStartedAt,
		OldSocketPath:      homePaths.DaemonSocket,
		ActiveSessionCount: 1,
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	operation, err = store.Transition(operation.OperationID, restartTransition{status: RestartStatusStopping})
	if err != nil {
		t.Fatalf("Transition(stopping) error = %v", err)
	}

	lock, err := AcquireLock(homePaths.DaemonLock, operation.OldPID)
	if err != nil {
		t.Fatalf("AcquireLock() error = %v", err)
	}
	t.Cleanup(func() {
		if releaseErr := lock.Release(); releaseErr != nil {
			t.Errorf("lock.Release() cleanup error = %v", releaseErr)
		}
	})
	if err := WriteInfo(homePaths.DaemonInfo, Info{
		PID:       operation.OldPID,
		Port:      2123,
		StartedAt: operation.OldStartedAt,
	}); err != nil {
		t.Fatalf("WriteInfo() error = %v", err)
	}
	if err := os.WriteFile(operation.OldSocketPath, []byte("busy"), 0o600); err != nil {
		t.Fatalf("os.WriteFile(old socket marker) error = %v", err)
	}

	var oldAlive atomic.Bool
	oldAlive.Store(true)

	launchStarted := make(chan struct{})
	observedOldAlive := make(chan struct{})
	var observedOldAliveOnce atomic.Bool
	allowExit := make(chan struct{})
	helper := newRelaunchHelper(&RelaunchHelperConfig{
		HomePaths:      homePaths,
		OperationID:    operation.OperationID,
		PollInterval:   10 * time.Millisecond,
		ReleaseTimeout: time.Second,
		ReadyTimeout:   time.Second,
	})
	helper.processAlive = func(int) bool {
		if !oldAlive.Load() {
			return false
		}
		if observedOldAliveOnce.CompareAndSwap(false, true) {
			close(observedOldAlive)
		}
		return true
	}
	helper.startDetached = func(_ context.Context, req detachedStartRequest) (restartProcess, error) {
		// The replacement holds this file for its lifetime, so it cannot be the rotated log.
		if req.logPath != homePaths.DaemonStdioLogFile {
			t.Errorf("replacement log path = %q, want %q", req.logPath, homePaths.DaemonStdioLogFile)
		}
		close(launchStarted)
		if _, err := store.Transition(operation.OperationID, restartTransition{
			status: RestartStatusReady,
			newPID: 9393,
		}); err != nil {
			return nil, err
		}
		return restartProcessStub{
			pid: 9393,
			wait: func() error {
				<-allowExit
				return nil
			},
		}, nil
	}

	runCtx, cancel := context.WithTimeout(testutil.Context(t), 2*time.Second)
	defer cancel()
	resultCh := make(chan error, 1)
	go func() {
		resultCh <- helper.run(runCtx)
	}()

	select {
	case <-observedOldAlive:
	case <-runCtx.Done():
		t.Fatalf("helper.run() did not observe the old daemon before timeout: %v", runCtx.Err())
	}

	select {
	case <-launchStarted:
		t.Fatal("replacement launch started before singleton resources were released")
	default:
	}

	oldAlive.Store(false)
	if err := os.Remove(operation.OldSocketPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("os.Remove(old socket) error = %v", err)
	}
	// A watchdog exit leaves the original discovery record behind.
	if err := lock.Release(); err != nil {
		t.Fatalf("lock.Release() error = %v", err)
	}

	if err := <-resultCh; err != nil {
		t.Fatalf("helper.run() error = %v", err)
	}
	close(allowExit)

	persisted, err := store.Get(operation.OperationID)
	if err != nil {
		t.Fatalf("store.Get() error = %v", err)
	}
	if got, want := persisted.Status, RestartStatusReady; got != want {
		t.Fatalf("persisted.Status = %q, want %q", got, want)
	}
}

func TestRelaunchHelperReturnsWithoutWorkForTerminalFailure(t *testing.T) {
	t.Parallel()

	homePaths := testHomePaths(t)
	store := newRestartStore(homePaths, sequentialTime([]time.Time{
		time.Date(2026, 4, 17, 12, 1, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 2, 0, 0, time.UTC),
	}))
	operation, err := store.Create(RestartOperation{
		OperationID:        "restart-terminal-failure",
		Status:             RestartStatusPending,
		OldPID:             4242,
		OldStartedAt:       time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC),
		OldSocketPath:      homePaths.DaemonSocket,
		ActiveSessionCount: 0,
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	_, err = store.Transition(operation.OperationID, restartTransition{
		status:        RestartStatusFailed,
		failureReason: "already failed",
	})
	if err != nil {
		t.Fatalf("Transition(failed) error = %v", err)
	}

	helper := newRelaunchHelper(&RelaunchHelperConfig{
		HomePaths:   homePaths,
		OperationID: operation.OperationID,
	})
	helper.startDetached = func(context.Context, detachedStartRequest) (restartProcess, error) {
		t.Fatal("helper.startDetached() was called for an already-terminal operation")
		return nil, nil
	}
	var missingContext context.Context
	if err := helper.run(missingContext); err == nil || !strings.Contains(err.Error(), "context is required") {
		t.Fatalf("helper.run(nil context) error = %v", err)
	}

	if err := helper.run(testutil.Context(t)); err != nil {
		t.Fatalf("helper.run() error = %v, want nil for terminal operation", err)
	}
}

func TestRelaunchHelperExecutableFailurePersistsFailedOperation(t *testing.T) {
	t.Parallel()

	homePaths := testHomePaths(t)
	store := newRestartStore(homePaths, sequentialTime([]time.Time{
		time.Date(2026, 4, 17, 12, 1, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 2, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 3, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 4, 0, 0, time.UTC),
	}))
	operation, err := store.Create(RestartOperation{
		OperationID:        "restart-helper-exec-failure",
		Status:             RestartStatusPending,
		OldPID:             999999,
		OldStartedAt:       time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC),
		OldSocketPath:      homePaths.DaemonSocket,
		ActiveSessionCount: 0,
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	operation, err = store.Transition(operation.OperationID, restartTransition{status: RestartStatusStopping})
	if err != nil {
		t.Fatalf("Transition(stopping) error = %v", err)
	}

	helper := newRelaunchHelper(&RelaunchHelperConfig{
		HomePaths:      homePaths,
		OperationID:    operation.OperationID,
		PollInterval:   10 * time.Millisecond,
		ReleaseTimeout: 200 * time.Millisecond,
		ReadyTimeout:   200 * time.Millisecond,
		Executable: func() (string, error) {
			return "", errors.New("missing replacement binary")
		},
	})
	helper.processAlive = func(int) bool { return false }

	err = helper.run(testutil.Context(t))
	if err == nil || !strings.Contains(err.Error(), "resolve replacement executable") {
		t.Fatalf("helper.run() error = %v, want executable failure", err)
	}

	persisted, err := store.Get(operation.OperationID)
	if err != nil {
		t.Fatalf("store.Get() error = %v", err)
	}
	if got, want := persisted.Status, RestartStatusFailed; got != want {
		t.Fatalf("persisted.Status = %q, want %q", got, want)
	}
}

func TestRelaunchHelperReleaseTimeoutPersistsFailure(t *testing.T) {
	t.Parallel()

	homePaths := testHomePaths(t)
	store := newRestartStore(homePaths, sequentialTime([]time.Time{
		time.Date(2026, 4, 17, 12, 1, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 2, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 3, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 4, 0, 0, time.UTC),
	}))
	operation, err := store.Create(RestartOperation{
		OperationID:        "restart-release-timeout",
		Status:             RestartStatusPending,
		OldPID:             4242,
		OldStartedAt:       time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC),
		OldSocketPath:      homePaths.DaemonSocket,
		ActiveSessionCount: 0,
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	operation, err = store.Transition(operation.OperationID, restartTransition{status: RestartStatusStopping})
	if err != nil {
		t.Fatalf("Transition(stopping) error = %v", err)
	}

	helper := newRelaunchHelper(&RelaunchHelperConfig{
		HomePaths:      homePaths,
		OperationID:    operation.OperationID,
		PollInterval:   10 * time.Millisecond,
		ReleaseTimeout: 50 * time.Millisecond,
		ReadyTimeout:   50 * time.Millisecond,
	})
	helper.processAlive = func(int) bool { return true }
	helper.inspectProcess = func(int) (procutil.ScannedProcess, error) {
		return procutil.ScannedProcess{StartedAt: operation.OldStartedAt}, nil
	}
	helper.startDetached = func(context.Context, detachedStartRequest) (restartProcess, error) {
		t.Fatal("helper.startDetached() was called before release conditions were met")
		return nil, nil
	}

	err = helper.run(testutil.Context(t))
	if err == nil || !strings.Contains(err.Error(), "release wait timed out") {
		t.Fatalf("helper.run() error = %v, want release timeout", err)
	}

	persisted, err := store.Get(operation.OperationID)
	if err != nil {
		t.Fatalf("store.Get() error = %v", err)
	}
	if got, want := persisted.Status, RestartStatusFailed; got != want {
		t.Fatalf("persisted.Status = %q, want %q", got, want)
	}
}

func TestRelaunchHelperStoppingTimeoutPersistsFailure(t *testing.T) {
	t.Parallel()

	homePaths := testHomePaths(t)
	store := newRestartStore(homePaths, sequentialTime([]time.Time{
		time.Date(2026, 4, 17, 12, 1, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 2, 0, 0, time.UTC),
	}))
	operation, err := store.Create(RestartOperation{
		OperationID:        "restart-stopping-timeout",
		Status:             RestartStatusPending,
		OldPID:             4242,
		OldStartedAt:       time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC),
		OldSocketPath:      homePaths.DaemonSocket,
		ActiveSessionCount: 0,
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	helper := newRelaunchHelper(&RelaunchHelperConfig{
		HomePaths:      homePaths,
		OperationID:    operation.OperationID,
		PollInterval:   10 * time.Millisecond,
		ReleaseTimeout: 50 * time.Millisecond,
		ReadyTimeout:   50 * time.Millisecond,
	})
	helper.startDetached = func(context.Context, detachedStartRequest) (restartProcess, error) {
		t.Fatal("helper.startDetached() was called before restart entered stopping")
		return nil, nil
	}

	err = helper.run(testutil.Context(t))
	if err == nil || !strings.Contains(err.Error(), "restart operation did not enter stopping before timeout") {
		t.Fatalf("helper.run() error = %v, want stopping timeout", err)
	}

	persisted, err := store.Get(operation.OperationID)
	if err != nil {
		t.Fatalf("store.Get() error = %v", err)
	}
	if got, want := persisted.Status, RestartStatusFailed; got != want {
		t.Fatalf("persisted.Status = %q, want %q", got, want)
	}
	if !strings.Contains(persisted.FailureReason, "did not enter stopping before timeout") {
		t.Fatalf("persisted.FailureReason = %q, want stopping timeout", persisted.FailureReason)
	}
}

func TestRelaunchHelperReleaseConditionsMetBranches(t *testing.T) {
	t.Parallel()

	baseOperation := RestartOperation{
		OperationID:   "restart-release-branches",
		OldPID:        4242,
		OldStartedAt:  time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC),
		OldSocketPath: filepath.Join(t.TempDir(), "daemon.sock"),
	}

	t.Run("Should remove stale discovery after PID reuse under the singleton lock", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("requires a Unix socket")
		}
		paths := testHomePaths(t)
		op := baseOperation
		op.OldSocketPath = paths.DaemonSocket
		listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: op.OldSocketPath, Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		listener.SetUnlinkOnClose(false)
		if err := listener.Close(); err != nil {
			t.Fatal(err)
		}
		if err := WriteInfo(
			paths.DaemonInfo,
			Info{PID: op.OldPID, StartedAt: op.OldStartedAt, Socket: op.OldSocketPath},
		); err != nil {
			t.Fatal(err)
		}
		helper := newRelaunchHelper(&RelaunchHelperConfig{HomePaths: paths})
		helper.processAlive = func(int) bool { return true }
		helper.inspectProcess = func(int) (procutil.ScannedProcess, error) {
			return procutil.ScannedProcess{StartedAt: op.OldStartedAt}, nil
		}
		if released, err := helper.releaseConditionsMet(t.Context(), op); err != nil || released {
			t.Fatalf("live owner released=%t, err=%v", released, err)
		}
		helper.inspectProcess = func(int) (procutil.ScannedProcess, error) {
			return procutil.ScannedProcess{StartedAt: op.OldStartedAt.Add(time.Hour)}, nil
		}
		socket, err := os.Lstat(op.OldSocketPath)
		if err != nil {
			t.Fatal(err)
		}
		lock, err := AcquireLock(paths.DaemonLock, os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		released, probeErr := helper.releaseConditionsMet(t.Context(), op)
		if err := lock.Release(); err != nil {
			t.Fatal(err)
		}
		if probeErr != nil || released {
			t.Fatalf("occupied lock released=%t, err=%v", released, probeErr)
		}
		canceled, cancel := context.WithCancel(t.Context())
		cancel()
		if released, err := helper.releaseConditionsMet(canceled, op); released || !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled release=%t, err=%v", released, err)
		}
		if current, err := os.Lstat(op.OldSocketPath); err != nil || !os.SameFile(socket, current) {
			t.Fatalf("socket changed before release: %v", err)
		}
		current, err := ReadInfo(paths.DaemonInfo)
		if err != nil || op.hasFreshDaemonInfo(current) || current.Socket != op.OldSocketPath {
			t.Fatalf("discovery changed before release: %+v, %v", current, err)
		}
		if released, err := helper.releaseConditionsMet(t.Context(), op); err != nil || !released {
			t.Fatalf("stale owner released=%t, err=%v", released, err)
		}
		for _, path := range []string{op.OldSocketPath, paths.DaemonInfo} {
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("stale discovery %s: %v", path, err)
			}
		}
	})
	t.Run("Should preserve a regular file at the old socket path", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		operation := baseOperation
		operation.OldSocketPath = filepath.Join(t.TempDir(), "daemon.sock")
		if err := os.WriteFile(operation.OldSocketPath, []byte("busy"), 0o600); err != nil {
			t.Fatalf("os.WriteFile(socket) error = %v", err)
		}

		helper := newRelaunchHelper(&RelaunchHelperConfig{HomePaths: homePaths})
		helper.processAlive = func(int) bool { return false }

		released, err := helper.releaseConditionsMet(t.Context(), operation)
		if err != nil {
			t.Fatalf("releaseConditionsMet() error = %v", err)
		}
		if released {
			t.Fatal("releaseConditionsMet() = true, want false while socket exists")
		}
	})

	t.Run("Should preserve the discovery record of another daemon", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		helper := newRelaunchHelper(&RelaunchHelperConfig{HomePaths: homePaths})
		helper.processAlive = func(int) bool { return false }

		if err := WriteInfo(homePaths.DaemonInfo, Info{
			PID:       7777,
			Port:      4123,
			StartedAt: time.Date(2026, 4, 17, 12, 1, 0, 0, time.UTC),
		}); err != nil {
			t.Fatalf("WriteInfo() error = %v", err)
		}

		released, err := helper.releaseConditionsMet(t.Context(), baseOperation)
		if err != nil {
			t.Fatalf("releaseConditionsMet() error = %v", err)
		}
		if released {
			t.Fatal("releaseConditionsMet() = true, want false while daemon info exists")
		}
	})

	t.Run("Should Daemon lock still held", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		helper := newRelaunchHelper(&RelaunchHelperConfig{HomePaths: homePaths})
		helper.processAlive = func(int) bool { return false }
		helper.acquireLock = func(string, int) (*Lock, error) {
			return nil, errAlreadyRunning{pid: 5151}
		}

		released, err := helper.releaseConditionsMet(t.Context(), baseOperation)
		if err != nil {
			t.Fatalf("releaseConditionsMet() error = %v", err)
		}
		if released {
			t.Fatal("releaseConditionsMet() = true, want false while lock is held")
		}
	})

	t.Run("Should Lock probe release failure", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		helper := newRelaunchHelper(&RelaunchHelperConfig{HomePaths: homePaths})
		helper.processAlive = func(int) bool { return false }
		helper.acquireLock = func(string, int) (*Lock, error) {
			return &Lock{
				path: homePaths.DaemonLock,
				releaseFn: func() error {
					return errors.New("lock release probe failed")
				},
			}, nil
		}

		released, err := helper.releaseConditionsMet(t.Context(), baseOperation)
		if err == nil || !strings.Contains(err.Error(), "lock release probe failed") {
			t.Fatalf("releaseConditionsMet() error = %v, want release probe failure", err)
		}
		if released {
			t.Fatal("releaseConditionsMet() = true, want false on release probe failure")
		}
	})

	t.Run("Should Unexpected lock probe error", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		helper := newRelaunchHelper(&RelaunchHelperConfig{HomePaths: homePaths})
		helper.processAlive = func(int) bool { return false }
		helper.acquireLock = func(string, int) (*Lock, error) {
			return nil, errors.New("probe blew up")
		}

		released, err := helper.releaseConditionsMet(t.Context(), baseOperation)
		if err == nil || !strings.Contains(err.Error(), "probe blew up") {
			t.Fatalf("releaseConditionsMet() error = %v, want probe failure", err)
		}
		if released {
			t.Fatal("releaseConditionsMet() = true, want false on probe failure")
		}
	})
}

func TestMarkRestartReadyRequiresFreshDaemonInfo(t *testing.T) {
	t.Parallel()

	homePaths := testHomePaths(t)
	cfg := testConfig(t, homePaths)
	d := newTestDaemon(t, homePaths, &cfg)
	d.config = cfg

	oldStartedAt := time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC)
	store := newRestartStore(homePaths, sequentialTime([]time.Time{
		time.Date(2026, 4, 17, 12, 1, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 2, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 3, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 4, 0, 0, time.UTC),
	}))

	operation, err := store.Create(RestartOperation{
		OperationID:        "restart-ready-freshness",
		Status:             RestartStatusPending,
		OldPID:             4242,
		OldStartedAt:       oldStartedAt,
		OldSocketPath:      homePaths.DaemonSocket,
		ActiveSessionCount: 1,
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	operation, err = store.Transition(operation.OperationID, restartTransition{status: RestartStatusStopping})
	if err != nil {
		t.Fatalf("Transition(stopping) error = %v", err)
	}
	operation, err = store.Transition(operation.OperationID, restartTransition{status: RestartStatusWaitingRelease})
	if err != nil {
		t.Fatalf("Transition(waiting_release) error = %v", err)
	}
	operation, err = store.Transition(operation.OperationID, restartTransition{status: RestartStatusStarting})
	if err != nil {
		t.Fatalf("Transition(starting) error = %v", err)
	}

	d.getenv = func(key string) string {
		if key == RestartOperationEnvKey {
			return operation.OperationID
		}
		return ""
	}

	sameInfo := Info{
		PID:       operation.OldPID,
		Port:      2123,
		StartedAt: operation.OldStartedAt,
	}
	if err := d.markRestartReadyIfRequested(sameInfo); err == nil {
		t.Fatal("markRestartReadyIfRequested() error = nil, want stale discovery rejection")
	}

	stillStarting, err := store.Get(operation.OperationID)
	if err != nil {
		t.Fatalf("store.Get() after stale info error = %v", err)
	}
	if got, want := stillStarting.Status, RestartStatusStarting; got != want {
		t.Fatalf("stillStarting.Status = %q, want %q", got, want)
	}
	if got := stillStarting.NewPID; got != 0 {
		t.Fatalf("stillStarting.NewPID = %d, want 0 before success", got)
	}

	freshInfo := Info{
		PID:       9393,
		Port:      2123,
		StartedAt: operation.OldStartedAt.Add(time.Second),
	}
	if err := d.markRestartReadyIfRequested(freshInfo); err != nil {
		t.Fatalf("markRestartReadyIfRequested(fresh) error = %v", err)
	}

	ready, err := store.Get(operation.OperationID)
	if err != nil {
		t.Fatalf("store.Get() ready error = %v", err)
	}
	if got, want := ready.Status, RestartStatusReady; got != want {
		t.Fatalf("ready.Status = %q, want %q", got, want)
	}
	if got, want := ready.NewPID, 9393; got != want {
		t.Fatalf("ready.NewPID = %d, want %d", got, want)
	}
	t.Run("Should withhold ready while booting", func(t *testing.T) {
		d.admission.BeginBoot(t.Context())
		if _, err := d.GetRestartOperation(t.Context(), operation.OperationID); !errors.Is(err, admission.ErrStarting) {
			t.Fatalf("booting responder reported ready: %v", err)
		}
	})
	t.Run("Should withhold ready while draining", func(t *testing.T) {
		d.admission.FinishBoot()
		d.admission.Drain()
		if _, err := d.GetRestartOperation(t.Context(), operation.OperationID); !errors.Is(err, admission.ErrDraining) {
			t.Fatalf("draining responder reported ready: %v", err)
		}
	})
	t.Run("Should report ready while accepting work", func(t *testing.T) {
		d.admission.Undrain()
		if got, err := d.GetRestartOperation(
			t.Context(),
			operation.OperationID,
		); err != nil ||
			got.Status != RestartStatusReady {
			t.Fatalf("active responder readiness=%+v err=%v", got, err)
		}
	})
}

func TestWaitForReadyReturnsFailureContextWhenPollingReadBreaks(t *testing.T) {
	t.Parallel()

	homePaths := testHomePaths(t)
	store := newRestartStore(homePaths, sequentialTime([]time.Time{
		time.Date(2026, 4, 17, 12, 1, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 2, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 3, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 4, 0, 0, time.UTC),
	}))
	operation, err := store.Create(RestartOperation{
		OperationID:        "restart-read-failure",
		Status:             RestartStatusPending,
		OldPID:             4242,
		OldStartedAt:       time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC),
		OldSocketPath:      homePaths.DaemonSocket,
		ActiveSessionCount: 1,
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	for _, status := range []RestartStatus{
		RestartStatusStopping,
		RestartStatusWaitingRelease,
		RestartStatusStarting,
	} {
		operation, err = store.Transition(operation.OperationID, restartTransition{status: status})
		if err != nil {
			t.Fatalf("Transition(%s) error = %v", status, err)
		}
	}

	if err := os.RemoveAll(homePaths.RestartsDir); err != nil {
		t.Fatalf("os.RemoveAll(%q) error = %v", homePaths.RestartsDir, err)
	}
	if err := os.WriteFile(homePaths.RestartsDir, []byte("broken"), 0o600); err != nil {
		t.Fatalf("os.WriteFile(%q) error = %v", homePaths.RestartsDir, err)
	}

	waitBlocked := make(chan struct{})
	helper := newRelaunchHelper(&RelaunchHelperConfig{
		HomePaths:    homePaths,
		OperationID:  operation.OperationID,
		PollInterval: 5 * time.Millisecond,
		ReadyTimeout: 100 * time.Millisecond,
	})
	err = helper.waitForReady(testutil.Context(t), store, operation.OperationID, restartProcessStub{
		pid: 9393,
		wait: func() error {
			<-waitBlocked
			return nil
		},
	})
	close(waitBlocked)

	if err == nil || !strings.Contains(err.Error(), `load restart operation "restart-read-failure"`) {
		t.Fatalf("waitForReady() error = %v, want restart-operation read failure context", err)
	}
}

// TestWaitForReadyPreservesCancellationCause verifies canceling an observer does not claim the replacement failed.
func TestWaitForReadyPreservesCancellationCause(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve cancellation without failing a live replacement", func(t *testing.T) {
		t.Parallel()
		homePaths := testHomePaths(t)
		store := newRestartStore(homePaths, sequentialTime([]time.Time{
			time.Date(2026, 4, 17, 12, 1, 0, 0, time.UTC),
			time.Date(2026, 4, 17, 12, 2, 0, 0, time.UTC),
			time.Date(2026, 4, 17, 12, 3, 0, 0, time.UTC),
			time.Date(2026, 4, 17, 12, 4, 0, 0, time.UTC),
		}))
		operation, err := store.Create(RestartOperation{
			OperationID:        "restart-ready-canceled",
			Status:             RestartStatusPending,
			OldPID:             4242,
			OldStartedAt:       time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC),
			OldSocketPath:      homePaths.DaemonSocket,
			ActiveSessionCount: 1,
		})
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		for _, status := range []RestartStatus{
			RestartStatusStopping,
			RestartStatusWaitingRelease,
			RestartStatusStarting,
		} {
			operation, err = store.Transition(operation.OperationID, restartTransition{status: status})
			if err != nil {
				t.Fatalf("Transition(%s) error = %v", status, err)
			}
		}

		waitBlocked := make(chan struct{})
		helper := newRelaunchHelper(&RelaunchHelperConfig{
			HomePaths:     homePaths,
			OperationID:   operation.OperationID,
			PollInterval:  5 * time.Millisecond,
			ReadyTimeout:  time.Second,
			ExitDrainWait: 50 * time.Millisecond,
		})
		var missingContext context.Context
		if err := helper.waitForReady(missingContext, store, operation.OperationID, restartProcessStub{
			pid: 9393,
			wait: func() error {
				return errors.New("replacement should not be observed without context")
			},
		}); err == nil || !strings.Contains(err.Error(), "context is required") {
			t.Fatalf("waitForReady(nil context) error = %v", err)
		}
		ctx, cancel := context.WithCancelCause(testutil.Context(t))
		cancel(errors.New("operator canceled restart"))

		err = helper.waitForReady(ctx, store, operation.OperationID, restartProcessStub{
			pid: 9393,
			wait: func() error {
				<-waitBlocked
				return nil
			},
		})
		close(waitBlocked)

		if err == nil {
			t.Fatal("waitForReady(canceled) error = nil, want cancellation error")
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("waitForReady(canceled) error = %v, want context.Canceled", err)
		}
		if !strings.Contains(err.Error(), "operator canceled restart") ||
			!strings.Contains(err.Error(), "replacement daemon readiness canceled") {
			t.Fatalf("waitForReady(canceled) error = %v, want cancellation cause", err)
		}
		if strings.Contains(err.Error(), "did not become ready before timeout") {
			t.Fatalf("waitForReady(canceled) error = %v, want cancellation instead of timeout", err)
		}

		persisted, err := store.Get(operation.OperationID)
		if err != nil {
			t.Fatalf("store.Get() error = %v", err)
		}
		if got, want := persisted.Status, RestartStatusStarting; got != want {
			t.Fatalf("persisted.Status = %q, want %q", got, want)
		}
		if persisted.FailureReason != "" {
			t.Fatalf(
				"persisted.FailureReason = %q, want no persisted failure for an observation cancellation",
				persisted.FailureReason,
			)
		}
	})
}

func TestRestartOperationFreshInfoCheck(t *testing.T) {
	t.Parallel()

	operation := RestartOperation{
		OldPID:       4242,
		OldStartedAt: time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC),
	}

	if operation.hasFreshDaemonInfo(Info{}) {
		t.Fatal("hasFreshDaemonInfo(invalid info) = true, want false")
	}
	if !operation.hasFreshDaemonInfo(Info{
		PID:       4242,
		Port:      2123,
		StartedAt: operation.OldStartedAt.Add(time.Second),
	}) {
		t.Fatal("hasFreshDaemonInfo(same pid new start time) = false, want true")
	}
}

func TestRestartOperationIDFromEnvTrimsWhitespace(t *testing.T) {
	t.Parallel()

	got := restartOperationIDFromEnv(func(string) string { return "  restart-op  " })
	if want := "restart-op"; got != want {
		t.Fatalf("restartOperationIDFromEnv() = %q, want %q", got, want)
	}
}

func TestRestartOperationIDFromEnvHandlesNilGetter(t *testing.T) {
	t.Parallel()

	if got := restartOperationIDFromEnv(nil); got != "" {
		t.Fatalf("restartOperationIDFromEnv(nil) = %q, want empty string", got)
	}
}

type restartProcessStub struct {
	pid  int
	wait func() error
}

func (p restartProcessStub) PID() int {
	if p.pid <= 0 {
		return 1
	}
	return p.pid
}

func (p restartProcessStub) Wait() error {
	if p.wait != nil {
		return p.wait()
	}
	return nil
}

func envValue(sandbox []string, key string) string {
	prefix := key + "="
	for _, entry := range sandbox {
		if after, ok := strings.CutPrefix(entry, prefix); ok {
			return after
		}
	}
	return ""
}

func TestWithRestartOperationEnvReplacesAndAppends(t *testing.T) {
	t.Parallel()

	updated := withRestartOperationEnv([]string{"A=1", RestartOperationEnvKey + "=old"}, "new")
	if got, want := envValue(updated, RestartOperationEnvKey), "new"; got != want {
		t.Fatalf("envValue(updated) = %q, want %q", got, want)
	}

	appended := withRestartOperationEnv([]string{"A=1"}, "new")
	if got, want := envValue(appended, RestartOperationEnvKey), "new"; got != want {
		t.Fatalf("envValue(appended) = %q, want %q", got, want)
	}
}

func sequentialTime(values []time.Time) func() time.Time {
	var index atomic.Int64
	return func() time.Time {
		i := max(int(index.Add(1))-1, 0)
		if i >= len(values) {
			return values[len(values)-1]
		}
		return values[i]
	}
}

func TestWithTimeoutCapHonorsEarlierDeadlineAndShortensLongerParent(t *testing.T) {
	t.Parallel()

	baseCtx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	sameCtx, sameCancel := withTimeoutCap(baseCtx, time.Second)
	defer sameCancel()
	if sameCtx != baseCtx {
		t.Fatal("withTimeoutCap(later timeout) returned a different context")
	}

	shortenedCtx, shortenedCancel := withTimeoutCap(baseCtx, 10*time.Millisecond)
	defer shortenedCancel()
	if shortenedCtx == baseCtx {
		t.Fatal("withTimeoutCap(shorter timeout) returned the parent context")
	}
	shortenedDeadline, ok := shortenedCtx.Deadline()
	if !ok {
		t.Fatal("withTimeoutCap(shorter timeout) did not add a deadline")
	}
	parentDeadline, ok := baseCtx.Deadline()
	if !ok {
		t.Fatal("baseCtx.Deadline() missing")
	}
	if !shortenedDeadline.Before(parentDeadline) {
		t.Fatalf("shortened deadline %v is not earlier than parent deadline %v", shortenedDeadline, parentDeadline)
	}

	derivedCtx, derivedCancel := withTimeoutCap(t.Context(), 50*time.Millisecond)
	defer derivedCancel()
	deadline, ok := derivedCtx.Deadline()
	if !ok {
		t.Fatal("withTimeoutCap(background) did not add a deadline")
	}
	if time.Until(deadline) <= 0 {
		t.Fatalf("derived deadline %v is not in the future", deadline)
	}
}

func TestRunRelaunchHelperReplacementFailurePersistsFailedOperation(t *testing.T) {
	t.Parallel()

	homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
	if err != nil {
		t.Fatalf("ResolveHomePathsFrom() error = %v", err)
	}
	if err := compozyconfig.EnsureHomeLayout(homePaths); err != nil {
		t.Fatalf("EnsureHomeLayout() error = %v", err)
	}

	store := newRestartStore(homePaths, sequentialTime([]time.Time{
		time.Date(2026, 4, 17, 12, 1, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 2, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 3, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 4, 0, 0, time.UTC),
	}))
	operation, err := store.Create(RestartOperation{
		OperationID:        "restart-helper-failure",
		Status:             RestartStatusPending,
		OldPID:             4242,
		OldStartedAt:       time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC),
		OldSocketPath:      homePaths.DaemonSocket,
		ActiveSessionCount: 4,
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	operation, err = store.Transition(operation.OperationID, restartTransition{status: RestartStatusStopping})
	if err != nil {
		t.Fatalf("Transition(stopping) error = %v", err)
	}

	helper := newRelaunchHelper(&RelaunchHelperConfig{
		HomePaths:      homePaths,
		OperationID:    operation.OperationID,
		PollInterval:   10 * time.Millisecond,
		ReleaseTimeout: 500 * time.Millisecond,
		ReadyTimeout:   500 * time.Millisecond,
	})
	helper.processAlive = func(int) bool { return false }
	helper.startDetached = func(context.Context, detachedStartRequest) (restartProcess, error) {
		return restartProcessStub{
			pid: 9393,
			wait: func() error {
				return errors.New("replacement boot failed")
			},
		}, nil
	}

	if err := helper.run(testutil.Context(t)); err == nil || !errors.Is(err, errReplacementDaemonExitedBeforeReady) {
		t.Fatalf("helper.run() error = %v, want replacement-daemon exit sentinel", err)
	}

	persisted, err := store.Get(operation.OperationID)
	if err != nil {
		t.Fatalf("store.Get() error = %v", err)
	}
	if got, want := persisted.Status, RestartStatusFailed; got != want {
		t.Fatalf("persisted.Status = %q, want %q", got, want)
	}
	if got := persisted.NewPID; got != 0 {
		t.Fatalf("persisted.NewPID = %d, want 0 when replacement never became ready", got)
	}
	if !strings.Contains(persisted.FailureReason, "replacement boot failed") {
		t.Fatalf("persisted.FailureReason = %q, want replacement failure", persisted.FailureReason)
	}
}

func TestRunRelaunchHelperWrapperUsesDefaultLauncherAndPersistsFailure(t *testing.T) {
	t.Parallel()

	homePaths := testHomePaths(t)
	store := newRestartStore(homePaths, sequentialTime([]time.Time{
		time.Date(2026, 4, 17, 12, 1, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 2, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 3, 0, 0, time.UTC),
		time.Date(2026, 4, 17, 12, 4, 0, 0, time.UTC),
	}))
	operation, err := store.Create(RestartOperation{
		OperationID:        "restart-wrapper-defaults",
		Status:             RestartStatusPending,
		OldPID:             999999,
		OldStartedAt:       time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC),
		OldSocketPath:      homePaths.DaemonSocket,
		ActiveSessionCount: 0,
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	operation, err = store.Transition(operation.OperationID, restartTransition{status: RestartStatusStopping})
	if err != nil {
		t.Fatalf("Transition(stopping) error = %v", err)
	}

	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "compozy-helper.sh")
	script := "#!/bin/sh\nexit 0\n"
	mode := os.FileMode(0o755)
	if runtime.GOOS == "windows" {
		scriptPath = filepath.Join(dir, "compozy-helper.cmd")
		script = "@echo off\r\nexit /b 0\r\n"
		mode = 0o600
	}
	if err := os.WriteFile(scriptPath, []byte(script), mode); err != nil {
		t.Fatalf("os.WriteFile(script) error = %v", err)
	}

	err = RunRelaunchHelper(testutil.Context(t), &RelaunchHelperConfig{
		HomePaths:      homePaths,
		OperationID:    operation.OperationID,
		Executable:     func() (string, error) { return scriptPath, nil },
		Sandbox:        []string{"PATH=" + os.Getenv("PATH")},
		PollInterval:   10 * time.Millisecond,
		ReleaseTimeout: 200 * time.Millisecond,
		ReadyTimeout:   200 * time.Millisecond,
	})
	if err == nil || !errors.Is(err, errReplacementDaemonExitedBeforeReady) {
		t.Fatalf("RunRelaunchHelper() error = %v, want replacement-daemon exit sentinel", err)
	}

	persisted, err := store.Get(operation.OperationID)
	if err != nil {
		t.Fatalf("store.Get() error = %v", err)
	}
	if got, want := persisted.Status, RestartStatusFailed; got != want {
		t.Fatalf("persisted.Status = %q, want %q", got, want)
	}
}

// Invariant: an atomic update does not redirect relaunch to the renamed old executable.
func TestRestartExecutableSurvivesBinarySwap(t *testing.T) {
	if binary := os.Getenv("COMPOZY_RESTART_EXECUTABLE_PROBE"); binary != "" {
		d := &Daemon{}
		d.applySystemDefaults()
		helper := newRelaunchHelper(&RelaunchHelperConfig{Executable: os.Executable})
		if err := os.Rename(binary, binary+".old"); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(binary, []byte("replacement"), 0o700); err != nil {
			t.Fatal(err)
		}
		got, err := d.executable()
		if err != nil || got != binary {
			t.Fatalf("restart executable after swap = %q, %v; want %q", got, err, binary)
		}
		if got, err := helper.cfg.Executable(); err != nil || got != binary {
			t.Fatalf("replacement executable after swap = %q, %v; want %q", got, err, binary)
		}
		return
	}
	t.Run("Should retain the installation path after the running executable is renamed", func(t *testing.T) {
		t.Parallel()
		binary, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		contents, err := os.ReadFile(binary)
		if err != nil {
			t.Fatal(err)
		}
		root, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		probe := filepath.Join(root, "restart-probe"+filepath.Ext(binary))
		if err := os.WriteFile(probe, contents, 0o700); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), probe, "-test.run=^TestRestartExecutableSurvivesBinarySwap$")
		cmd.Env = append(os.Environ(), "COMPOZY_RESTART_EXECUTABLE_PROBE="+probe)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("binary swap probe: %v\n%s", err, output)
		}
	})

	t.Run("Should report and relaunch the installed version when the backup is gone", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("the version probe fixture uses a POSIX shell")
		}
		installPath := filepath.Join(t.TempDir(), "compozy")
		backupPath := filepath.Join(filepath.Dir(installPath), ".compozy.compozy-backup-123")
		if err := os.WriteFile(installPath, []byte("#!/bin/sh\nprintf 'compozy 1.2.3\\n'\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		homePaths := testHomePaths(t)
		d := newTestDaemon(t, homePaths, testConfigPtr(t, homePaths))
		d.executable = func() (string, error) { return backupPath, nil }
		d.runtimeInstall = newRuntimeInstall(backupPath, backupPath, nil)
		d.startedAt = time.Now().UTC()
		d.pid = func() int { return 4242 }
		d.signalProcess = func(int, syscall.Signal) error { return nil }
		d.preflightReplacement = func(_ context.Context, req restartPreflightRequest) restartPreflightOutcome {
			if req.binary != installPath {
				t.Fatalf("preflight binary = %q, want %q", req.binary, installPath)
			}
			return restartPreflightOutcome{status: restartPreflightPassed}
		}
		d.startDetached = func(_ context.Context, req detachedStartRequest) (restartProcess, error) {
			if req.binary != installPath {
				t.Fatalf("relaunch binary = %q, want %q", req.binary, installPath)
			}
			return restartProcessStub{pid: 9001}, nil
		}

		status := d.RuntimeRestartStatus(t.Context())
		if status == nil || !status.ReplacementAvailable || status.InstalledVersion != "1.2.3" {
			t.Fatalf("restart status = %#v, want installed version 1.2.3", status)
		}
		if _, err := d.RequestRestart(t.Context()); err != nil {
			t.Fatalf("RequestRestart() error = %v", err)
		}
	})

	t.Run("Should detect a replacement at the same path and clear after a fresh launch", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("the version probe fixture uses a POSIX shell")
		}
		path := filepath.Join(t.TempDir(), "compozy")
		if err := os.WriteFile(path, []byte("running executable"), 0o700); err != nil {
			t.Fatal(err)
		}
		running, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		install := newRuntimeInstall(path, path, running)
		if got := install.restartStatus(t.Context()); got != nil {
			t.Fatalf("initial restart status = %#v, want nil", got)
		}
		if err := os.Rename(path, path+".old"); err != nil {
			t.Fatal(err)
		}
		if got := install.restartStatus(t.Context()); got == nil || got.ReplacementAvailable {
			t.Fatalf("missing replacement status = %#v, want pending with no replacement", got)
		}
		if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf 'compozy 1.2.3\\n'\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		if got := install.restartStatus(t.Context()); got == nil || got.InstalledVersion != "1.2.3" {
			t.Fatalf("replacement restart status = %#v, want installed version 1.2.3", got)
		}
		replacement, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := newRuntimeInstall(path, path, replacement).restartStatus(t.Context()); got != nil {
			t.Fatalf("fresh daemon restart status = %#v, want nil", got)
		}
	})

	t.Run("Should select a replacement after the original launch symlink changes", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("the test fixture requires a POSIX shell and symlink support")
		}
		root := t.TempDir()
		launchPath := filepath.Join(root, "compozy")
		oldPath := filepath.Join(root, "compozy-1.2.2")
		replacement := filepath.Join(root, "compozy-1.2.3")
		if err := os.WriteFile(oldPath, []byte("running executable"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(replacement, []byte("#!/bin/sh\nprintf 'compozy 1.2.3\\n'\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(oldPath, launchPath); err != nil {
			t.Fatal(err)
		}
		running, err := os.Stat(oldPath)
		if err != nil {
			t.Fatal(err)
		}
		cwd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		relative, err := filepath.Rel(cwd, launchPath)
		if err != nil {
			t.Fatal(err)
		}
		install := newRuntimeInstall(oldPath, relative, running)
		if err := os.Remove(launchPath); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(replacement, launchPath); err != nil {
			t.Fatal(err)
		}
		if got := newRuntimeInstall(oldPath, relative, running).installPath; got != oldPath {
			t.Fatalf("unrelated launch path selected %q, want %q", got, oldPath)
		}
		if got := install.restartStatus(t.Context()); got == nil || got.InstalledVersion != "1.2.3" {
			t.Fatalf("replacement restart status = %#v, want installed version 1.2.3", got)
		}
	})
}

// stubRestartPreflight keeps restart tests from executing a replacement binary.
func stubRestartPreflight(status restartPreflightStatus) restartPreflightFunc {
	return func(context.Context, restartPreflightRequest) restartPreflightOutcome {
		return restartPreflightOutcome{status: status}
	}
}

func TestRequestRestartPreflightsReplacementBeforeSignal(t *testing.T) {
	t.Parallel()

	t.Run("Should refuse an unlaunchable managed replacement", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("service-managed restart requires systemd or launchd")
		}
		missing := filepath.Join(t.TempDir(), "missing-compozy")
		probe := restartRequestRuntime{
			executable: func() (string, error) { return missing, nil },
			preflight:  defaultRestartPreflight,
		}
		err := probe.preflightReplacement(t.Context(), "missing-replacement", true)
		if !errors.Is(err, ErrRestartPreflightFailed) || !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("pre-flight error = %v, want an unavailable executable", err)
		}
	})

	type restartProbe struct {
		daemon      *Daemon
		homePaths   compozyconfig.HomePaths
		preflighted []restartPreflightRequest
		launched    int
		signaled    int
	}
	newProbe := func(t *testing.T, outcome restartPreflightOutcome) *restartProbe {
		t.Helper()
		homePaths := testHomePaths(t)
		cfg := testConfig(t, homePaths)
		d := newTestDaemon(t, homePaths, &cfg)
		d.config = cfg
		d.startedAt = time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC)
		d.pid = func() int { return 4242 }
		d.executable = func() (string, error) { return "/usr/bin/compozy", nil }
		probe := &restartProbe{daemon: d, homePaths: homePaths}
		d.preflightReplacement = func(_ context.Context, req restartPreflightRequest) restartPreflightOutcome {
			if probe.launched != 0 || probe.signaled != 0 {
				t.Errorf("pre-flight ran after launch=%d signal=%d, want before both", probe.launched, probe.signaled)
			}
			probe.preflighted = append(probe.preflighted, req)
			return outcome
		}
		d.startDetached = func(context.Context, detachedStartRequest) (restartProcess, error) {
			probe.launched++
			return restartProcessStub{pid: 9001}, nil
		}
		d.signalProcess = func(int, syscall.Signal) error {
			probe.signaled++
			return nil
		}
		return probe
	}

	t.Run("Should keep the daemon unsignaled and record the failure when pre-flight fails", func(t *testing.T) {
		t.Parallel()
		reason := "config: daemon: load global config: unknown key"
		probe := newProbe(t, restartPreflightOutcome{status: restartPreflightFailed, reason: reason})

		_, err := settingsRestartController{daemon: probe.daemon}.RequestRestart(testutil.Context(t))
		if !errors.Is(err, ErrRestartPreflightFailed) || !strings.Contains(err.Error(), reason) {
			t.Fatalf("RequestRestart() error = %v, want pre-flight failure carrying %q", err, reason)
		}
		if got, want := core.StatusForSettingsError(err), http.StatusConflict; got != want {
			t.Fatalf("StatusForSettingsError() = %d, want %d so transports do not mask the reason", got, want)
		}
		if probe.launched != 0 || probe.signaled != 0 {
			t.Fatalf("launched=%d signaled=%d, want the running daemon untouched", probe.launched, probe.signaled)
		}
		probe.daemon.mu.Lock()
		restartRequested := probe.daemon.restartRequested
		probe.daemon.mu.Unlock()
		if restartRequested {
			t.Fatal("restartRequested = true, want the daemon to keep serving")
		}
		if got := len(probe.preflighted); got != 1 {
			t.Fatalf("pre-flight runs = %d, want 1", got)
		}
		request := probe.preflighted[0]
		if request.binary != "/usr/bin/compozy" ||
			strings.Join(request.args, " ") != "daemon "+RestartPreflightCommand {
			t.Fatalf("pre-flight request = %q %q, want the daemon pre-flight", request.binary, request.args)
		}
		if got := envValue(request.sandbox, RestartOperationEnvKey); got != "" {
			t.Fatalf("pre-flight env restart operation id = %q, want no internal handoff state", got)
		}

		entries, err := os.ReadDir(probe.homePaths.RestartsDir)
		if err != nil || len(entries) != 1 {
			t.Fatalf("restart journal entries = %d, %v; want exactly one failed operation", len(entries), err)
		}
		operationID := strings.TrimSuffix(entries[0].Name(), ".json")
		persisted, err := ReadRestartOperation(probe.homePaths, operationID)
		if err != nil {
			t.Fatalf("ReadRestartOperation() error = %v", err)
		}
		if got, want := persisted.Status, RestartStatusFailed; got != want {
			t.Fatalf("persisted.Status = %q, want %q", got, want)
		}
		if !strings.Contains(persisted.FailureReason, reason) {
			t.Fatalf("persisted.FailureReason = %q, want %q", persisted.FailureReason, reason)
		}
	})

	// Invariant: one restart owns the daemon at a time; the claim is held through pre-flight and
	// helper launch and returned by a request that fails. Owner: daemon restart request.
	t.Run("Should refuse an overlapping request and accept one after a failed request", func(t *testing.T) {
		t.Parallel()
		probe := newProbe(t, restartPreflightOutcome{status: restartPreflightPassed})
		inPreflight, releasePreflight := make(chan struct{}), make(chan struct{})
		failing := restartPreflightOutcome{status: restartPreflightFailed, reason: "config: bad key"}
		outcomes := []restartPreflightOutcome{failing, {status: restartPreflightPassed}}
		probe.daemon.preflightReplacement = func(
			_ context.Context,
			req restartPreflightRequest,
		) restartPreflightOutcome {
			probe.preflighted = append(probe.preflighted, req)
			if len(probe.preflighted) == len(outcomes) {
				close(inPreflight)
				<-releasePreflight
			}
			return outcomes[len(probe.preflighted)-1]
		}

		if _, err := probe.daemon.RequestRestart(testutil.Context(t)); !errors.Is(err, ErrRestartPreflightFailed) {
			t.Fatalf("RequestRestart(failing) error = %v, want pre-flight failure", err)
		}
		type result struct {
			operation RestartOperation
			err       error
		}
		owner := make(chan result, 1)
		go func() {
			operation, err := probe.daemon.RequestRestart(testutil.Context(t))
			owner <- result{operation: operation, err: err}
		}()
		<-inPreflight
		if _, err := probe.daemon.RequestRestart(testutil.Context(t)); !errors.Is(err, ErrRestartInProgress) {
			t.Fatalf("RequestRestart(overlapping) error = %v, want %v", err, ErrRestartInProgress)
		}
		close(releasePreflight)
		owned := <-owner
		if owned.err != nil || owned.operation.Status != RestartStatusStopping {
			t.Fatalf("RequestRestart(owner) = %q, %v; want a stopping operation", owned.operation.Status, owned.err)
		}
		if _, err := probe.daemon.RequestRestart(testutil.Context(t)); !errors.Is(err, ErrRestartInProgress) {
			t.Fatalf("RequestRestart(after signal) error = %v, want %v", err, ErrRestartInProgress)
		}
		if len(probe.preflighted) != 2 || probe.launched != 1 || probe.signaled != 1 {
			t.Fatalf("preflight=%d launched=%d signaled=%d, want two pre-flights and one launch and signal",
				len(probe.preflighted), probe.launched, probe.signaled)
		}
		entries, err := os.ReadDir(probe.homePaths.RestartsDir)
		if err != nil || len(entries) != 2 {
			t.Fatalf("restart journal entries = %d, %v; want none for the refused requests", len(entries), err)
		}
	})

	proceeding := []struct {
		name   string
		status restartPreflightStatus
	}{
		{name: "Should restart when the replacement passes pre-flight", status: restartPreflightPassed},
		{
			name:   "Should restart as before when the replacement does not support pre-flight",
			status: restartPreflightUnavailable,
		},
		{name: "Should restart as before when pre-flight times out", status: restartPreflightTimedOut},
	}
	for _, tc := range proceeding {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			probe := newProbe(t, restartPreflightOutcome{status: tc.status, reason: "not conclusive"})

			operation, err := probe.daemon.RequestRestart(testutil.Context(t))
			if err != nil {
				t.Fatalf("RequestRestart() error = %v", err)
			}
			if got, want := operation.Status, RestartStatusStopping; got != want {
				t.Fatalf("operation.Status = %q, want %q", got, want)
			}
			if len(probe.preflighted) != 1 || probe.launched != 1 || probe.signaled != 1 {
				t.Fatalf(
					"preflight=%d launched=%d signaled=%d, want one of each",
					len(probe.preflighted), probe.launched, probe.signaled,
				)
			}
		})
	}
}

func TestClassifyRestartPreflight(t *testing.T) {
	t.Parallel()

	failedReport := `{"schema":"` + RestartPreflightSchema + `","ok":false,"stage":"config","error":"bad key"}`
	passedReport := `{"schema":"` + RestartPreflightSchema + `","ok":true,"warnings":["plan not conclusive"]}`
	cases := []struct {
		name       string
		stdout     string
		waitErr    error
		ctxErr     error
		wantStatus restartPreflightStatus
		wantReason string
	}{
		{
			name:       "Should fail on a positive failure report",
			stdout:     "noise\n" + failedReport + "\n",
			waitErr:    errors.New("exit status 1"),
			wantStatus: restartPreflightFailed,
			wantReason: "config: bad key",
		},
		{
			name:       "Should fail on a positive failure report even after the timeout",
			stdout:     failedReport,
			waitErr:    errors.New("signal: killed"),
			ctxErr:     context.DeadlineExceeded,
			wantStatus: restartPreflightFailed,
			wantReason: "config: bad key",
		},
		{
			name:       "Should pass on a passing report",
			stdout:     passedReport + "\n",
			wantStatus: restartPreflightPassed,
			wantReason: "plan not conclusive",
		},
		{
			name:       "Should be unavailable when an older binary prints help and exits zero",
			stdout:     "Manage the CompozyOS daemon\n\nUsage:\n  compozy daemon [command]\n",
			wantStatus: restartPreflightUnavailable,
		},
		{
			name:       "Should be unavailable when an older binary rejects the unknown command",
			waitErr:    errors.New("exit status 1"),
			wantStatus: restartPreflightUnavailable,
			wantReason: "exit status 1",
		},
		{
			name:       "Should be unavailable for a report of another schema",
			stdout:     `{"schema":"compozy.daemon.preflight/v9","ok":false,"error":"future"}`,
			waitErr:    errors.New("exit status 1"),
			wantStatus: restartPreflightUnavailable,
		},
		{
			name:       "Should time out when nothing was reported before the deadline",
			waitErr:    errors.New("signal: killed"),
			ctxErr:     context.DeadlineExceeded,
			wantStatus: restartPreflightTimedOut,
		},
		{
			name:       "Should be unavailable when the request was canceled",
			waitErr:    errors.New("signal: killed"),
			ctxErr:     context.Canceled,
			wantStatus: restartPreflightUnavailable,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			outcome := classifyRestartPreflight([]byte(tc.stdout), tc.waitErr, tc.ctxErr)
			if outcome.status != tc.wantStatus {
				t.Fatalf("status = %q (%s), want %q", outcome.status, outcome.reason, tc.wantStatus)
			}
			if !strings.Contains(outcome.reason, tc.wantReason) {
				t.Fatalf("reason = %q, want it to contain %q", outcome.reason, tc.wantReason)
			}
		})
	}
}

func TestDefaultRestartPreflightRunsReplacementCommand(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX shell as the replacement command")
	}

	failedReport := `{"schema":"` + RestartPreflightSchema + `","ok":false,"stage":"migration_plan","error":"ahead"}`
	passedReport := `{"schema":"` + RestartPreflightSchema + `","ok":true}`
	cases := []struct {
		name       string
		binary     string
		script     string
		timeout    time.Duration
		wantStatus restartPreflightStatus
		wantReason string
	}{
		{
			name:       "Should report the failure the replacement printed before exiting non-zero",
			binary:     "/bin/sh",
			script:     "printf '%s\\n' '" + failedReport + "'; exit 1",
			wantStatus: restartPreflightFailed,
			wantReason: "migration_plan: ahead",
		},
		{
			name:       "Should pass when the replacement reports it can boot",
			binary:     "/bin/sh",
			script:     "printf '%s\\n' '" + passedReport + "'",
			wantStatus: restartPreflightPassed,
		},
		{
			name:       "Should be unavailable when the replacement prints no report",
			binary:     "/bin/sh",
			script:     "echo usage; exit 0",
			wantStatus: restartPreflightUnavailable,
		},
		{
			name:       "Should be unavailable when the replacement cannot be started",
			binary:     filepath.Join(t.TempDir(), "missing-compozy"),
			wantStatus: restartPreflightUnavailable,
		},
		{
			name:       "Should fail when a failing replacement prints more than the capture keeps",
			binary:     "/bin/sh",
			script:     "head -c 70000 /dev/zero | tr '\\0' 'x'; exit 1",
			wantStatus: restartPreflightFailed,
			wantReason: "report larger than",
		},
		{
			name:       "Should not read oversized output without a report as a missing command",
			binary:     "/bin/sh",
			script:     "head -c 70000 /dev/zero | tr '\\0' 'x'; exit 0",
			wantStatus: restartPreflightUnavailable,
			wantReason: "held no readable report",
		},
		{
			name:       "Should time out without blocking on a replacement that never reports",
			binary:     "/bin/sh",
			script:     "sleep 30",
			timeout:    300 * time.Millisecond,
			wantStatus: restartPreflightTimedOut,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			if tc.timeout > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, tc.timeout)
				defer cancel()
			}
			outcome := defaultRestartPreflight(ctx, restartPreflightRequest{
				binary:  tc.binary,
				args:    []string{"-c", tc.script},
				sandbox: os.Environ(),
			})
			if outcome.status != tc.wantStatus {
				t.Fatalf("status = %q (%s), want %q", outcome.status, outcome.reason, tc.wantStatus)
			}
			if !strings.Contains(outcome.reason, tc.wantReason) {
				t.Fatalf("reason = %q, want it to contain %q", outcome.reason, tc.wantReason)
			}
		})
	}
}

func TestRunRestartPreflightReportsBootReadiness(t *testing.T) {
	t.Parallel()

	noEnv := func(string) string { return "" }
	run := func(t *testing.T, homePaths compozyconfig.HomePaths, loadLaunchConfig func() error) RestartPreflightReport {
		t.Helper()
		report := RunRestartPreflight(testutil.Context(t), &RestartPreflightConfig{
			HomePaths:        homePaths,
			Getenv:           noEnv,
			LoadLaunchConfig: loadLaunchConfig,
		})
		if got, want := report.Schema, RestartPreflightSchema; got != want {
			t.Fatalf("report.Schema = %q, want %q", got, want)
		}
		return report
	}

	t.Run("Should plan a fresh home without creating its database", func(t *testing.T) {
		t.Parallel()
		homePaths := testHomePaths(t)

		report := run(t, homePaths, nil)
		if !report.OK || len(report.Migrations) != 2 {
			t.Fatalf("report = %+v, want a passing plan for the global and telemetry databases", report)
		}
		for _, plan := range report.Migrations {
			if plan.Pending == 0 {
				t.Fatalf("plan = %+v, want pending migrations", plan)
			}
		}
		for _, path := range []string{homePaths.DatabaseFile, telemetrydb.Path(homePaths.DatabaseFile)} {
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("os.Stat(%q) error = %v, want pre-flight to leave it absent", path, err)
			}
		}
	})

	t.Run("Should pass with nothing pending on a database at this binary's head", func(t *testing.T) {
		t.Parallel()
		homePaths := testHomePaths(t)
		if err := daemonTestStoreSeed.Clone(homePaths.DatabaseFile); err != nil {
			t.Fatalf("daemon store seed Clone() error = %v", err)
		}

		report := run(t, homePaths, nil)
		if !report.OK || len(report.Migrations) != 2 {
			t.Fatalf("report = %+v, want a passing plan for the global and telemetry databases", report)
		}
		for _, plan := range report.Migrations {
			if plan.Pending != 0 || plan.Version != plan.HeadVersion || plan.HeadVersion == 0 {
				t.Fatalf("plan = %+v, want the database at head with nothing pending", plan)
			}
		}
	})

	t.Run("Should fail on a configuration the replacement cannot load", func(t *testing.T) {
		t.Parallel()
		homePaths := testHomePaths(t)
		if err := os.WriteFile(homePaths.ConfigFile, []byte("[daemon\n"), 0o600); err != nil {
			t.Fatalf("os.WriteFile(config) error = %v", err)
		}

		report := run(t, homePaths, nil)
		if report.OK || report.Stage != RestartPreflightStageConfig || strings.TrimSpace(report.Error) == "" {
			t.Fatalf("report = %+v, want a config failure with its reason", report)
		}
	})

	t.Run("Should fail when the launch configuration cannot be loaded", func(t *testing.T) {
		t.Parallel()
		report := run(t, testHomePaths(t), func() error { return errors.New("config: unknown key agents.bogus") })
		if report.OK || report.Stage != RestartPreflightStageConfig ||
			!strings.Contains(report.FailureReason(), "unknown key agents.bogus") {
			t.Fatalf("report = %+v, want the launch config failure", report)
		}
	})

	// Invariant: a failure report always fits the capture of the daemon that reads it, so an
	// oversized reason still refuses the restart. Owner: restart pre-flight report.
	t.Run("Should bound an oversized failure reason so the report stays readable", func(t *testing.T) {
		t.Parallel()
		report := run(t, testHomePaths(t), func() error {
			return errors.New("config: unknown key " + strings.Repeat("\u00e9\x01", restartPreflightOutputLimit))
		})
		if report.OK || len(report.Error) > restartPreflightTextLimit || !utf8.ValidString(report.Error) ||
			!strings.HasSuffix(report.Error, restartPreflightTextTruncation) {
			t.Fatalf("report.Error is %d bytes, want a valid reason bounded to %d", len(report.Error),
				restartPreflightTextLimit)
		}
		payload, err := json.Marshal(report)
		if err != nil {
			t.Fatalf("json.Marshal(report) error = %v", err)
		}
		output := &restartPreflightOutput{limit: restartPreflightOutputLimit}
		if _, err := output.Write(append(payload, '\n')); err != nil {
			t.Fatalf("output.Write() error = %v", err)
		}
		outcome := classifyRestartPreflightOutput(output, errors.New("exit status 1"), nil)
		if output.truncated || outcome.status != restartPreflightFailed ||
			!strings.Contains(outcome.reason, "config: unknown key") {
			t.Fatalf("outcome = %q (%.80s), truncated=%t; want the bounded failure report", outcome.status,
				outcome.reason, output.truncated)
		}
	})

	// Invariant: the pre-flight refuses each daemon-global database that boot refuses, so the running
	// daemon stays up. Owner: restart pre-flight report.
	for _, tc := range []struct {
		name        string
		stream      string
		path        func(string) string
		recordAhead string
	}{
		{
			name:        "Should fail on a global database ahead of this binary",
			stream:      globaldb.MigrationStream().Name,
			path:        func(globalPath string) string { return globalPath },
			recordAhead: `INSERT INTO goose_db_version_global (version_id, is_applied) VALUES (?, 1)`,
		},
		{
			name:        "Should fail on a telemetry database ahead of this binary",
			stream:      telemetrydb.MigrationStream().Name,
			path:        telemetrydb.Path,
			recordAhead: `INSERT INTO goose_db_version_telemetry (version_id, is_applied) VALUES (?, 1)`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			homePaths := testHomePaths(t)
			if err := daemonTestStoreSeed.Clone(homePaths.DatabaseFile); err != nil {
				t.Fatalf("daemon store seed Clone() error = %v", err)
			}
			const aheadVersion = int64(99990101000000)
			db, err := sql.Open("sqlite", tc.path(homePaths.DatabaseFile))
			if err != nil {
				t.Fatalf("sql.Open() error = %v", err)
			}
			if _, err := db.ExecContext(testutil.Context(t), tc.recordAhead, aheadVersion); err != nil {
				t.Fatalf("record ahead migration version: %v", err)
			}
			if err := db.Close(); err != nil {
				t.Fatalf("db.Close() error = %v", err)
			}

			report := run(t, homePaths, nil)
			if report.OK || report.Stage != RestartPreflightStageMigrations ||
				!strings.Contains(report.Error, "ahead") || !strings.Contains(report.Error, "stream "+tc.stream) {
				t.Fatalf("report = %+v, want an ahead-schema refusal of the %s stream", report, tc.stream)
			}
		})
	}
}

// Invariant: concurrent ReadRestartOperation calls observe only complete, valid restart records
// while restartStore repeatedly replaces restarts/<id>.json via fileutil.AtomicWriteFile.
// Owner: internal/daemon restart journal; canonical suite: restart_test.go.
func TestRestartStoreConcurrentReadDuringProgressUpdates(t *testing.T) {
	t.Parallel()

	t.Run("Should read valid snapshots concurrently with repeated progress writes", func(t *testing.T) {
		t.Parallel()

		homePaths := testHomePaths(t)
		now := time.Date(2026, 4, 17, 12, 0, 0, 0, time.UTC)
		store := newRestartStore(homePaths, func() time.Time { return now })

		const operationID = "restart-concurrent-read"
		if _, err := store.Create(RestartOperation{
			OperationID:        operationID,
			Status:             RestartStatusPending,
			OldPID:             4242,
			OldStartedAt:       now,
			OldSocketPath:      homePaths.DaemonSocket,
			ActiveSessionCount: 1,
		}); err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		for _, status := range []RestartStatus{
			RestartStatusStopping,
			RestartStatusWaitingRelease,
			RestartStatusStarting,
		} {
			if _, err := store.Transition(operationID, restartTransition{status: status}); err != nil {
				t.Fatalf("Transition(%s) error = %v", status, err)
			}
		}

		const updates int64 = 40
		ctx, cancel := context.WithCancel(t.Context())
		readErr := make(chan error, 1)
		readerStarted := make(chan struct{})
		intermediateRead := make(chan struct{})
		readyRead := make(chan struct{})
		readerDone := make(chan struct{})
		go func() {
			defer close(readerDone)
			started, sawIntermediate, sawReady := false, false, false
			for {
				select {
				case <-ctx.Done():
					readErr <- nil
					return
				default:
				}
				op, err := ReadRestartOperation(homePaths, operationID)
				if err != nil {
					readErr <- fmt.Errorf("ReadRestartOperation() error = %w", err)
					return
				}
				if op.OperationID != operationID {
					readErr <- fmt.Errorf("ReadRestartOperation().OperationID = %q, want %q", op.OperationID, operationID)
					return
				}
				if !started {
					started = true
					close(readerStarted)
				}
				if !sawIntermediate && op.Progress != nil &&
					op.Progress.Stage == "migrate_global" &&
					op.Progress.Completed > 0 && op.Progress.Completed < updates &&
					op.Progress.Total == updates {
					sawIntermediate = true
					close(intermediateRead)
				}
				if !sawReady && op.Status == RestartStatusReady && op.NewPID == 9900 {
					sawReady = true
					close(readyRead)
				}
			}
		}()
		var readerJoined atomic.Bool
		stopReader := func() error {
			cancel()
			if !readerJoined.CompareAndSwap(false, true) {
				return nil
			}
			return <-readErr
		}
		defer func() {
			if err := stopReader(); err != nil {
				t.Errorf("concurrent restart reader failed: %v", err)
			}
		}()

		waitSignal := func(label string, ch <-chan struct{}) {
			t.Helper()
			timer := time.NewTimer(5 * time.Second)
			defer timer.Stop()
			select {
			case <-ch:
			case <-readerDone:
				t.Fatalf("concurrent restart reader exited before %s: %v", label, stopReader())
			case <-timer.C:
				t.Fatalf("concurrent restart reader did not %s", label)
			case <-t.Context().Done():
				t.Fatalf("concurrent restart reader canceled before %s: %v", label, t.Context().Err())
			}
		}

		waitSignal("start", readerStarted)

		for step := int64(1); step <= updates; step++ {
			recorded, err := store.RecordProgress(operationID, &RestartProgress{
				Stage:     "migrate_global",
				Completed: step,
				Total:     updates,
			})
			if err != nil || !recorded {
				t.Fatalf("RecordProgress(%d) = %t, %v; want true, nil", step, recorded, err)
			}
			if step == updates/2 {
				waitSignal("observe intermediate progress update", intermediateRead)
			}
		}
		if _, err := store.Transition(operationID, restartTransition{
			status: RestartStatusReady,
			newPID: 9900,
		}); err != nil {
			t.Fatalf("Transition(ready) error = %v", err)
		}
		waitSignal("observe ready transition", readyRead)

		if err := stopReader(); err != nil {
			t.Fatal(err)
		}

		final, err := ReadRestartOperation(homePaths, operationID)
		if err != nil {
			t.Fatalf("ReadRestartOperation(final) error = %v", err)
		}
		if final.Status != RestartStatusReady || final.NewPID != 9900 {
			t.Fatalf("final operation = %+v, want ready with PID 9900", final)
		}
	})
}

// A stop applies only while its caller holds the intent for this exact process.
func TestDaemonStopIntent(t *testing.T) {
	t.Parallel()
	t.Run("Should ignore a failed stop and a reused PID", func(t *testing.T) {
		t.Parallel()
		path := testHomePaths(t).DaemonInfo
		target := Info{PID: 42, StartedAt: time.Now().UTC()}
		release, err := HoldStopIntent(t.Context(), path, target)
		if err != nil {
			t.Fatal(err)
		}
		held := hasStopIntent(t.Context(), path, target)
		reused := hasStopIntent(t.Context(), path, Info{PID: 42, StartedAt: target.StartedAt.Add(time.Second)})
		if err := release(); err != nil {
			t.Fatal(err)
		}
		if !held || reused || hasStopIntent(t.Context(), path, target) {
			t.Fatalf("held=%t reused=%t", held, reused)
		}
		first, err := os.Stat(stopIntentPath(path, target))
		if err != nil {
			t.Fatal(err)
		}
		retry, err := HoldStopIntent(t.Context(), path, target)
		if err != nil {
			t.Fatal(err)
		}
		second, err := os.Stat(stopIntentPath(path, target))
		visible := hasStopIntent(t.Context(), path, target)
		if releaseErr := retry(); releaseErr != nil {
			t.Fatal(releaseErr)
		}
		if err != nil || !os.SameFile(first, second) || !visible {
			t.Fatalf("retry lost the intent lock: visible=%t err=%v", visible, err)
		}
		if hasStopIntent(t.Context(), path, target) {
			t.Fatal("an abandoned lock file requested a final stop")
		}
	})
}

// The boot history belongs to the home. Every simulated process opens the same SQLite database.
func TestRestartBootHistory(t *testing.T) {
	t.Parallel()
	t.Run("Should consume only the last instance receipt when an older stop finishes late", func(t *testing.T) {
		t.Parallel()
		paths := testHomePaths(t)
		cfg := testConfig(t, paths)
		d := newTestDaemon(t, paths, &cfg)
		ctx := t.Context()
		db, err := globaldb.OpenGlobalDB(ctx, paths.DatabaseFile)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := db.Close(ctx); err != nil {
				t.Error(err)
			}
		}()
		now := time.Now().UTC()
		last := Info{PID: 42, StartedAt: now.Add(-time.Minute)}
		older := Info{PID: last.PID, StartedAt: now.Add(-2 * time.Minute)}
		history := restartHistory{PID: last.PID, StartedAt: last.StartedAt}
		if err := history.save(ctx, db, ""); err != nil {
			t.Fatal(err)
		}
		for _, target := range []Info{last, older} {
			if err := WriteInfo(StopReceiptPath(paths.DaemonInfo, target), target); err != nil {
				t.Fatal(err)
			}
		}
		state := &bootState{startedAt: now}
		if err := d.recordBoot(ctx, state, db); err != nil {
			t.Fatal(err)
		}
		if state.restartHistory.StoppedThrough.IsZero() || len(state.restartHistory.Unclean) != 0 {
			t.Fatalf("late receipt replaced the operator stop: %+v", state.restartHistory)
		}
		if !state.restartInterruptedAt.Equal(state.restartHistory.StoppedThrough) {
			t.Fatalf(
				"receipt interruption = %v, stop boundary = %v",
				state.restartInterruptedAt,
				state.restartHistory.StoppedThrough,
			)
		}
		if _, err := ReadInfo(StopReceiptPath(paths.DaemonInfo, last)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("consumed receipt: %v", err)
		}
		if got, err := ReadInfo(StopReceiptPath(paths.DaemonInfo, older)); err != nil || got != older {
			t.Fatalf("unrelated receipt = %+v, %v", got, err)
		}
	})
	t.Run("Should honor a forced stop before the CLI publishes its receipt", func(t *testing.T) {
		t.Parallel()
		paths := testHomePaths(t)
		cfg := testConfig(t, paths)
		d := newTestDaemon(t, paths, &cfg)
		ctx := t.Context()
		db, err := globaldb.OpenGlobalDB(ctx, paths.DatabaseFile)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := db.Close(ctx); err != nil {
				t.Error(err)
			}
		}()
		previous := restartHistory{PID: 42, StartedAt: time.Now().UTC().Add(-time.Minute)}
		if err := previous.save(ctx, db, ""); err != nil {
			t.Fatal(err)
		}
		release, err := HoldStopIntent(
			t.Context(),
			paths.DaemonInfo,
			Info{PID: previous.PID, StartedAt: previous.StartedAt},
		)
		if err != nil {
			t.Fatal(err)
		}
		state := &bootState{startedAt: time.Now().UTC()}
		err = d.recordBoot(ctx, state, db)
		if releaseErr := release(); releaseErr != nil {
			t.Fatal(releaseErr)
		}
		if err != nil || state.restartHistory.StoppedThrough.IsZero() || len(state.restartHistory.Unclean) != 0 {
			t.Fatalf("boot before receipt: history=%+v err=%v", state.restartHistory, err)
		}
		if !state.restartInterruptedAt.Equal(state.restartHistory.StoppedThrough) {
			t.Fatalf(
				"intent interruption = %v, stop boundary = %v",
				state.restartInterruptedAt,
				state.restartHistory.StoppedThrough,
			)
		}
	})
	t.Run("Should use the last heartbeat for a crash after an operator stop", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		d, db, first := firstReportBoot(t, false)
		if err := first.restartHistory.save(ctx, db, operatorExit); err != nil {
			t.Fatal(err)
		}
		second := &bootState{startedAt: time.Now().UTC()}
		if err := d.recordBoot(ctx, second, db); err != nil {
			t.Fatal(err)
		}
		heartbeat := second.restartBootAt.Add(time.Minute)
		if err := db.TouchRestart(ctx, second.restartID, heartbeat); err != nil {
			t.Fatal(err)
		}
		d.now = func() time.Time { return heartbeat.Add(time.Minute) }
		third := &bootState{startedAt: d.now()}
		if err := d.recordBoot(ctx, third, db); err != nil {
			t.Fatal(err)
		}
		if !third.restartInterruptedAt.Equal(heartbeat) ||
			!third.restartHistory.StoppedThrough.Equal(second.restartBootAt) {
			t.Fatalf("crash interruption = %v, history = %+v", third.restartInterruptedAt, third.restartHistory)
		}
	})
	t.Run(
		"Should retain the pause if the ledger write fails after the boot history commit (UT-052)",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			paths := testHomePaths(t)
			cfg := testConfig(t, paths)
			d := newTestDaemon(t, paths, &cfg)
			db := openReportStore(t, paths)
			now := time.Now().UTC()
			d.now = func() time.Time { return now }
			previous := restartHistory{
				PID: 42, StartedAt: now.Add(-time.Minute),
				Unclean: []time.Time{now.Add(-2 * time.Minute), now.Add(-time.Minute)},
			}
			if err := previous.save(ctx, db, ""); err != nil {
				t.Fatal(err)
			}
			if _, err := db.DB().ExecContext(ctx, `CREATE TRIGGER reject_restart BEFORE INSERT ON daemon_restarts
			BEGIN SELECT RAISE(ABORT, 'restart ledger unavailable'); END`); err != nil {
				t.Fatal(err)
			}
			if err := d.recordBoot(ctx, &bootState{startedAt: now}, db); err == nil ||
				!strings.Contains(err.Error(), "restart ledger unavailable") {
				t.Fatalf("ledger failure = %v", err)
			}
			raw, found, err := db.GetAppMetadata(ctx, restartHistoryKey)
			var saved restartHistory
			if err != nil || !found || json.Unmarshal([]byte(raw), &saved) != nil || !saved.Paused {
				t.Fatalf("saved history = %+v, error = %v", saved, err)
			}
			if _, err := db.DB().ExecContext(ctx, "DROP TRIGGER reject_restart"); err != nil {
				t.Fatal(err)
			}
			now = now.Add(time.Second)
			state := &bootState{startedAt: now}
			if err := d.recordBoot(ctx, state, db); err != nil {
				t.Fatal(err)
			}
			if !state.restartPaused || state.restartID == "" {
				t.Fatalf("retry: paused=%t id=%q", state.restartPaused, state.restartID)
			}
			settleReport(t, db, state.restartID, now)
			reportNotices(t, db, store.DefaultProfileID, 0)
		},
	)
	t.Run(
		"Should pause only on the third unclean boot and retain one notice for five refusals (UT-052)",
		func(t *testing.T) {
			t.Parallel()
			paths := testHomePaths(t)
			cfg := testConfig(t, paths)
			d := newTestDaemon(t, paths, &cfg)
			now := time.Now().UTC()
			d.now = func() time.Time { return now }
			ctx := t.Context()
			for i, step := range []struct {
				exit  string
				pause bool
				delay time.Duration
			}{
				{exit: "planned"}, {exit: "operator"}, {}, {}, {}, {pause: true}, {pause: true, exit: "system"}, {}, {delay: 6 * time.Minute},
			} {
				now = now.Add(time.Second + step.delay)
				db, err := globaldb.OpenGlobalDB(ctx, paths.DatabaseFile)
				if err != nil {
					t.Fatal(err)
				}
				state := &bootState{startedAt: now}
				if err := d.recordBoot(ctx, state, db); err != nil {
					t.Fatal(err)
				}
				d.restartHistory = state.restartHistory
				if d.RestartPaused() != step.pause {
					t.Fatalf("doctor pause on boot %d = %t, want %t", i, d.RestartPaused(), step.pause)
				}
				if state.restartPaused != step.pause || state.restartHistory.StoppedThrough.Equal(now) != (i == 2) {
					t.Fatalf(
						"boot %d: paused=%t stopped through=%v",
						i,
						state.restartPaused,
						state.restartHistory.StoppedThrough,
					)
				}
				if step.exit != "" {
					if err := state.restartHistory.save(ctx, db, step.exit); err != nil {
						t.Fatal(err)
					}
				}
				if step.pause {
					for n := range 5 {
						putReportItem(
							t,
							db,
							state.restartID,
							store.DefaultProfileID,
							"turn",
							fmt.Sprintf("turn-%d", n),
							"needs_you",
							"crash_loop",
						)
					}
				}
				settleReport(t, db, state.restartID, now)
				notices, err := db.ListUnreadOperatorNotices(
					ctx,
					attention.Scope{
						ProfileID:  store.DefaultProfileID,
						ActorKind:  "operator",
						ActorID:    "local",
						Population: "all",
					},
				)
				if err != nil {
					t.Fatal(err)
				}
				if i < 5 && len(notices) != 0 ||
					i >= 5 &&
						(len(notices) != 1 || notices[0].Action != "restart_paused" || notices[0].Title != "Automatic continuation paused" || !strings.Contains(notices[0].Body, "Needs you: 5.")) {
					t.Fatalf("boot %d: notices=%+v", i, notices)
				}
				if err := db.Close(ctx); err != nil {
					t.Fatal(err)
				}
			}
		},
	)
}

type impactWorkspaceResolver struct {
	workspacepkg.RuntimeResolver
	reads map[string]int
}

func (r impactWorkspaceResolver) ResolveForProfile(
	_ context.Context,
	ref, name string,
) (workspacepkg.ResolvedWorkspace, error) {
	r.reads[ref]++
	if ref == "missing" || name != daemonDefaultProfileName {
		return workspacepkg.ResolvedWorkspace{}, errors.New("workspace unavailable")
	}
	var result workspacepkg.ResolvedWorkspace
	result.Config.Session.Restart.AutoContinue = ref == "enabled"
	return result, nil
}

type impactWorkRegistry struct{ recordingRegistry }

func (*impactWorkRegistry) RestartWork(context.Context) ([]store.RestartWork, error) {
	return []store.RestartWork{
		{SessionID: "waiting", WorkspaceID: "disabled", TurnID: "held"},
		{SessionID: "accepted", WorkspaceID: "disabled", TurnID: "claimed", Claimed: true},
		{SessionID: "queued", WorkspaceID: "disabled"},
	}, nil
}

func (*impactWorkRegistry) ListUnfinalizedNative(context.Context) ([]store.SessionSubagent, error) {
	return []store.SessionSubagent{{
		ID: "worker", ParentSessionID: "parent", ChildSessionID: new("child"),
		Status: store.SubagentStatusRunning, WorkState: store.SubagentWorkStateWorking,
	}}, nil
}

type impactSessions struct{ fakeSessionManager }

func (*impactSessions) InputQueueSummary(context.Context, string) (session.InputQueueSummary, error) {
	return session.InputQueueSummary{PendingInputs: 1}, nil
}

func TestRestartImpact(t *testing.T) {
	t.Parallel()
	scope := tools.Scope{ProfileID: "p", WorkspaceID: "w", SessionID: "s"}
	build := terminalImpact(
		terminal.Info{ID: "t", WS: "w", ProfileID: "p", Title: "go test", Owner: &terminal.Owner{SessionID: "s"}},
	)
	watch := restartItem("p", "w", "s", "monitor", "m", "PR", "reopens", "")
	turn := restartItem("p", "w", "s", "turn", "turn", "Payments", "continues", "running_turn")
	t.Run("Should apply each workspace policy once and wait for every running turn (UT-040)", func(t *testing.T) {
		t.Parallel()
		paths := testHomePaths(t)
		cfg := testConfig(t, paths)
		d := newTestDaemon(t, paths, &cfg)
		resolver := impactWorkspaceResolver{reads: make(map[string]int)}
		d.workspaceResolver = resolver
		d.registry = &impactWorkRegistry{}
		sessions := &impactSessions{}
		sessions.infos = []*session.Info{
			{ID: "active", WorkspaceID: "enabled", Prompting: true},
			{ID: "parent", WorkspaceID: "disabled", Prompting: true},
			{ID: "child", WorkspaceID: "disabled", Prompting: true},
			{ID: "orphan", WorkspaceID: "missing", Prompting: true},
		}
		d.sessions = sessions
		got, err := d.RestartImpact(t.Context(), tools.Scope{Operator: true, AllProfiles: true})
		if err != nil || got.Counts.Continues != 3 || got.Counts.Ends != 5 {
			t.Fatalf("impact = %+v, %v", got, err)
		}
		want := map[string]contract.RestartImpactEffect{
			"active": "continues", "parent": "ends", "child": "ends", "orphan": "ends",
			"worker": "ends", "held": "ends", "claimed": "continues", "queued": "continues",
		}
		for _, item := range got.Items {
			if item.Effect != want[item.ID] {
				t.Fatalf("effect for %s = %s, want %s", item.ID, item.Effect, want[item.ID])
			}
			delete(want, item.ID)
		}
		if len(want) != 0 || resolver.reads["enabled"] != 1 || resolver.reads["disabled"] != 1 ||
			resolver.reads["missing"] != 1 {
			t.Fatalf("missing effects = %v, workspace reads = %v", want, resolver.reads)
		}
		waits := make(map[string]contract.RestartWaitReason)
		for _, wait := range got.WaitsFor {
			if wait.Reason == "running_turn" {
				waits[wait.SessionID] = wait.Reason
			}
		}
		for _, info := range sessions.infos {
			if waits[info.ID] != "running_turn" {
				t.Fatalf("missing wait for %s: %+v", info.ID, got.WaitsFor)
			}
		}
	})
	t.Run("Should apply the policy only to work that owns the active turn (UT-040)", func(t *testing.T) {
		t.Parallel()
		resolver := impactWorkspaceResolver{reads: make(map[string]int)}
		infos := map[string]*session.Info{
			"owner": {WorkspaceID: "disabled", ActiveTurnID: "current", Prompting: true},
		}
		loop := restartItem("", "enabled", "owner", "loop", "node", "", "continues", "loop_claim")
		loop.turnSession = "owner"
		act := restartItem("", "enabled", "owner", "automation", "act", "", "continues", "automation_run")
		act.turnSession, act.turnID = "owner", "current"
		queued := act
		queued.turnID = "later"
		rows := []impactRecord{loop, act, queued}
		applyRestartPolicy(t.Context(), rows, infos, resolver, nil)
		if rows[0].Effect != "ends" || rows[1].Effect != "ends" || rows[2].Effect != "continues" ||
			resolver.reads["disabled"] != 1 || resolver.reads["enabled"] != 0 {
			t.Fatalf("work = %+v, reads = %v", rows, resolver.reads)
		}
	})
	t.Run("Should distinguish a marked server from a build (UT-065)", func(t *testing.T) {
		t.Parallel()
		server := terminalImpact(
			terminal.Info{
				ID:          "server",
				WS:          "w",
				ProfileID:   "p",
				Owner:       &terminal.Owner{SessionID: "s"},
				Restartable: true,
			},
		)
		got := projectImpact([]impactRecord{build, server}, scope)
		if got.Counts.ComesBack != 1 || got.Counts.Ends != 1 || server.Effect != "comes_back" {
			t.Fatalf("server impact = %+v", got)
		}
	})
	t.Run("Should name each effect and hold only for the turn (UT-040)", func(t *testing.T) {
		t.Parallel()
		result := projectImpact([]impactRecord{build, watch, turn}, scope)
		if result.Counts.Continues != 1 || result.Counts.Ends != 1 || result.Counts.Reopens != 1 ||
			len(result.WaitsFor) != 1 ||
			result.WaitsFor[0].Reason != "running_turn" {
			t.Fatalf("impact = %+v", result)
		}
	})
	t.Run("Should hide other profiles, projects and operator terminals before counts (UT-041)", func(t *testing.T) {
		t.Parallel()
		otherProfile, otherWorkspace, operator := turn, turn, build
		otherProfile.profile = "other"
		otherWorkspace.WorkspaceID = "other"
		otherWorkspace.SessionName = "Hidden session"
		otherWorkspace.WorkspaceName = "Hidden project"
		otherProfile.Label = "Hidden label"
		operator.SessionID = ""
		result := projectImpact([]impactRecord{otherProfile, otherWorkspace, operator, build}, scope)
		if result.Hidden.Items != 3 || strings.Contains(fmt.Sprint(result), "Hidden") || len(result.Items) != 1 ||
			result.Items[0].ID != "t" ||
			len(result.WaitsFor) != 0 ||
			result.Counts.Continues != 0 ||
			result.Counts.Ends != 1 {
			t.Fatalf("impact = %+v", result)
		}
	})
	t.Run("Should ignore servers and monitors for idle (UT-042)", func(t *testing.T) {
		t.Parallel()
		server := build
		server.Label = "bun dev"
		result := projectImpact([]impactRecord{server, watch}, scope)
		if len(result.WaitsFor) != 0 || len(result.Items) != 2 {
			t.Fatalf("impact = %+v", result)
		}
	})
}

func newScheduleFixture(t *testing.T) (*restartSchedule, *fakeSessionManager) {
	t.Helper()
	paths := testHomePaths(t)
	cfg := testConfig(t, paths)
	d := newTestDaemon(t, paths, &cfg)
	db, err := globaldb.OpenGlobalDB(t.Context(), paths.DatabaseFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	manager, err := newSettingsUpdateManager(d, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	s := &restartSchedule{d: d, db: db, manager: manager}
	sessions := &fakeSessionManager{}
	d.runtimeWorkers.schedule = s
	d.sessions = sessions
	d.config = cfg
	d.startedAt = time.Now().UTC().Add(-time.Minute)
	d.executable = func() (string, error) { return "/usr/bin/compozy", nil }
	d.startDetached = func(context.Context, detachedStartRequest) (restartProcess, error) {
		return restartProcessStub{pid: 9001}, nil
	}
	d.signalProcess = func(int, syscall.Signal) error { t.Fatal("unexpected stop signal"); return nil }
	return s, sessions
}

func TestScheduledRestart(t *testing.T) {
	t.Parallel()
	t.Run("Should bound the sum of terminal typing intervals across idle gaps (UT-043)", func(t *testing.T) {
		t.Parallel()
		var budget typingBudget
		now := time.Now()
		row := &store.ScheduledRestart{ID: "srs-typing", RequestedAt: now}
		for i := range 5 {
			key := now.Add(time.Duration(i) * time.Hour)
			if !budget.wait(row, key, key) || !budget.wait(row, key.Add(typingGrace-time.Second), key) ||
				budget.wait(row, key.Add(typingGrace), key) {
				t.Fatalf("incorrect grace interval %d", i)
			}
		}
		key := now.Add(6 * time.Hour)
		if budget.wait(row, key, key) {
			t.Fatal("typing exceeded ten minutes")
		}
		row.ID = "srs-next"
		if !budget.wait(row, key, key) {
			t.Fatal("a new schedule inherited a typing hold")
		}
	})
	t.Run("Should ask each hour without forcing a restart (UT-044)", func(t *testing.T) {
		t.Parallel()
		s, sessions := newScheduleFixture(t)
		sessions.infos = []*session.Info{{ID: "s", Prompting: true}}
		now := time.Now().UTC()
		s.d.now = func() time.Time { return now }
		ctx := t.Context()
		result, err := s.d.ScheduleRestart(
			ctx,
			contract.ScheduleRestartRequest{Action: "restart"},
			tools.Scope{AllProfiles: true, Operator: true},
		)
		if err != nil {
			t.Fatal(err)
		}
		for i := range 3 {
			now = now.Add(time.Hour)
			if err := s.tick(ctx, s.d.startedAt); err != nil {
				t.Fatal(err)
			}
			row, err := s.db.ReadScheduledRestart(ctx, result.ID)
			if err != nil || row.State != "asking" || row.Revision != int64(i+2) ||
				!row.AskAt.Equal(now) ||
				s.d.IsDraining() {
				t.Fatalf("hour %d: schedule = %+v, err = %v", i+1, row, err)
			}
		}
	})
	t.Run("Should fence stale revisions and answers for closed schedules (UT-047)", func(t *testing.T) {
		t.Parallel()
		s, _ := newScheduleFixture(t)
		ctx := t.Context()
		scope := tools.Scope{Operator: true, AllProfiles: true}
		req := contract.ScheduleRestartRequest{Action: "restart"}
		first, err := s.d.ScheduleRestart(ctx, req, scope)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.d.ScheduleRestart(ctx, req, scope); !errors.Is(err, core.ErrRestartAlreadyScheduled) {
			t.Fatalf("duplicate error = %v", err)
		}
		answer := contract.ScheduledRestartAnswer{Revision: first.Revision, Answer: "keep_waiting"}
		kept, err := s.d.AnswerScheduledRestart(ctx, first.ID, answer, scope)
		if err != nil {
			t.Fatal(err)
		}
		answer.Answer = "cancel"
		if _, err := s.d.AnswerScheduledRestart(
			ctx,
			first.ID,
			answer,
			scope,
		); !errors.Is(
			err,
			core.ErrScheduleChanged,
		) {
			t.Fatalf("stale answer = %v", err)
		}
		answer.Revision = kept.Revision
		closed, err := s.d.AnswerScheduledRestart(ctx, first.ID, answer, scope)
		if err != nil || closed.State != "canceled" {
			t.Fatalf("cancel = %+v, %v", closed, err)
		}
		second, err := s.d.ScheduleRestart(ctx, req, scope)
		if err != nil {
			t.Fatal(err)
		}
		answer.Revision, answer.Answer = closed.Revision, "restart_now"
		if _, err := s.d.AnswerScheduledRestart(
			ctx,
			first.ID,
			answer,
			scope,
		); !errors.Is(
			err,
			core.ErrScheduleChanged,
		) {
			t.Fatalf("closed answer = %v", err)
		}
		open, err := s.db.ReadScheduledRestart(ctx, "")
		if err != nil || open.ID != second.ID || open.Immediate || open.Revision != 1 {
			t.Fatalf("open schedule = %+v, %v", open, err)
		}
	})
}

func openReportStore(t *testing.T, paths compozyconfig.HomePaths) *globaldb.GlobalDB {
	t.Helper()
	db, err := globaldb.OpenGlobalDB(t.Context(), paths.DatabaseFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return db
}

func openReport(t *testing.T, db *globaldb.GlobalDB, id string) {
	t.Helper()
	if err := db.OpenRestart(t.Context(), store.DaemonRestart{ID: id, Kind: "system", Cause: "signal"}); err != nil {
		t.Fatal(err)
	}
}

func putReportItem(t *testing.T, db *globaldb.GlobalDB, id, profileID, kind, item, outcome, reason string) {
	t.Helper()
	if err := db.PutRestartItem(
		t.Context(),
		store.DaemonRestartItem{
			RestartID: id,
			ProfileID: profileID,
			Kind:      kind,
			ItemID:    item,
			Outcome:   outcome,
			Reason:    reason,
		},
	); err != nil {
		t.Fatal(err)
	}
}

func settleReport(t *testing.T, db *globaldb.GlobalDB, id string, at time.Time) {
	t.Helper()
	if err := db.MarkRestartReady(t.Context(), id, at); err != nil {
		t.Fatal(err)
	}
	if err := db.SettleRestart(t.Context(), id, at); err != nil {
		t.Fatal(err)
	}
}

func reportScope(profileID string) attention.Scope {
	return attention.Scope{ProfileID: profileID, ActorKind: "operator", ActorID: "local", Population: "all"}
}

func reportNotices(t *testing.T, db *globaldb.GlobalDB, profileID string, n int) []notifications.OperatorNotice {
	t.Helper()
	notices, err := db.ListUnreadOperatorNotices(t.Context(), reportScope(profileID))
	if err != nil || len(notices) != n {
		t.Fatalf("expected %d notices for %s, got %+v, %v", n, profileID, notices, err)
	}
	return notices
}

func reportInterruption(t *testing.T, db *globaldb.GlobalDB, restartID, profileID, sid string) {
	t.Helper()
	row := store.SessionInfo{
		ID:            sid,
		ProfileID:     profileID,
		AgentName:     "reporter",
		Name:          "Payments",
		SessionType:   "user",
		State:         "active",
		RuntimeStatus: store.SessionRuntimeUnbound,
	}
	if err := db.RegisterSession(t.Context(), &row); err != nil {
		t.Fatal(err)
	}
	u := store.InterruptionUpdate{
		ID:            "int-" + sid,
		SessionID:     sid,
		TurnID:        "turn-" + sid,
		RestartID:     restartID,
		State:         store.InterruptionNeedsYou,
		Reason:        "disabled",
		InterruptedAt: store.FormatTimestamp(time.Now()),
	}
	if err := db.ProjectInterruption(t.Context(), u); err != nil {
		t.Fatal(err)
	}
}

func reportOtherProfile(t *testing.T, db *globaldb.GlobalDB, paths compozyconfig.HomePaths) string {
	t.Helper()
	manager, err := profile.NewManager(profile.WithStore(db), profile.WithHomePaths(paths))
	if err != nil {
		t.Fatal(err)
	}
	p, err := manager.Create(t.Context(), profile.CreateInput{Name: "report-owner"})
	if err != nil {
		t.Fatal(err)
	}
	return p.ID
}

func firstReportBoot(t *testing.T, interrupted bool) (*Daemon, *globaldb.GlobalDB, *bootState) {
	t.Helper()
	paths := testHomePaths(t)
	cfg := testConfig(t, paths)
	d := newTestDaemon(t, paths, &cfg)
	db := openReportStore(t, paths)
	d.registry = db
	if interrupted {
		reportInterruption(t, db, "", store.DefaultProfileID, "sess-upgrade")
	}
	state := &bootState{startedAt: time.Now().UTC()}
	if err := d.recordBoot(t.Context(), state, db); err != nil {
		t.Fatal(err)
	}
	settleReport(t, db, state.restartID, state.restartBootAt)
	return d, db, state
}

func restartHookRecorder(t *testing.T) (*hooks.Hooks, <-chan hooks.DaemonRestartSettledPayload) {
	t.Helper()
	events := make(chan hooks.DaemonRestartSettledPayload, 8)
	executor := hooks.NewTypedNativeExecutor(
		func(_ context.Context, _ hooks.RegisteredHook, payload hooks.DaemonRestartSettledPayload) (hooks.DaemonRestartObservationPatch, error) {
			events <- payload
			return hooks.DaemonRestartObservationPatch{}, nil
		},
	)
	dispatcher := hooks.NewHooks(
		hooks.WithNativeDeclarations([]hooks.HookDecl{
			{
				Name:         "restart-observer",
				Event:        hooks.HookDaemonRestartSettled,
				Mode:         hooks.HookModeAsync,
				ExecutorKind: hooks.HookExecutorNative,
			},
		}),
		hooks.WithExecutorResolver(func(hooks.HookDecl) (hooks.Executor, error) { return executor, nil }),
	)
	t.Cleanup(dispatcher.Close)
	if err := dispatcher.Rebuild(t.Context()); err != nil {
		t.Fatal(err)
	}
	return dispatcher, events
}

func TestRestartReportNotices(t *testing.T) {
	t.Parallel()
	t.Run("Should emit zero counts once even when a profile joins later (UT-050)", func(t *testing.T) {
		t.Parallel()
		paths := testHomePaths(t)
		db := openReportStore(t, paths)
		ctx := t.Context()
		now := time.Now().UTC().Truncate(time.Second)
		dispatcher, events := restartHookRecorder(t)
		var logs strings.Builder
		logger := slog.New(slog.NewTextHandler(&logs, nil))
		state := &bootState{registry: db, startedAt: now.Add(-time.Second), logger: logger, hookDispatcher: dispatcher}
		state.attachRestartObserver(ctx)
		const id = "rst-empty"
		openReport(t, db, id)
		settleReport(t, db, id, now)
		late := reportOtherProfile(t, db, paths)
		if err := db.SettleRestart(ctx, id, now.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		var decisions int
		if err := db.ReadDB().QueryRowContext(ctx,
			"SELECT COUNT(*) FROM daemon_restart_notices WHERE restart_id = ? AND profile_id = ?", id, late,
		).Scan(&decisions); err != nil || decisions != 1 {
			t.Fatalf("late profile decisions = %d, error = %v", decisions, err)
		}
		dispatcher.Close()
		if len(events) != 1 {
			t.Fatalf("received %d events for an empty restart, want one", len(events))
		}
		if event := <-events; event.RestartID != id || event.Counts != (hooks.DaemonRestartCounts{}) {
			t.Fatalf("empty restart = %+v", event)
		}
		log := logs.String()
		if strings.Count(log, "daemon: restart settled") != 1 || !strings.Contains(log, "time_to_ready_ms=1000") ||
			!strings.Contains(
				log,
				"live_terminals=0",
			) || !strings.Contains(log, "restart_id="+id) || strings.Contains(log, late) {
			t.Fatalf("restart log = %q", log)
		}
	})
	t.Run("Should emit one restart hook across profiles and subsequent boots (UT-050)", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		paths := testHomePaths(t)
		cfg := testConfig(t, paths)
		d := newTestDaemon(t, paths, &cfg)
		db := openReportStore(t, paths)
		other := reportOtherProfile(t, db, paths)
		dispatcher, events := restartHookRecorder(t)
		now := time.Now().UTC()
		state := &bootState{registry: db, startedAt: now, logger: discardLogger(), hookDispatcher: dispatcher}
		if err := d.recordBoot(ctx, state, db); err != nil {
			t.Fatal(err)
		}
		state.attachRestartObserver(ctx)
		settleReport(t, db, state.restartID, now)
		const id = "rst-observed"
		openReport(t, db, id)
		putReportItem(t, db, id, other, "turn", "turn-other", "continued", "")
		putReportItem(t, db, id, other, "process", "42", "continued", "survived")
		putReportItem(t, db, id, store.DefaultProfileID, "terminal", "term-start", "pending", "")
		settleReport(t, db, id, now)
		putReportItem(t, db, id, store.DefaultProfileID, "terminal", "term-start", "relaunched", "")
		if err := db.SettleRestart(ctx, id, now.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		next := &bootState{
			registry:       db,
			startedAt:      now.Add(time.Hour),
			logger:         discardLogger(),
			hookDispatcher: dispatcher,
		}
		if err := d.recordBoot(ctx, next, db); err != nil {
			t.Fatal(err)
		}
		next.attachRestartObserver(ctx)
		dispatcher.Close()
		if len(events) != 1 {
			t.Fatalf("received %d events, want one", len(events))
		}
		event := <-events
		if event.Event != hooks.HookDaemonRestartSettled || event.RestartID != id || event.Kind != systemExit ||
			event.Counts != (hooks.DaemonRestartCounts{Continued: 1, Relaunched: 1}) {
			t.Fatalf("restart hook = %+v", event)
		}
	})
	t.Run("Should keep the first heartbeat without a restart in a new home (UT-051)", func(t *testing.T) {
		t.Parallel()
		d, db, first := firstReportBoot(t, false)
		ctx := t.Context()
		scope := tools.Scope{Operator: true, ProfileID: store.DefaultProfileID}
		if at, err := db.LastRestartHeartbeat(ctx); err != nil || at.IsZero() {
			t.Fatalf("first heartbeat = %v, err = %v", at, err)
		}
		if history, err := d.RestartHistory(ctx, scope, 20); err != nil || len(history.Restarts) != 0 {
			t.Fatalf("first history = %+v, err = %v", history, err)
		}
		if _, err := d.RestartReport(ctx, scope, first.restartID, 20, ""); !errors.Is(err, core.ErrRestartNotFound) {
			t.Fatalf("first report error = %v, want ErrRestartNotFound", err)
		}
	})
	t.Run("Should list only the first restart after a system stop (UT-051)", func(t *testing.T) {
		t.Parallel()
		d, db, first := firstReportBoot(t, false)
		ctx := t.Context()
		if err := first.restartHistory.save(ctx, db, systemExit); err != nil {
			t.Fatal(err)
		}
		next := &bootState{startedAt: time.Now().UTC()}
		if err := d.recordBoot(ctx, next, db); err != nil {
			t.Fatal(err)
		}
		history, err := d.RestartHistory(ctx, tools.Scope{Operator: true, ProfileID: store.DefaultProfileID}, 20)
		if err != nil || len(history.Restarts) != 1 || history.Restarts[0].ID != next.restartID ||
			history.Restarts[0].Kind != systemExit || history.Restarts[0].Cause != "signal" {
			t.Fatalf("history after system stop = %+v, err = %v", history, err)
		}
	})
	t.Run("Should show a turn interrupted before the first recorded start (UT-051)", func(t *testing.T) {
		t.Parallel()
		d, _, first := firstReportBoot(t, true)
		ctx := t.Context()
		scope := tools.Scope{Operator: true, ProfileID: store.DefaultProfileID}
		history, err := d.RestartHistory(ctx, scope, 20)
		if err != nil || len(history.Restarts) != 1 || history.Restarts[0].ID != first.restartID ||
			history.Restarts[0].Counts.NeedsYou != 1 {
			t.Fatalf("upgrade history = %+v, err = %v", history, err)
		}
		report, err := d.RestartReport(ctx, scope, first.restartID, 20, "")
		if err != nil || report.Kind != systemExit || report.Cause != "" || len(report.Items) != 1 ||
			report.Items[0].SessionID != "sess-upgrade" {
			t.Fatalf("upgrade report = %+v, err = %v", report, err)
		}
	})
	t.Run("Should retry a failed pause notice without a partial decision (UT-052)", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openReportStore(t, testHomePaths(t))
		now := time.Now().UTC()
		const id = "rst-pause"
		dispatcher, events := restartHookRecorder(t)
		state := &bootState{registry: db, startedAt: now, logger: discardLogger(), hookDispatcher: dispatcher}
		state.attachRestartObserver(ctx)
		openReport(t, db, id)
		putReportItem(t, db, id, store.DefaultProfileID, "turn", "turn-paused", "needs_you", "crash_loop")
		if err := db.MarkRestartReady(ctx, id, now); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().ExecContext(ctx, `CREATE TRIGGER reject_pause BEFORE INSERT ON operator_notice_outbox
			BEGIN SELECT RAISE(ABORT, 'pause notice unavailable'); END`); err != nil {
			t.Fatal(err)
		}
		if err := db.SettleRestart(
			ctx,
			id,
			now,
		); err == nil ||
			!strings.Contains(err.Error(), "pause notice unavailable") {
			t.Fatalf("failed notice insert = %v", err)
		}
		checkDecisions := func(want int) {
			t.Helper()
			var decisions int
			const query = "SELECT COUNT(*) FROM daemon_restart_notices WHERE restart_id = ? AND profile_id = ?"
			err := db.ReadDB().QueryRowContext(ctx, query, id, store.DefaultProfileID).Scan(&decisions)
			if err != nil || decisions != want {
				t.Fatalf("decisions = %d, want %d, err = %v", decisions, want, err)
			}
		}
		checkDecisions(0)
		reportNotices(t, db, store.DefaultProfileID, 0)
		if _, err := db.DB().ExecContext(ctx, "DROP TRIGGER reject_pause"); err != nil {
			t.Fatal(err)
		}
		if err := state.recoverRestartDecision(ctx, db, now, now.Add(time.Second)); err != nil {
			t.Fatal(err)
		}
		state.attachRestartObserver(ctx)
		if err := db.SettleRestart(ctx, id, now.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		checkDecisions(1)
		dispatcher.Close()
		if len(events) != 1 {
			t.Fatalf("received %d events after rollback and recovery, want one", len(events))
		}
		if event := <-events; event.RestartID != id || !event.Timestamp.Equal(now.Add(time.Second)) ||
			event.Counts.NeedsYou != 1 {
			t.Fatalf("recovered event = %+v", event)
		}
		notice := reportNotices(t, db, store.DefaultProfileID, 1)[0]
		if notice.Action != "restart_paused" || notice.Resource != id || notice.Body != "Needs you: 1." ||
			!notice.At.Equal(now.Add(time.Second)) {
			t.Fatalf("pause notice = %+v", notice)
		}
	})
	t.Run(
		"Should decide once per profile across boots and ignore earlier interruptions alone (UT-050)",
		func(t *testing.T) {
			t.Parallel()
			paths := testHomePaths(t)
			db := openReportStore(t, paths)
			other := reportOtherProfile(t, db, paths)
			now := time.Now().UTC()
			openReport(t, db, "rst-first")
			reportInterruption(t, db, "rst-first", store.DefaultProfileID, "sess-first")
			reportInterruption(t, db, "rst-first", other, "sess-other")
			settleReport(t, db, "rst-first", now)
			for _, profileID := range []string{store.DefaultProfileID, other} {
				n := reportNotices(t, db, profileID, 1)[0]
				wantID := "onot-rst-first-" + profileID //nolint:misspell // Existing notice ID prefix.
				if n.NotificationID != wantID || n.Resource != "rst-first" ||
					!strings.Contains(n.Body, "Needs you: 1.") ||
					strings.Contains(n.Body, "sess-") {
					t.Fatalf("notice=%+v", n)
				}
			}
			if err := db.RecoverRestartDecision(t.Context(), now.Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
			openReport(t, db, "rst-second")
			settleReport(t, db, "rst-second", now.Add(time.Hour))
			for _, profileID := range []string{store.DefaultProfileID, other} {
				n := reportNotices(t, db, profileID, 1)[0]
				if n.Resource != "rst-first" || !n.At.Equal(now) {
					t.Fatalf("older items caused another notice: %+v", n)
				}
			}
		},
	)
	t.Run("Should show the saved terminal run and both versions only after a change (UT-051)", func(t *testing.T) {
		t.Parallel()
		db := openReportStore(t, testHomePaths(t))
		ctx := t.Context()
		now := time.Now().UTC()
		const id = "rst-version"
		if err := db.OpenRestart(
			ctx,
			store.DaemonRestart{ID: id, Kind: "planned", Cause: "update", FromVersion: "1.0.0", ToVersion: "1.0.1"},
		); err != nil {
			t.Fatal(err)
		}
		record := terminal.Record{
			ID:          "term-000000000001",
			WorkspaceID: "ws",
			ProfileID:   store.DefaultProfileID,
			Run:         1,
			Mode:        terminal.ModePipe,
			OwnerKind:   "operator",
			InstanceID:  "before",
			StartedAt:   now.Add(-time.Hour),
			SeqLimit:    terminal.SequenceBlock,
			LaunchJSON:  `{"argv":["echo"]}`,
			Command:     "echo",
		}
		if err := db.ReserveTerminalRun(ctx, record); err != nil {
			t.Fatal(err)
		}
		if _, err := db.EndTerminalRuns(ctx, record.InstanceID, terminal.DaemonRestarted, now); err != nil {
			t.Fatal(err)
		}
		if err := db.CaptureRestartResources(ctx, id, now.Add(-time.Hour), now, false); err != nil {
			t.Fatal(err)
		}
		settleReport(t, db, id, now)
		d := &Daemon{}
		d.registry = db
		scope := tools.Scope{Operator: true, ProfileID: store.DefaultProfileID}
		report, err := d.RestartReport(ctx, scope, id, 20, "")
		if err != nil || len(report.Items) != 1 || report.FromVersion != "1.0.0" || report.ToVersion != "1.0.1" ||
			report.Counts.Ended != 1 {
			t.Fatalf("report=%+v err=%v", report, err)
		}
		item := report.Items[0]
		if item.Run != 1 || item.CanRunAgain == nil || !*item.CanRunAgain || item.Label != "echo" {
			t.Fatalf("terminal=%+v", item)
		}
		reportNotices(t, db, store.DefaultProfileID, 0)
	})
	t.Run("Should retain a successful report without a notice (UT-051)", func(t *testing.T) {
		t.Parallel()
		db := openReportStore(t, testHomePaths(t))
		openReport(t, db, "rst-ok")
		putReportItem(t, db, "rst-ok", store.DefaultProfileID, "turn", "turn-done", "continued", "")
		putReportItem(t, db, "rst-ok", store.DefaultProfileID, "process", "42", "continued", "survived")
		settleReport(t, db, "rst-ok", time.Now())
		reportNotices(t, db, store.DefaultProfileID, 0)
		d := &Daemon{}
		d.registry = db
		history, err := d.RestartHistory(
			t.Context(),
			tools.Scope{Operator: true, ProfileID: store.DefaultProfileID},
			20,
		)
		if err != nil || len(history.Restarts) != 1 || history.Restarts[0].SettledAt == nil ||
			history.Restarts[0].Counts.Continued != 1 {
			t.Fatalf("history=%+v err=%v", history, err)
		}
	})
	t.Run("Should report a crashed terminal only on the boot that recovered it (UT-050)", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openReportStore(t, testHomePaths(t))
		bootB := time.Now().UTC()
		bootC := bootB.Add(time.Hour)
		start := func(id terminal.ID, instance string, at time.Time) {
			t.Helper()
			record := terminal.Record{
				ID: id, WorkspaceID: "ws", ProfileID: store.DefaultProfileID, Run: 1,
				Mode: terminal.ModePipe, OwnerKind: "operator", InstanceID: instance,
				StartedAt: at, SeqLimit: terminal.SequenceBlock,
			}
			if err := db.ReserveTerminalRun(ctx, record); err != nil {
				t.Fatal(err)
			}
			ok, err := db.AdvanceTerminalRun(ctx, record.RunRef, terminal.Launching, terminal.Live,
				terminal.RunChange{PID: 42, ProcessStartedAt: at})
			if err != nil || !ok {
				t.Fatalf("activate %s = %t, error = %v", id, ok, err)
			}
		}
		start("term-crashed", "a", bootB.Add(-time.Minute))
		if err := db.OpenRestart(ctx, store.DaemonRestart{ID: "rst-b", Kind: "crash"}); err != nil {
			t.Fatal(err)
		}
		if err := db.CaptureRestartResources(ctx, "rst-b", bootB.Add(-time.Hour), bootB, false); err != nil {
			t.Fatal(err)
		}
		// Recovery records the end after boot B starts when the time of the crash is unknown.
		if _, err := db.EndTerminalRuns(ctx, "", terminal.DaemonCrashed, bootB.Add(time.Second)); err != nil {
			t.Fatal(err)
		}
		settleReport(t, db, "rst-b", bootB.Add(2*time.Second))
		start("term-clean", "b", bootB.Add(time.Minute))
		if _, err := db.EndTerminalRuns(ctx, "b", terminal.SystemStopped, bootC.Add(-time.Second)); err != nil {
			t.Fatal(err)
		}
		openReport(t, db, "rst-c")
		if err := db.CaptureRestartResources(ctx, "rst-c", bootB, bootC, false); err != nil {
			t.Fatal(err)
		}
		settleReport(t, db, "rst-c", bootC)
		for id, want := range map[string]string{"rst-b": "term-crashed", "rst-c": "term-clean"} {
			data, err := db.ReadRestartReport(ctx, id, nil)
			if err != nil || len(data.Entries) != 1 || data.Entries[0].ItemID != want ||
				data.Entries[0].Outcome != "ended" {
				t.Fatalf("report %s = %+v, error = %v, want only %s", id, data.Entries, err, want)
			}
		}
	})
	t.Run("Should wait for a retry that survived a second boot (UT-050)", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openReportStore(t, testHomePaths(t))
		now := time.Now().UTC()
		const id = "rst-retry"
		openReport(t, db, id)
		// The previous daemon stopped between attempts, before it started the next run.
		_, err := db.DB().ExecContext(ctx, `INSERT INTO terminal_records
			(terminal_id,profile_id,mode,owner_kind,instance_id,state,end_reason,ended_at,restartable,relaunch,run)
			VALUES ('term-retry',?1,'pipe','operator','old','ended','did_not_start',?2,1,'pending',2),
			       ('term-closed',?1,'pipe','operator','old','ended','did_not_start',?2,0,'none',1)`,
			store.DefaultProfileID, store.FormatTimestamp(now.Add(-2*time.Hour)))
		if err != nil {
			t.Fatal(err)
		}
		if err := db.CaptureRestartResources(ctx, id, now.Add(-time.Hour), now, false); err != nil {
			t.Fatal(err)
		}
		settleReport(t, db, id, now)
		data, err := db.ReadRestartReport(ctx, id, nil)
		if err != nil || len(data.History) != 1 || !data.History[0].SettledAt.IsZero() ||
			len(data.Entries) != 1 || data.Entries[0].ItemID != "term-retry" ||
			data.Entries[0].Outcome != store.RestartItemPending {
			t.Fatalf("retry report=%+v err=%v", data, err)
		}
		reportNotices(t, db, store.DefaultProfileID, 0)
		putReportItem(t, db, id, store.DefaultProfileID, "terminal", "term-retry", "ended", "attempt_limit")
		data, err = db.ReadRestartReport(ctx, id, nil)
		if err != nil || len(data.History) != 1 || data.History[0].SettledAt.IsZero() ||
			len(data.Entries) != 1 || data.Entries[0].Outcome != "ended" || data.Entries[0].Reason != "attempt_limit" {
			t.Fatalf("settled report=%+v err=%v", data, err)
		}
		reportNotices(t, db, store.DefaultProfileID, 0)
	})
	t.Run("Should decide at five minutes and let a pending item settle later (UT-050)", func(t *testing.T) {
		t.Parallel()
		db := openReportStore(t, testHomePaths(t))
		now := time.Now()
		var decisions []globaldb.RestartSettlement
		db.SetRestartSettlementSignal(func(_ context.Context, result globaldb.RestartSettlement) {
			decisions = append(decisions, result)
		})
		openReport(t, db, "rst-late")

		putReportItem(t, db, "rst-late", store.DefaultProfileID, "terminal", "term-late", "pending", "")
		settleReport(t, db, "rst-late", now)
		reportNotices(t, db, store.DefaultProfileID, 0)
		if err := db.SettleRestart(t.Context(), "rst-late", now.Add(5*time.Minute)); err != nil {
			t.Fatal(err)
		}
		n := reportNotices(t, db, store.DefaultProfileID, 1)[0]
		if n.Body != "Pending: 1." {
			t.Fatalf("notice=%+v", n)
		}
		putReportItem(t, db, "rst-late", store.DefaultProfileID, "terminal", "term-late", "relaunched", "")
		reportNotices(t, db, store.DefaultProfileID, 1)
		if len(decisions) != 1 || decisions[0].Counts.Pending != 1 || !decisions[0].At.Equal(now.Add(5*time.Minute)) {
			t.Fatalf("deadline decisions = %+v", decisions)
		}
		data, err := db.ReadRestartReport(t.Context(), "rst-late", nil)
		if err != nil || len(data.History) != 1 || data.History[0].SettledAt.IsZero() {
			t.Fatalf("late report=%+v err=%v", data, err)
		}
	})
}
