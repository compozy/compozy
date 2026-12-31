package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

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
	cause := CauseProcessExited
	if info.StopReason == store.StopShutdown {
		cause = CauseShutdown
	}
	if info.StopReason == store.StopUserCanceled || info.StopReason == store.StopMaxIterations ||
		info.StopReason == store.StopLoopDetected || info.StopReason == store.StopBudgetExceeded {
		cause = CauseUserRequested
	}
	if info.StopReason == store.StopError && info.StopDetail == resumeStopDetailStartIncomplete {
		cause = CauseFailed
	}
	if err := m.StopWithCause(WithDaemonStopActor(ctx), info.ID, cause, info.StopDetail); err != nil {
		if pendingErr := m.classifyRecoveredStopError(ctx, info.ID, err); pendingErr != nil {
			return pendingErr
		}
		m.logger.Warn("session: recovered stop incomplete", "session_id", info.ID, "error", err)
	}
	return nil
}

// RecoverStaleInputDispatches settles busy-input leases a previous daemon
// process left in dispatching so they stop holding queue capacity. Boot calls
// it before any session can claim new input.
func (m *Manager) RecoverStaleInputDispatches(ctx context.Context) (int, error) {
	if m == nil || m.inputQueue == nil {
		return 0, nil
	}
	staleQuotaReplays := m.classifyStaleDispatchingQuotaWaits(ctx)
	failed, err := m.inputQueue.FailStaleDispatches(ctx)
	if failed > 0 {
		m.logger.Warn("session: failed stale dispatching inputs after restart", "count", failed)
	}
	m.recordStaleQuotaReplayNotSentMarkers(ctx, staleQuotaReplays, err != nil)
	if err != nil {
		return failed, fmt.Errorf("session: recover stale input dispatches: %w", err)
	}
	return failed, m.publishIndeterminateReportNotes(ctx)
}

// classifyStaleDispatchingQuotaWaits returns provably unsent dispatching quota wait rows
// (both replay and continue) back to queued before FailStaleDispatches runs, preserving
// their wait metadata, attempt count, and queue order. Ambiguous claims or unreadable
// evidence stay dispatching so FailStaleDispatches fails them without blind replay.
func (m *Manager) classifyStaleDispatchingQuotaWaits(ctx context.Context) []store.SessionInputQueueEntry {
	waits, err := m.inputQueue.AllPendingQuotaWaits(ctx)
	if err != nil {
		m.logger.WarnContext(ctx, "session: list pending quota waits before stale dispatch recovery failed",
			"error", err)
		return nil
	}
	var ambiguousReplays []store.SessionInputQueueEntry
	for i := range waits {
		entry := &waits[i]
		if entry.Status != store.SessionInputQueueStatusDispatching || entry.QuotaWait == nil {
			continue
		}
		unsent, reason := m.quotaWaitClaimProvablyUnsent(ctx, entry)
		if unsent {
			releaseErr := m.inputQueue.Release(ctx, entry.SessionID, entry.ID)
			if releaseErr == nil {
				m.logger.InfoContext(ctx, "session: restored provably unsent quota wait dispatch to queue",
					"session_id", entry.SessionID,
					"entry_id", entry.ID,
					"turn_id", entry.TurnID,
					quotaEvidenceModeKey, entry.QuotaWait.Mode,
					quotaEvidenceAttemptKey, entry.QuotaWait.Attempt,
				)
				continue
			}
			m.logger.WarnContext(ctx, "session: restore provably unsent quota wait dispatch failed",
				"session_id", entry.SessionID,
				"entry_id", entry.ID,
				"turn_id", entry.TurnID,
				"error", releaseErr,
			)
		} else {
			m.logger.WarnContext(ctx, "session: stale quota wait dispatch is ambiguous; failing without replay",
				"session_id", entry.SessionID,
				"entry_id", entry.ID,
				"turn_id", entry.TurnID,
				quotaEvidenceModeKey, entry.QuotaWait.Mode,
				"reason", reason,
			)
		}
		if quotaWaitEntryHoldsOperatorMessage(entry) {
			ambiguousReplays = append(ambiguousReplays, *entry)
		}
	}
	return ambiguousReplays
}

// quotaWaitClaimProvablyUnsent proves a dispatching quota wait row never reached driver.Prompt.
// prepareReservedPromptInput writes meta.RestartBoundary.TurnID durably before startHostedPromptRun
// calls driver.Prompt, so a claimed row carrying its own target turn_id with neither a matching
// RestartBoundary nor any persisted event for that turn_id provably did not reach the provider.
func (m *Manager) quotaWaitClaimProvablyUnsent(
	ctx context.Context,
	entry *store.SessionInputQueueEntry,
) (bool, string) {
	if entry == nil || entry.QuotaWait == nil {
		return false, "missing_quota_wait"
	}
	turnID := strings.TrimSpace(entry.TurnID)
	if turnID == "" {
		return false, "missing_turn_id"
	}
	if turnID == strings.TrimSpace(entry.QuotaWait.SourceTurnID) ||
		turnID == strings.TrimSpace(entry.QuotaWait.UserTurnID) {
		return false, "turn_id_matches_source"
	}
	meta, err := m.readMetaWithContext(ctx, entry.SessionID)
	if err != nil {
		return false, "meta_read_error"
	}
	if meta.RestartBoundary != nil && strings.TrimSpace(meta.RestartBoundary.TurnID) == turnID {
		return false, "restart_boundary_recorded"
	}
	evs, err := m.Events(ctx, entry.SessionID, store.EventQuery{TurnID: turnID, Limit: 1})
	if err != nil {
		return false, "events_read_error"
	}
	if len(evs) > 0 {
		return false, "turn_event_recorded"
	}
	return true, ""
}

func (m *Manager) recordStaleQuotaReplayNotSentMarkers(
	ctx context.Context,
	entries []store.SessionInputQueueEntry,
	partialFailure bool,
) {
	if len(entries) == 0 {
		return
	}
	var stillDispatching map[string]bool
	if partialFailure {
		if remaining, err := m.inputQueue.AllPendingQuotaWaits(ctx); err == nil {
			stillDispatching = make(map[string]bool, len(remaining))
			for i := range remaining {
				if remaining[i].Status == store.SessionInputQueueStatusDispatching {
					stillDispatching[remaining[i].ID] = true
				}
			}
		}
	}
	for i := range entries {
		entry := &entries[i]
		if stillDispatching[entry.ID] {
			continue
		}
		m.emitQuotaReplayNotSentMarker(ctx, nil, entry.SessionID, entry)
		m.logCanceledQuotaWait(ctx, nil, entry, "stale_dispatch_failed")
	}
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
