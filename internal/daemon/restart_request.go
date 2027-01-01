package daemon

import (
	"context"

	"errors"
	"fmt"
	"os"

	"strings"
	"syscall"
	"time"

	"github.com/compozy/compozy/internal/api/core"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/service"
	compozyupdate "github.com/compozy/compozy/internal/update"

	"uuid"
)

func advanceRestartOperation(
	current RestartOperation,
	transition restartTransition,
	now time.Time,
) (RestartOperation, error) {
	nextStatus := transition.status
	if nextStatus == "" {
		return RestartOperation{}, errors.New("daemon: restart transition status is required")
	}
	if current.terminal() {
		return RestartOperation{}, fmt.Errorf(
			"%w: %s -> %s",
			errInvalidRestartTransition,
			current.Status,
			nextStatus,
		)
	}
	if !restartTransitionAllowed(current.Status, nextStatus) {
		return RestartOperation{}, fmt.Errorf(
			"%w: %s -> %s",
			errInvalidRestartTransition,
			current.Status,
			nextStatus,
		)
	}

	next := current
	next.Status = nextStatus
	next.UpdatedAt = now
	if next.terminal() {
		next.Progress = nil
	}

	switch nextStatus {
	case RestartStatusFailed:
		reason := strings.TrimSpace(transition.failureReason)
		if reason == "" {
			return RestartOperation{}, errors.New("daemon: failed restart transition requires failure reason")
		}
		completedAt := now
		next.FailureReason = reason
		next.NewPID = 0
		next.CompletedAt = &completedAt
	case RestartStatusReady:
		if transition.newPID <= 0 {
			return RestartOperation{}, errors.New("daemon: ready restart transition requires new pid")
		}
		completedAt := now
		next.NewPID = transition.newPID
		next.FailureReason = ""
		next.CompletedAt = &completedAt
	default:
		next.NewPID = 0
		next.FailureReason = ""
		next.CompletedAt = nil
	}

	if err := next.Validate(); err != nil {
		return RestartOperation{}, err
	}
	return next, nil
}

func restartTransitionAllowed(current RestartStatus, next RestartStatus) bool {
	switch current {
	case RestartStatusPending:
		return next == RestartStatusStopping || next == RestartStatusFailed
	case RestartStatusStopping:
		return next == RestartStatusWaitingRelease || next == RestartStatusFailed
	case RestartStatusWaitingRelease:
		return next == RestartStatusStarting || next == RestartStatusFailed
	case RestartStatusStarting:
		return next == RestartStatusReady || next == RestartStatusFailed
	default:
		return false
	}
}

// ErrRestartInProgress reports a restart request made while another one is still running.
var ErrRestartInProgress = errors.New("daemon: restart already in progress")

// RequestRestart pre-flights the replacement, selects its launcher, and signals graceful shutdown.
func (d *Daemon) RequestRestart(ctx context.Context) (RestartOperation, error) {
	return d.requestRestart(ctx, nil)
}

func (d *Daemon) requestRestart(ctx context.Context, attempt *restartAttempt) (RestartOperation, error) {
	if ctx == nil {
		return RestartOperation{}, errors.New("daemon: restart context is required")
	}

	if attempt != nil {
		existing, readErr := newRestartStore(d.homePaths, d.now).Get(attempt.row.ID)
		if readErr == nil && existing.CorrelationID == attempt.row.ID {
			return existing, nil
		}
		if readErr != nil && !errors.Is(readErr, ErrRestartOperationNotFound) {
			return RestartOperation{}, readErr
		}
	}
	runtime, err := d.restartRequestRuntime()
	if err != nil {
		return RestartOperation{}, err
	}
	if d.restartInProgress() {
		return RestartOperation{}, ErrRestartInProgress
	}
	journal, err := compozyupdate.NewOperationStore(d.homePaths, nil)
	if err != nil {
		return RestartOperation{}, err
	}
	var operation RestartOperation
	running := compozyupdate.DaemonIdentity{PID: runtime.pid, StartedAt: runtime.startedAt}
	err = journal.WithDaemonRestart(ctx, running, func(correlationID string) error {
		cause := core.RestartRequestSource(ctx)
		if correlationID != "" {
			cause = "update"
		}
		if !d.claimRestartFrom(cause) {
			return ErrRestartInProgress
		}
		var signalErr error
		operation, signalErr = d.prepareAndSignalRestart(ctx, runtime, attempt, correlationID)
		if signalErr != nil {
			d.releaseRestart()
		}
		return signalErr
	})
	return operation, err
}

