package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/procutil"
)

// RelaunchHelperConfig configures one internal `compozy daemon relaunch` execution.
type RelaunchHelperConfig struct {
	HomePaths      compozyconfig.HomePaths
	OperationID    string
	Executable     func() (string, error)
	Sandbox        []string
	PollInterval   time.Duration
	ReleaseTimeout time.Duration
	ReadyTimeout   time.Duration
	ExitDrainWait  time.Duration
}

type relaunchHelper struct {
	cfg            RelaunchHelperConfig
	now            func() time.Time
	processAlive   func(int) bool
	inspectProcess func(int) (procutil.ScannedProcess, error)
	acquireLock    func(string, int) (*Lock, error)
	readInfo       func(string) (Info, error)
	startDetached  detachedStartFunc
}

// RunRelaunchHelper runs the detached helper that waits for daemon shutdown resources to release
// and then launches the replacement daemon.
func RunRelaunchHelper(ctx context.Context, cfg *RelaunchHelperConfig) error {
	return newRelaunchHelper(cfg).run(ctx)
}

func newRelaunchHelper(cfg *RelaunchHelperConfig) *relaunchHelper {
	normalized := *cfg
	if normalized.Executable == nil {
		normalized.Executable = os.Executable
	}
	// The executable can move while the helper waits for the old daemon to stop.
	path, err := normalized.Executable()
	if err == nil {
		info, statErr := statResolvedExecutable(path)
		if statErr != nil {
			info = nil
		}
		path = newRuntimeInstall(path, os.Args[0], info).installPath
	}
	normalized.Executable = func() (string, error) { return path, err }
	if len(normalized.Sandbox) == 0 {
		normalized.Sandbox = os.Environ()
	}
	if normalized.PollInterval <= 0 {
		normalized.PollInterval = defaultRestartPollInterval
	}
	if normalized.ReleaseTimeout <= 0 {
		normalized.ReleaseTimeout = defaultRestartReleaseWait
	}
	if normalized.ReadyTimeout <= 0 {
		normalized.ReadyTimeout = defaultRestartReadyWait
	}
	if normalized.ExitDrainWait <= 0 {
		normalized.ExitDrainWait = defaultRestartExitDrainWait
	}

	return &relaunchHelper{
		cfg:            normalized,
		now:            func() time.Time { return time.Now().UTC() },
		processAlive:   procutil.Alive,
		inspectProcess: procutil.InspectProcess,
		acquireLock:    AcquireLock,
		readInfo:       ReadInfo,
		startDetached:  defaultDetachedStart,
	}
}

func (h *relaunchHelper) run(ctx context.Context) error {
	if ctx == nil {
		return errors.New("daemon: relaunch helper context is required")
	}
	operationID := strings.TrimSpace(h.cfg.OperationID)
	if operationID == "" {
		return errors.New("daemon: restart operation id is required")
	}

	store := newRestartStore(h.cfg.HomePaths, h.now)
	operation, err := h.waitForStopping(ctx, store)
	if err != nil {
		return h.fail(store, operationID, fmt.Errorf("daemon: wait for restart stopping: %w", err))
	}
	if operation.terminal() {
		return nil
	}

	operation, err = store.Transition(operationID, restartTransition{
		status: RestartStatusWaitingRelease,
	})
	if err != nil {
		return err
	}

	operation, err = h.waitForRelease(ctx, store, operation)
	if err != nil {
		return h.fail(store, operationID, fmt.Errorf("daemon: wait for daemon release: %w", err))
	}
	if operation.terminal() {
		return nil
	}

	operation, err = store.Transition(operationID, restartTransition{
		status: RestartStatusStarting,
	})
	if err != nil {
		return err
	}

	binary, err := h.cfg.Executable()
	if err != nil {
		return h.fail(
			store,
			operationID,
			fmt.Errorf("daemon: resolve replacement executable: %w", err),
		)
	}

	replacement, err := h.startDetached(ctx, detachedStartRequest{
		binary:  binary,
		args:    []string{harnessSummaryDefaultAgentName, "start", "--foreground"},
		sandbox: withRestartOperationEnv(h.cfg.Sandbox, operation.OperationID),
		logPath: h.cfg.HomePaths.DaemonStdioLogFile,
	})
	if err != nil {
		return h.fail(
			store,
			operationID,
			fmt.Errorf("daemon: spawn replacement daemon: %w", err),
		)
	}

	return h.waitForReady(ctx, store, operationID, replacement)
}

