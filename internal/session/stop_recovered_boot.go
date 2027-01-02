package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

const (
	staleDispatchRetryAttempts = 3
	staleDispatchRetryDelay    = 25 * time.Millisecond
)

type staleDispatchVerdict uint8

const (
	staleDispatchAmbiguous staleDispatchVerdict = iota
	staleDispatchUnsent
	staleDispatchUnreadable
)

type staleDispatchClassification struct {
	ambiguousReplays []store.SessionInputQueueEntry
	skipIDs          []string
	rowErrs          []error
}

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
	classified, err := m.classifyStaleDispatches(ctx)
	if err != nil {
		return 0, err
	}
	failed, failErr := m.inputQueue.FailStaleDispatches(ctx, classified.skipIDs...)
	if failed > 0 {
		m.logger.Warn("session: failed stale dispatching inputs after restart", "count", failed)
	}
	m.recordStaleQuotaReplayNotSentMarkers(ctx, classified.ambiguousReplays, failErr != nil)
	var errs []error
	errs = append(errs, classified.rowErrs...)
	if failErr != nil {
		errs = append(errs, fmt.Errorf("session: recover stale input dispatches: %w", failErr))
	} else if notesErr := m.publishIndeterminateReportNotes(ctx); notesErr != nil {
		errs = append(errs, notesErr)
	}
	return failed, errors.Join(errs...)
}

func retryStaleDispatchOp[T any](ctx context.Context, op func() (T, error)) (T, error) {
	var zero T
	var lastErr error
	for attempt := range staleDispatchRetryAttempts {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return zero, ctxErr
		}
		value, err := op()
		if err == nil {
			return value, nil
		}
		lastErr = err
		if attempt+1 == staleDispatchRetryAttempts {
			break
		}
		timer := time.NewTimer(staleDispatchRetryDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return zero, errors.Join(lastErr, ctx.Err())
		case <-timer.C:
		}
	}
	return zero, lastErr
}

// Recover only claims whose own turn identifies all possible delivery evidence.
// Leave unreadable claims in dispatching. FailStaleDispatches settles the rest.
func (m *Manager) classifyStaleDispatches(ctx context.Context) (staleDispatchClassification, error) {
	claims, err := retryStaleDispatchOp(ctx, func() ([]store.SessionInputQueueEntry, error) {
		return m.inputQueue.RecoveryCandidates(ctx)
	})
	if err != nil {
		return staleDispatchClassification{}, fmt.Errorf("session: list stale input dispatches: %w", err)
	}
	var result staleDispatchClassification
	for i := range claims {
		entry := &claims[i]
		if entry.QuotaWait != nil || hasIndependentInputTurn(entry) {
			m.settleStaleDispatch(ctx, entry, &result)
		}
	}
	return result, nil
}

// A batch follower can reach the provider under the head's turn ID. Other synthetic
// inputs, commands and skills can have effects before the input event exists.
func hasIndependentInputTurn(entry *store.SessionInputQueueEntry) bool {
	if batchableQueuedInput(entry) || entry.Mode != store.SessionInputQueueModeQueue ||
		entry.Delivery != store.SessionInputDeliveryAfterTurn || len(entry.SkillInvocations) != 0 ||
		entry.RestoredTurnID != "" || strings.HasPrefix(entry.MessageID, "interruption:") {
		return false
	}
	switch entry.OwnerKind {
	case "":
		if entry.SyntheticPrompt != nil || entry.OriginClass != store.SessionInputOriginClassHuman ||
			!entry.HumanIngress || entry.AppIngress {
			return false
		}
		origin, err := decodePromptOrigin(entry.Origin)
		return err == nil && (origin == nil || origin.Kind == acp.PromptOriginKindOperator)
	case store.SessionInputOwnerSynthetic:
		prompt := entry.SyntheticPrompt
		if prompt == nil || (prompt.Delivery != "" && prompt.Delivery != store.SessionInputDeliveryAfterTurn) {
			return false
		}
		meta, err := syntheticPromptMeta(prompt)
		return err == nil && meta != nil && meta.Kind == acp.PromptSyntheticKindMonitor
	default:
		return false
	}
}