func (d *Daemon) prepareAndSignalRestart(
	ctx context.Context,
	runtime restartRequestRuntime,
	attempt *restartAttempt,
	correlationID string,
) (RestartOperation, error) {
	store := newRestartStore(d.homePaths, runtime.now)
	operation := runtime.newOperation()
	operation.CorrelationID = correlationID
	var err error
	if attempt == nil {
		operation, err = store.Create(operation)
		if err != nil {
			return RestartOperation{}, err
		}
	} else {
		operation.CorrelationID, operation.OperationID = attempt.row.ID, attempt.row.ID
	}

	supervisor, err := service.DetectSupervisor(ctx, operation.OldPID)
	if err != nil {
		if attempt != nil {
			return RestartOperation{}, err
		}
		return failRestartOperation(store, operation, "check daemon service", err)
	}
	if err := runtime.preflightReplacement(ctx, operation.OperationID, supervisor != ""); err != nil {
		if attempt != nil {
			return RestartOperation{}, err
		}
		return failRestartOperation(store, operation, restartPreflightFailureAction, err)
	}
	if attempt != nil {
		// No helper or journal can outlive an attempt that lost its lease.
		if err := attempt.commit(ctx); err != nil {
			return RestartOperation{}, err
		}
		operation, err = store.Create(operation)
		if err != nil {
			return RestartOperation{}, err
		}
	}

	if supervisor == "" {
		if err := runtime.launchRelaunchHelper(ctx, d.homePaths, operation.OperationID); err != nil {
			return failRestartOperation(store, operation, "spawn relaunch helper", err)
		}
	}

	operation, err = store.Transition(operation.OperationID, restartTransition{status: RestartStatusStopping})
	if err != nil {
		return RestartOperation{}, fmt.Errorf("daemon: mark restart operation stopping: %w", err)
	}

	if supervisor != "" {
		if err := fileutil.AtomicWritePrivateFile(d.serviceRestartPath(), []byte(operation.OperationID)); err != nil {
			return failRestartOperation(store, operation, "write service restart handoff", err)
		}
		d.mu.Lock()
		d.serviceRestart = supervisor
		d.mu.Unlock()
	}
	if err := runtime.signalProcess(operation.OldPID, syscall.SIGTERM); err != nil {
		return failRestartOperation(store, operation, "signal daemon shutdown", err)
	}
	if attempt == nil {
		d.supersedeWaitingRestart(ctx)
	}
	return operation, nil
}

// claimRestart takes the single restart claim. It is held from before the pre-flight until the
// request fails, or until the shutdown the request signaled resets the runtime state.
func (d *Daemon) claimRestart() bool { return d.claimRestartFrom("") }

func (d *Daemon) claimRestartFrom(cause string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.restartRequested || d.shutdown != nil {
		return false
	}
	d.restartRequested = true
	d.restartHistory.Cause = cause
	return true
}

// releaseRestart returns the claim of a request that did not signal the daemon.
func (d *Daemon) releaseRestart() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.restartRequested = false
	d.restartHistory.Cause = ""
	d.serviceRestart = ""
}

func (d *Daemon) restartRequestRuntime() (restartRequestRuntime, error) {
	d.mu.Lock()
	now := d.now
	startedAt := d.startedAt
	cfg := d.config
	sessions := d.sessions
	pidFn := d.pid
	startDetached := d.startDetached
	signalProcess := d.signalProcess
	preflight := d.preflightReplacement
	d.mu.Unlock()

	if startedAt.IsZero() || pidFn == nil {
		return restartRequestRuntime{}, errRestartNotRunning
	}
	if d.executable == nil {
		return restartRequestRuntime{}, errors.New("daemon: executable resolver is required")
	}
	if startDetached == nil {
		return restartRequestRuntime{}, errors.New("daemon: detached launcher is required")
	}
	if signalProcess == nil {
		return restartRequestRuntime{}, errors.New("daemon: signal function is required")
	}

	socketPath := strings.TrimSpace(cfg.Daemon.Socket)
	if socketPath == "" {
		socketPath = d.homePaths.DaemonSocket
	}

	activeSessions := 0
	if sessions != nil {
		activeSessions = len(sessions.List())
	}

	return restartRequestRuntime{
		now:           now,
		startedAt:     startedAt,
		socketPath:    socketPath,
		activeSession: activeSessions,
		pid:           pidFn(),
		executable:    d.installedExecutable,
		startDetached: startDetached,
		signalProcess: signalProcess,
		preflight:     preflight,
	}, nil
}

func (r restartRequestRuntime) newOperation() RestartOperation {
	return RestartOperation{
		OperationID:        uuid.NewV4().String(),
		Status:             RestartStatusPending,
		OldPID:             r.pid,
		OldStartedAt:       r.startedAt,
		OldSocketPath:      r.socketPath,
		ActiveSessionCount: r.activeSession,
	}
}

func (r restartRequestRuntime) launchRelaunchHelper(
	ctx context.Context,
	homePaths compozyconfig.HomePaths,
	operationID string,
) error {
	binary, err := r.executable()
	if err != nil {
		return fmt.Errorf("resolve relaunch helper executable: %w", err)
	}

	_, err = r.startDetached(ctx, detachedStartRequest{
		binary:  binary,
		args:    []string{harnessSummaryDefaultAgentName, "relaunch"},
		sandbox: withRestartOperationEnv(procutil.WithoutInternalHandoffEnv(os.Environ()), operationID),
		logPath: homePaths.DaemonStdioLogFile,
	})
	if err != nil {
		return fmt.Errorf("spawn relaunch helper: %w", err)
	}
	return nil
}

func failRestartOperation(
	store *restartStore,
	operation RestartOperation,
	action string,
	err error,
) (RestartOperation, error) {
	if err == nil {
		return operation, nil
	}

	failed, transitionErr := store.Transition(operation.OperationID, restartTransition{
		status:        RestartStatusFailed,
		failureReason: fmt.Sprintf("%s: %v", action, err),
	})
	if transitionErr == nil {
		operation = failed
		return operation, fmt.Errorf("daemon: %s: %w", action, err)
	}
	return operation, errors.Join(
		fmt.Errorf("daemon: %s: %w", action, err),
		fmt.Errorf("daemon: persist failed restart operation %q: %w", operation.OperationID, transitionErr),
	)
}

// GetRestartOperation reads one persisted restart operation by id.
func (d *Daemon) GetRestartOperation(ctx context.Context, operationID string) (RestartOperation, error) {
	operation, err := newRestartStore(d.homePaths, d.now).Get(operationID)
	if err != nil {
		return RestartOperation{}, err
	}
	if operation.Status == RestartStatusReady {
		if err := d.admission.CheckRuntime(ctx); err != nil {
			return RestartOperation{}, err
		}
	}
	return operation, nil
}
