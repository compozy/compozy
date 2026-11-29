package session

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/store"
)

// RecoverPendingStops settles verified exits and terminates recovered orphans before boot admits work.
func (m *Manager) RecoverPendingStops(ctx context.Context) error {
	if err := m.reconcileBootStopInventory(ctx); err != nil {
		return err
	}
	infos, err := m.ListAll(ctx)
	if err != nil {
		return err
	}
	for _, info := range infos {
		if !m.hasPendingStopSettlement(info.ID) && info.State != StateStopping {
			continue
		}
		if _, active := m.Get(info.ID); active {
			continue
		}
		if err := m.StopWithCause(ctx, info.ID, bootStopCause(info), info.StopDetail); err != nil {
			if m.hasPendingStopSettlement(info.ID) || ctx.Err() != nil || errors.Is(err, ErrRecoveryPersistence) {
				return fmt.Errorf("session: recover pending stop for %s: %w", info.ID, err)
			}
			outcome, stopErr := m.AwaitStopped(ctx, info.ID)
			if !outcome.Verified && !errors.Is(err, ErrStopVerificationFailed) {
				return errors.Join(err, stopErr)
			}
			m.logger.Warn("session: recovered stop incomplete", "session_id", info.ID, "error", err)
		}
	}
	return nil
}

func bootStopCause(info *Info) StopCause {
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

func (m *Manager) reconcileBootStopInventory(ctx context.Context) error {
	if ctx == nil {
		return errors.New("session: reconciliation context is required")
	}
	if err := m.recoverBootACPOrphans(ctx); err != nil {
		return err
	}
	return m.ReconcileInactiveSessions(ctx)
}

func (m *Manager) recoverBootACPOrphans(ctx context.Context) error {
	if !scansRecoveredACPGroup() {
		return nil
	}
	snapshot, err := procutil.ScanProcesses(ctx)
	if err != nil {
		m.logger.Warn("session: scan for orphaned ACP processes", "error", err)
		return ctx.Err()
	}
	live := make(map[int]bool, len(snapshot.Processes))
	for _, p := range snapshot.Processes {
		live[p.PID] = !p.Zombie
	}
	candidates := make(map[string][]procutil.ScannedProcess)
	for _, p := range snapshot.Processes {
		if !p.Zombie && p.PGID > 1 && !live[p.PGID] && p.SessionID != "" && p.Home == m.homePaths.HomeDir {
			candidates[p.SessionID] = append(candidates[p.SessionID], p)
		}
	}
	for id, members := range candidates {
		if err := m.recoverBootACPOrphan(ctx, id, members); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (m *Manager) recoverBootACPOrphan(ctx context.Context, id string, members []procutil.ScannedProcess) error {
	ctx, unlock, err := m.lockConversationOperation(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()
	if _, active := m.Get(id); active || m.isPending(id) {
		return nil
	}
	meta, err := m.readMetaWithContext(ctx, id)
	if errors.Is(err, ErrSessionNotFound) {
		return nil
	}
	group := recoveredACPGroup{meta: &meta, home: m.homePaths.HomeDir}
	if err == nil && slices.ContainsFunc(members, group.owns) {
		err = m.reapRecoveredOrphans(ctx, &meta)
	}
	if err != nil {
		m.logger.Warn("session: recover orphaned ACP processes", "session_id", id, "error", err)
	}
	return ctx.Err()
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
