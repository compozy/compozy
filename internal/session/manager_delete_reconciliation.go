package session

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	deletedSessionWindowRetryInitialDelay = 250 * time.Millisecond
	deletedSessionWindowRetryMaxDelay     = 5 * time.Second
	// An unavailable partition needs an operator action, so the retries of its tombstone can be rare.
	// Each daemon start also retries every retained tombstone. Work without a tombstone ends with
	// the daemon, so it keeps the frequent retries.
	deletedSessionWindowUnavailableRetryMaxDelay = 30 * time.Minute
)

var errDeletedSessionWindowReconciliationPending = errors.New(
	"session: deleted-session window reconciliation is pending",
)

func (m *Manager) reconcileStagedSessionDeleteWindows(ctx context.Context, staged *stagedSessionDelete) {
	if err := m.reconcileDeletedMemberWindows(context.WithoutCancel(ctx), staged); err != nil {
		m.logger.Warn(
			"session: retained deletion tombstone for window reconciliation retry",
			"session_id", staged.info.ID,
			"workspace_id", staged.info.WorkspaceID,
			"error", err,
		)
	}
}

func (m *Manager) reconcileDeletedMemberWindows(ctx context.Context, staged *stagedSessionDelete) error {
	if m.sessionWindowReconciler == nil || staged.info == nil {
		return nil
	}
	if err := m.reconcileDeletedSessionWindows(
		ctx,
		staged.info.ProfileID,
		staged.info.WorkspaceID,
		staged.info.ID,
	); err != nil {
		staged.windowReconciliationPending = true
		return err
	}
	return nil
}

func (m *Manager) reconcileDeletedSessionWindows(
	ctx context.Context,
	profileID string,
	workspaceID string,
	sessionID string,
) error {
	if m == nil || m.sessionWindowReconciler == nil {
		return nil
	}
	if ctx == nil {
		return errors.New("session: deleted-session window reconciliation context is required")
	}
	attemptCtx, cancel := context.WithTimeout(ctx, defaultLifecycleTimeout)
	defer cancel()
	if err := m.sessionWindowReconciler.ReconcileDeletedSession(
		attemptCtx,
		profileID,
		workspaceID,
		sessionID,
	); err != nil {
		return fmt.Errorf("session: reconcile deleted-session windows for %q: %w", sessionID, err)
	}
	return nil
}

func (m *Manager) scheduleDeletedSessionWindowRetry(committedPath string) {
	if m == nil || m.sessionWindowReconciler == nil || strings.TrimSpace(committedPath) == "" {
		return
	}
	m.scheduleWindowRetry(committedPath, deletedSessionWindowUnavailableRetryMaxDelay, func(ctx context.Context) error {
		return m.retryCommittedSessionDeleteTombstone(ctx, committedPath)
	})
}

// scheduleWindowRetry repeats retry until it succeeds. The delay grows to unavailableCeiling while only
// unavailable partitions remain, and to deletedSessionWindowRetryMaxDelay for every other failure.
func (m *Manager) scheduleWindowRetry(
	target string, unavailableCeiling time.Duration, retry func(context.Context) error,
) {
	base := m.windowReconciliationCtx
	if base == nil {
		base = m.lifecycleCtx
	}
	if base == nil {
		base = context.Background()
	}
	m.windowReconciliationMu.Lock()
	if m.windowReconciliationClosed {
		m.windowReconciliationMu.Unlock()
		return
	}
	m.windowReconciliationWG.Add(1)
	m.windowReconciliationMu.Unlock()
	go func() {
		defer m.windowReconciliationWG.Done()
		delay := deletedSessionWindowRetryInitialDelay
		lastFailure := ""
		for {
			if !waitForDeletedSessionWindowRetry(base, delay) {
				return
			}
			err := retry(base)
			if err == nil {
				return
			}
			if (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) && base.Err() != nil {
				return
			}
			ceiling := deletedSessionWindowRetryMaxDelay
			if onlyWindowPartitionsUnavailable(err) {
				ceiling = unavailableCeiling
			}
			delay = min(delay*2, ceiling)
			if failure := err.Error(); failure != lastFailure {
				lastFailure = failure
				logger := m.logger
				if logger == nil {
					logger = slog.Default()
				}
				logger.Warn(
					"session: deleted-session window reconciliation retry failed",
					"target", target,
					"error", err,
				)
			}
		}
	}()
}

// deleteCleanupCloseError marks a close failure, which can recover without an operator action.
type deleteCleanupCloseError struct{ err error }

func (e *deleteCleanupCloseError) Error() string { return e.err.Error() }

func (e *deleteCleanupCloseError) Unwrap() error { return e.err }

// joinDeleteCleanupFailure adds a close failure to the result of a cleanup and keeps both causes.
func joinDeleteCleanupFailure(err, closeErr error) error {
	if closeErr == nil {
		return err
	}
	return errors.Join(err, &deleteCleanupCloseError{err: closeErr})
}

// onlyWindowPartitionsUnavailable reports a failure that waits for an operator action. A close
// failure in the same attempt keeps the frequent retries.
func onlyWindowPartitionsUnavailable(err error) bool {
	_, closeFailed := errors.AsType[*deleteCleanupCloseError](err)
	return !closeFailed && errors.Is(err, ErrWindowPartitionsUnavailable)
}

func deletedSessionWindowRetryPath(entry stagedSessionDelete) string {
	if _, err := os.Stat(entry.committedPath); err == nil {
		return entry.committedPath
	} else if !errors.Is(err, os.ErrNotExist) {
		return entry.committedPath
	}
	if _, err := os.Stat(entry.stagedPath); err == nil {
		return entry.stagedPath
	} else if !errors.Is(err, os.ErrNotExist) {
		return entry.stagedPath
	}
	return entry.committedPath
}

func (m *Manager) stopDeletedSessionWindowReconciliation() {
	if m == nil {
		return
	}
	m.windowReconciliationMu.Lock()
	m.windowReconciliationClosed = true
	if m.windowReconciliationCancel != nil {
		m.windowReconciliationCancel()
	}
	m.windowReconciliationMu.Unlock()
}

func (m *Manager) waitForDeletedSessionWindowReconciliation() {
	if m == nil {
		return
	}
	m.windowReconciliationWG.Wait()
}

func (m *Manager) retryCommittedSessionDeleteTombstone(ctx context.Context, path string) error {
	if ctx == nil {
		return errors.New("session: deleted-session window retry context is required")
	}
	name := filepath.Base(path)
	attemptCtx, cancel := context.WithTimeout(ctx, defaultLifecycleTimeout)
	defer cancel()
	err := m.cleanupSessionDeleteTombstoneWithContext(attemptCtx, path, name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func waitForDeletedSessionWindowRetry(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer func() {
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
	}()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
