package session

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/store"
)

// RecoverPendingStops settles pending stops and records unverified exits before boot admits work.
func (m *Manager) RecoverPendingStops(ctx context.Context) error {
	if err := m.ReconcileInactiveSessions(ctx); err != nil {
		return err
	}
	if err := m.SweepReplacementStops(ctx, m.now()); err != nil {
		return err
	}
	infos, err := m.ListAll(ctx)
	if err != nil {
		return err
	}
	for _, info := range infos {
		if info.ReplacedBySessionID != "" {
			continue
		}
		if err := m.recoverPendingSessionStop(ctx, info); err != nil {
			return fmt.Errorf("session: recover pending stop for %s: %w", info.ID, err)
		}
	}
	return nil
}

func (m *Manager) recoverPendingSessionStop(ctx context.Context, info *Info) error {
	if !m.hasPendingStopSettlement(info.ID) && info.State != StateStopping {
		return nil
	}
	if _, active := m.Get(info.ID); active {
		return nil
	}
	// A row without either file has no stop left to settle. It is either an
	// orphaned catalog row or already gone; the boot sweep owns its cleanup.
	if m.sessionDirectoryMissing(info.ID) {
		m.logger.Warn("session: skipping pending stop for missing session directory",
			"session_id", info.ID)
		return nil
	}
	cause := recoveredStopCause(info)
	if err := m.StopWithCause(WithDaemonStopActor(ctx), info.ID, cause, info.StopDetail); err != nil {
		// Confirmed corruption is diagnosed and isolated. The session keeps its
		// residual history, and the daemon must still boot.
		if errors.Is(err, store.ErrSQLiteCorrupt) {
			m.logger.Warn("session: session database corrupt during stop recovery; boot continues",
				"session_id", info.ID, "error", err)
			return nil
		}
		if pendingErr := m.classifyRecoveredStopError(ctx, info.ID, err); pendingErr != nil {
			return pendingErr
		}
		m.logger.Warn("session: recovered stop incomplete", "session_id", info.ID, "error", err)
	}
	return nil
}

// recoveredStopCause maps a persisted stop classification to the recovery stop cause.
func recoveredStopCause(info *Info) StopCause {
	switch info.StopReason {
	case store.StopShutdown:
		return CauseShutdown
	case store.StopUserCanceled, store.StopMaxIterations, store.StopLoopDetected, store.StopBudgetExceeded:
		return CauseUserRequested
	case store.StopError:
		if info.StopDetail == resumeStopDetailStartIncomplete {
			return CauseFailed
		}
	}
	return CauseProcessExited
}

// RecoverStaleInputDispatches settles busy-input leases a previous daemon
// process left in dispatching so they stop holding queue capacity. Boot calls
// it before any session can claim new input.
func (m *Manager) RecoverStaleInputDispatches(ctx context.Context) (int, error) {
	if m == nil || m.inputQueue == nil {
		return 0, nil
	}
	failed, err := m.inputQueue.FailStaleDispatches(ctx)
	if failed > 0 {
		m.logger.Warn("session: failed stale dispatching inputs after restart", "count", failed)
	}
	if err != nil {
		return failed, fmt.Errorf("session: recover stale input dispatches: %w", err)
	}
	return failed, m.publishIndeterminateReportNotes(ctx)
}

func (m *Manager) classifyRecoveredStopError(ctx context.Context, id string, err error) error {
	if m.hasPendingStopSettlement(id) || ctx.Err() != nil || errors.Is(err, ErrRecoveryPersistence) {
		return err
	}
	if errors.Is(err, ErrStopVerificationFailed) {
		// The stop path already persisted a stopping session for later verification.
		return nil
	}
	outcome, stopErr := m.AwaitStopped(ctx, id)
	if outcome.Verified {
		return nil
	}
	return errors.Join(err, stopErr)
}