func (m *Manager) settleStaleDispatch(
	ctx context.Context,
	entry *store.SessionInputQueueEntry,
	result *staleDispatchClassification,
) {
	logger := m.logger.With("session_id", entry.SessionID, "entry_id", entry.ID, "turn_id", entry.TurnID)
	if wait := entry.QuotaWait; wait != nil {
		logger = logger.With(quotaEvidenceModeKey, wait.Mode, quotaEvidenceAttemptKey, wait.Attempt)
	}
	verdict, reason, readErr := m.classifyStaleClaim(ctx, entry)
	switch verdict {
	case staleDispatchUnsent:
		_, releaseErr := retryStaleDispatchOp(ctx, func() (struct{}, error) {
			return struct{}{}, m.inputQueue.Release(ctx, entry.SessionID, entry.ID)
		})
		if releaseErr == nil {
			logger.InfoContext(ctx, "session: restored unsent input to the queue")
			return
		}
		logger.WarnContext(ctx, "session: could not restore unsent input", "error", releaseErr)
		result.skipIDs = append(result.skipIDs, entry.ID)
		result.rowErrs = append(result.rowErrs, fmt.Errorf(
			"session: restore stale input dispatch %s: %w", entry.ID, releaseErr,
		))
	case staleDispatchUnreadable:
		logger.WarnContext(ctx, "session: cannot read input dispatch evidence", "reason", reason, "error", readErr)
		result.skipIDs = append(result.skipIDs, entry.ID)
		result.rowErrs = append(result.rowErrs, fmt.Errorf(
			"session: classify stale input dispatch %s (%s): %w", entry.ID, reason, readErr,
		))
	default:
		logger.WarnContext(ctx, "session: ambiguous input dispatch failed without replay", "reason", reason)
		if quotaWaitEntryHoldsOperatorMessage(entry) {
			result.ambiguousReplays = append(result.ambiguousReplays, *entry)
		}
	}
}

// classifyStaleClaim determines whether a claimed input provably never
// reached driver.Prompt, has ambiguous send evidence, or could not be read after retries.
// prepareReservedPromptInput writes meta.RestartBoundary.TurnID durably before startHostedPromptRun
// calls driver.Prompt, so a claimed row carrying its own target turn_id with neither a matching
// RestartBoundary nor any persisted event for that turn_id provably did not reach the provider.
func (m *Manager) classifyStaleClaim(
	ctx context.Context,
	entry *store.SessionInputQueueEntry,
) (staleDispatchVerdict, string, error) {
	turnID := strings.TrimSpace(entry.TurnID)
	if turnID == "" {
		return staleDispatchAmbiguous, "missing_turn_id", nil
	}
	if wait := entry.QuotaWait; wait != nil &&
		(turnID == strings.TrimSpace(wait.SourceTurnID) || turnID == strings.TrimSpace(wait.UserTurnID)) {
		return staleDispatchAmbiguous, "turn_id_matches_source", nil
	}
	meta, err := retryStaleDispatchOp(ctx, func() (store.SessionMeta, error) {
		return m.readMetaWithContext(ctx, entry.SessionID)
	})
	if err != nil {
		return staleDispatchUnreadable, "meta_read_error", err
	}
	if meta.RestartBoundary != nil && strings.TrimSpace(meta.RestartBoundary.TurnID) == turnID {
		return staleDispatchAmbiguous, "restart_boundary_recorded", nil
	}
	evs, err := retryStaleDispatchOp(ctx, func() ([]store.SessionEvent, error) {
		return m.Events(ctx, entry.SessionID, store.EventQuery{TurnID: turnID, Limit: 1})
	})
	if err != nil {
		return staleDispatchUnreadable, "events_read_error", err
	}
	if len(evs) > 0 {
		return staleDispatchAmbiguous, "turn_event_recorded", nil
	}
	return staleDispatchUnsent, "", nil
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
