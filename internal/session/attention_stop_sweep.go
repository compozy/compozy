package session

import (
	"context"
	"errors"
	"time"
)

const stopVerificationBatch = 32

// SweepUnverifiedStops observes exit without sending another signal. The normal
// finalizer owns the stop receipt, pending interactions and lifecycle events.
func (m *Manager) SweepUnverifiedStops(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var errs []error
	for id, active := range m.unverifiedStops() {
		if ctx.Err() != nil {
			break
		}
		var err error
		if active != nil {
			err = m.verifyResidentStop(ctx, active)
		} else {
			err = m.verifyRecoveredStop(ctx, id)
		}
		if err != nil && !errors.Is(err, errStopDeclined) && !errors.Is(err, ErrSessionNotFound) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Completed attempts survive in stopRuns. Boot also records a run for a recovered
// process that failed verification. Never join a stop that still owns the process.
func (m *Manager) unverifiedStops() map[string]*Session {
	m.mu.RLock()
	defer m.mu.RUnlock()
	batch := make(map[string]*Session)
	for id, run := range m.stopRuns {
		if !signalClosed(run.done) || run.outcome.Verified || !errors.Is(run.err, ErrStopVerificationFailed) ||
			m.finalizing[id] != nil {
			continue
		}
		if m.sessions[id] != run.session {
			continue
		}
		batch[id] = run.session
		if len(batch) == stopVerificationBatch {
			break
		}
	}
	return batch
}

func (m *Manager) verifyResidentStop(ctx context.Context, s *Session) error {
	s.mu.RLock()
	eligible := s.State == StateStopping && s.stopVerificationFailed && s.replacedBySessionID == ""
	s.mu.RUnlock()
	if !eligible {
		return nil
	}
	proc := s.processHandle()
	if proc == nil {
		proc = s.releasedProcessForStop()
	}
	if proc != nil {
		verified, err := m.verifyStopPhase(ctx, proc)
		if err != nil || !verified {
			return err
		}
	} else {
		meta := s.Meta()
		if !inactiveProcessExitVerified(&meta) {
			return nil
		}
	}
	run, owned := m.claimSessionStopRun(s.ID)
	if !owned {
		return nil
	}
	if run.session == nil {
		m.failRecoveredStopPreparation(run, errStopDeclined)
		return nil
	}
	if run.session != s {
		m.failStopPreparation(run, errStopDeclined)
		return nil
	}
	run.guard = &stopGuard{check: func(_ context.Context, info *Info) error {
		current := s.processHandle()
		if current == nil {
			current = s.releasedProcessForStop()
		}
		if current != proc || info.State != StateStopping || !info.StopVerificationFailed {
			return errStopDeclined
		}
		return nil
	}}
	m.prepareReplacementStopSettlement(ctx, run)
	_, err := waitSessionStopRun(ctx, run)
	return err
}

func (m *Manager) verifyRecoveredStop(ctx context.Context, id string) error {
	meta, err := m.readSessionMetaReadOnly(ctx, id)
	if err != nil || meta.State != string(StateStopping) || !meta.StopVerificationFailed {
		return err
	}
	// Check the launcher and its process group before entering recovery. The
	// guarded settlement declines if the session restarted during verification.
	classified, changed := ClassifyInactiveMetaForRecovery(ctx, m.now(), m.homePaths.HomeDir, &meta)
	if !changed || classified.State != string(StateStopped) {
		return nil
	}
	guard := &stopGuard{tryRecoveredConversation: true, check: func(_ context.Context, info *Info) error {
		if info.State != StateStopped || info.RuntimeGeneration != meta.RuntimeGeneration {
			return errStopDeclined
		}
		return nil
	}}
	previous := m.finalizedStopRun(id)
	committed, err := m.guardedStopWithCauseReceipt(
		WithDaemonStopActor(ctx),
		id,
		CauseProcessExited,
		meta.StopDetail,
		guard,
		nil,
	)
	// A failed preparation removes the attempted run. Keep the unverified
	// receipt for the next pass unless another caller already owns the session.
	if !committed && previous != nil && errors.Is(previous.err, ErrStopVerificationFailed) {
		m.mu.Lock()
		if m.stopRuns[id] == nil && m.sessions[id] == nil && m.finalizing[id] == nil {
			m.stopRuns[id] = previous
		}
		m.mu.Unlock()
		if errors.Is(err, ErrPromptInProgress) {
			return nil
		}
	}
	return err
}
