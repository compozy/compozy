package session

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/store"
)

// RecoverPendingStops settles pending stops and records unverified exits before boot admits work.
// One session that cannot settle does not stop the pass: the returned RecoveryError names each of them,
// and Resume, Delete and Clear still refuse such a session. Every other error ends the pass.
func (m *Manager) RecoverPendingStops(ctx context.Context) error {
	reconciledIDs, failures, err := m.reconcileInactiveSessions(ctx)
	if err != nil {
		return err
	}
	if err := m.SweepReplacementStops(ctx, m.now()); err != nil {
		return err
	}
	candidateIDs, err := m.pendingStopRecoveryCandidateIDs(ctx, reconciledIDs)
	if err != nil {
		return err
	}
	candidateIDs = slices.DeleteFunc(candidateIDs, func(id string) bool {
		return slices.ContainsFunc(failures, func(failure RecoveryFailure) bool { return failure.SessionID == id })
	})
	if len(candidateIDs) == 0 {
		return recoveryError(failures)
	}
	candidates, unreadable, err := m.pendingStopCandidates(ctx, candidateIDs)
	if err != nil {
		return err
	}
	failures = append(failures, unreadable...)
	for _, info := range candidates {
		if err := m.recoverPendingSessionStop(ctx, info); err != nil {
			err = fmt.Errorf("session: recover pending stop for %s: %w", info.ID, err)
			if ctx.Err() != nil {
				return err
			}
			failures = append(failures, NewRecoveryFailure(info.ID, info.WorkspaceID, err))
		}
	}
	return recoveryError(failures)
}

// pendingStopCandidates reads the inactive sessions whose stop is not settled. It skips a session that
// another one replaced, because the replacement owns that stop.
func (m *Manager) pendingStopCandidates(ctx context.Context, ids []string) ([]*Info, []RecoveryFailure, error) {
	replacements, err := m.sessionReplacements(ctx)
	if err != nil {
		return nil, nil, err
	}
	var failures []RecoveryFailure
	candidates := make([]*Info, 0, len(ids))
	for _, id := range ids {
		if currentReplacementFromEdges(replacements, id) != "" {
			continue
		}
		if _, active := m.Get(id); active {
			continue
		}
		info, err := m.StoredStatus(ctx, id)
		if err != nil {
			switch {
			case errors.Is(err, ErrSessionNotFound):
			case ctx.Err() != nil:
				return nil, nil, err
			case errors.Is(err, ErrRecoveryPersistence):
				failures = append(failures, NewRecoveryFailure(id, "", err))
			default:
				m.logger.Warn("session: skip unreadable pending stop metadata", "session_id", id, "error", err)
			}
			continue
		}
		candidates = append(candidates, info)
	}
	candidates, err = m.projectSessionMoves(ctx, candidates, true)
	if err != nil {
		return nil, nil, err
	}
	return sortSessionInfos(candidates), failures, nil
}

func (m *Manager) pendingStopRecoveryCandidateIDs(ctx context.Context, reconciledIDs []string) ([]string, error) {
	seen := make(map[string]struct{}, len(reconciledIDs))
	candidates := make([]string, 0, len(reconciledIDs))
	add := func(id string) {
		if id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		candidates = append(candidates, id)
	}
	for _, id := range reconciledIDs {
		add(id)
	}
	for _, id := range m.pendingStopSettlementIDs() {
		add(id)
	}
	if m.sessionCatalog != nil {
		rows, err := m.sessionCatalog.ListSessions(ctx, store.SessionListQuery{
			ReadScope: store.ReadScope{AllProfiles: true},
			State:     string(StateStopping),
			Archive:   store.SessionArchiveInclude,
		})
		if err != nil {
			return nil, fmt.Errorf("session: read stopping catalog for recovery: %w", err)
		}
		for index := range rows {
			add(rows[index].ID)
		}
	}
	slices.Sort(candidates)
	return candidates, nil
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