func (h *relaunchHelper) waitForStopping(
	ctx context.Context,
	store *restartStore,
) (RestartOperation, error) {
	waitCtx, cancel := withTimeoutCap(ctx, h.cfg.ReleaseTimeout)
	defer cancel()

	ticker := time.NewTicker(h.cfg.PollInterval)
	defer ticker.Stop()

	for {
		operation, err := store.Get(h.cfg.OperationID)
		if err != nil {
			return RestartOperation{}, err
		}
		if operation.Status == RestartStatusStopping || operation.terminal() {
			return operation, nil
		}

		select {
		case <-waitCtx.Done():
			return RestartOperation{}, errors.New("daemon: restart operation did not enter stopping before timeout")
		case <-ticker.C:
		}
	}
}

func (h *relaunchHelper) waitForRelease(
	ctx context.Context,
	store *restartStore,
	operation RestartOperation,
) (RestartOperation, error) {
	waitCtx, cancel := withTimeoutCap(ctx, h.cfg.ReleaseTimeout)
	defer cancel()

	ticker := time.NewTicker(h.cfg.PollInterval)
	defer ticker.Stop()

	for {
		current, err := store.Get(operation.OperationID)
		if err != nil {
			return RestartOperation{}, err
		}
		if current.terminal() {
			return current, nil
		}

		released, err := h.releaseConditionsMet(waitCtx, current)
		if err != nil {
			return RestartOperation{}, err
		}
		if released {
			return current, nil
		}

		select {
		case <-waitCtx.Done():
			return RestartOperation{}, errors.New("daemon: release wait timed out")
		case <-ticker.C:
		}
	}
}

func (h *relaunchHelper) releaseConditionsMet(ctx context.Context, operation RestartOperation) (bool, error) {
	if h.processAlive(operation.OldPID) {
		process, err := h.inspectProcess(operation.OldPID)
		if err != nil && !errors.Is(err, procutil.ErrProcessIdentityGone) {
			return false, nil
		}
		if err == nil && !process.Zombie &&
			(process.StartedAt.IsZero() || procutil.MatchesObservedStartTime(process.StartedAt, operation.OldStartedAt)) {
			return false, nil
		}
	}
	lock, err := h.acquireLock(h.cfg.HomePaths.DaemonLock, os.Getpid())
	switch {
	case err == nil:
		released, cleanupErr := h.removeOldDiscovery(ctx, operation)
		if releaseErr := lock.Release(); releaseErr != nil {
			return false, errors.Join(
				cleanupErr,
				fmt.Errorf("daemon: release lock probe %q: %w", h.cfg.HomePaths.DaemonLock, releaseErr),
			)
		}
		return released, cleanupErr
	case errors.Is(err, ErrAlreadyRunning):
		return false, nil
	default:
		return false, fmt.Errorf("daemon: probe daemon lock %q: %w", h.cfg.HomePaths.DaemonLock, err)
	}
}

// The singleton lock protects both checks and removal from a concurrent replacement.
func (h *relaunchHelper) removeOldDiscovery(ctx context.Context, operation RestartOperation) (bool, error) {
	path := h.cfg.HomePaths.DaemonInfo
	info, err := h.readInfo(path)
	switch {
	case err == nil:
		if operation.hasFreshDaemonInfo(info) || (info.Socket != "" && info.Socket != operation.OldSocketPath) {
			return false, nil
		}
	case !errors.Is(err, os.ErrNotExist):
		return false, err
	}
	socket, err := os.Lstat(operation.OldSocketPath)
	if canceled := ctx.Err(); canceled != nil {
		return false, fmt.Errorf("daemon: cancel stale discovery cleanup: %w", canceled)
	}
	if err == nil {
		if socket.Mode()&os.ModeSocket == 0 {
			return false, nil
		}
		if err := removeStaleSocket(operation.OldSocketPath); err != nil {
			return false, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("daemon: inspect old socket %q: %w", operation.OldSocketPath, err)
	}
	if err := RemoveInfo(path); err != nil {
		return false, err
	}
	return true, nil
}

// waitForReady observes the replacement until readiness, process exit, or observer cancellation.
// ReadyTimeout is a diagnostic window, not a migration deadline or progress watchdog.
func (h *relaunchHelper) waitForReady(
	ctx context.Context,
	store *restartStore,
	operationID string,
	process restartProcess,
) error {
	if ctx == nil {
		return errors.New("daemon: restart readiness context is required")
	}
	readinessWindow := time.NewTimer(h.cfg.ReadyTimeout)
	defer readinessWindow.Stop()

	processErrCh := make(chan error, 1)
	go func() {
		processErrCh <- process.Wait()
	}()

	ticker := time.NewTicker(h.cfg.PollInterval)
	defer ticker.Stop()

	for {
		select {
		case err := <-processErrCh:
			if err != nil {
				return h.fail(
					store,
					operationID,
					fmt.Errorf("%w: %w", errReplacementDaemonExitedBeforeReady, err),
				)
			}
			return h.fail(
				store,
				operationID,
				errReplacementDaemonExitedBeforeReady,
			)
		case <-ctx.Done():
			return h.handleReadyWaitDone(ctx, store, operationID, processErrCh)
		case <-readinessWindow.C:
			if err := h.handleReadyWaitDone(ctx, store, operationID, processErrCh); err != nil {
				return err
			}
			slog.InfoContext(
				ctx,
				"daemon: replacement is still starting; continuing readiness observation",
				"operation_id",
				operationID,
				"pid",
				process.PID(),
			)
			readinessWindow.Reset(h.cfg.ReadyTimeout)
		case <-ticker.C:
			operation, err := store.Get(operationID)
			if err != nil {
				return h.fail(
					store,
					operationID,
					fmt.Errorf("daemon: load restart operation %q: %w", operationID, err),
				)
			}
			switch operation.Status {
			case RestartStatusReady:
				return nil
			case RestartStatusFailed:
				return fmt.Errorf("daemon: restart operation failed: %s", operation.FailureReason)
			}
		}
	}
}

// handleReadyWaitDone preserves cancellation and records observed process exits without inferring failure from time.
func (h *relaunchHelper) handleReadyWaitDone(
	ctx context.Context,
	store *restartStore,
	operationID string,
	processErrCh <-chan error,
) error {
	if err := replacementReadinessCanceledError(ctx); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	exited, err := waitForProcessExitAfterReadyTimeout(ctx, processErrCh, h.cfg.ExitDrainWait)
	if exited {
		if err != nil {
			return h.fail(
				store,
				operationID,
				fmt.Errorf("%w: %w", errReplacementDaemonExitedBeforeReady, err),
			)
		}
		return h.fail(store, operationID, errReplacementDaemonExitedBeforeReady)
	}
	if err != nil {
		if cancelErr := replacementReadinessCanceledError(ctx); cancelErr != nil {
			return cancelErr
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return h.fail(
			store,
			operationID,
			fmt.Errorf("daemon: wait for replacement daemon exit after readiness timeout: %w", err),
		)
	}
	return nil
}

func replacementReadinessCanceledError(ctx context.Context) error {
	if ctx == nil || !errors.Is(ctx.Err(), context.Canceled) {
		return nil
	}
	cause := context.Cause(ctx)
	if cause == nil {
		cause = ctx.Err()
	} else if !errors.Is(cause, ctx.Err()) {
		cause = errors.Join(ctx.Err(), cause)
	}
	return fmt.Errorf("daemon: replacement daemon readiness canceled: %w", cause)
}

func waitForProcessExitAfterReadyTimeout(
	ctx context.Context,
	processErrCh <-chan error,
	grace time.Duration,
) (bool, error) {
	select {
	case err := <-processErrCh:
		return true, err
	default:
	}
	if grace <= 0 {
		return false, nil
	}

	timer := time.NewTimer(grace)
	defer timer.Stop()

	select {
	case err := <-processErrCh:
		return true, err
	case <-timer.C:
		return false, nil
	case <-ctx.Done():
		return false, ctx.Err()
	}
}

func (h *relaunchHelper) fail(store *restartStore, operationID string, err error) error {
	if err == nil {
		return nil
	}
	_, transitionErr := store.Transition(operationID, restartTransition{
		status:        RestartStatusFailed,
		failureReason: err.Error(),
	})
	if transitionErr != nil && !errors.Is(transitionErr, errInvalidRestartTransition) {
		return errors.Join(err, transitionErr)
	}
	return err
}
