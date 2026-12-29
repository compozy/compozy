package session

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
)

// errStartupCanceledByStop marks the cancellation cause of a launch a stop request
// interrupted. It is the requested stop, not a runtime failure of the session.
var errStartupCanceledByStop = errors.New("session: startup canceled")

var errStopNeedsStartGate = errors.New("session: stop requires the current startup gate")

func (m *Manager) stopStartingSession(ctx context.Context, id string, cause StopCause, detail string) (bool, error) {
	session, run, handled, err := m.prepareStartingSessionStop(ctx, id, cause, detail, nil)
	if !handled || err != nil {
		return handled, err
	}
	return true, m.finishStartingSessionStop(ctx, session, run)
}

// finishStartingSessionStop bounds the caller wait while preserving the startup cleanup owner.
func (m *Manager) finishStartingSessionStop(ctx context.Context, session *Session, run *sessionStartRun) error {
	if run == nil {
		return m.finalizeStopped(ctx, session, nil)
	}
	started := m.now()
	waitCtx, cancel := context.WithTimeout(ctx, m.stopConfig.CooperativeGrace+stopForcedGrace+stopKillGrace)
	defer cancel()
	err := waitForSessionStartRun(waitCtx, run)
	if signalClosed(run.done) {
		return err
	}
	outcome := StopOutcome{FinalState: StateStopping, Phase: StopPhaseCooperative, Elapsed: m.now().Sub(started)}
	outcome.Cause, _ = session.stopCauseDetail()
	diagnosticCtx, cancelDiagnostic := m.lifecycleCleanupContext()
	defer cancelDiagnostic()
	var observationErr error
	if !session.hasVerifiedStopProcess(session.processHandle()) {
		observationErr = recordStartStopObservation(&run.stopVerificationRecorded, func() error {
			return m.recordSessionStopVerificationFailure(diagnosticCtx, session, outcome)
		})
	}
	return errors.Join(ErrStopVerificationFailed, err, observationErr)
}

func (m *Manager) prepareStartingSessionStop(
	ctx context.Context,
	id string,
	cause StopCause,
	detail string,
	stopRun *sessionStopRun,
) (*Session, *sessionStartRun, bool, error) {
	session, run := m.startingStopTarget(id)
	if session == nil {
		return nil, nil, false, nil
	}
	var releaseCommit func()
	releaseLaunchCommit := func() {
		if releaseCommit == nil {
			return
		}
		releaseCommit()
		releaseCommit = nil
	}
	defer releaseLaunchCommit()
	if run != nil {
		if err := waitForSessionStartRecorder(ctx, run); err != nil {
			return session, run, true, fmt.Errorf("session: wait for starting recorder for %q: %w", id, err)
		}
		var err error
		releaseCommit, err = acquireSessionStartLaunchCommit(ctx, run)
		if err != nil {
			return session, run, true, fmt.Errorf("session: acquire starting launch commit for %q: %w", id, err)
		}
		eligible, targetErr := m.revalidateStartingStopTarget(id, session, run)
		if targetErr != nil {
			return session, run, true, targetErr
		}
		if !eligible {
			return nil, nil, false, nil
		}
		if session.Info().State == StateStopped {
			if stopRun != nil && stopRun.guard != nil {
				return session, run, true, errStopDeclinedEnded
			}
			run.stopJoined.Store(true)
			return session, run, true, nil
		}
		if err := m.prepareStopHooks(ctx, session, stopRun, true); err != nil {
			return session, run, true, err
		}
	}

	writeMeta, _, err := m.commitStopIntent(ctx, session, cause, detail, stopRun)
	if err != nil {
		releaseLaunchCommit()
		return session, run, true, fmt.Errorf("session: prepare starting stop for %q: %w", id, err)
	}
	if run != nil {
		run.markStopRequested()
	}
	// The launch settles termination itself once canceled, so effects go first.
	stopRun.notifyCommitted()
	if writeMeta {
		// Bind any prepared creation identity before the catalog leaves Starting.
		// A canceled launch may have written metadata without committing the catalog.
		if err := m.persistSessionLifecycleState(ctx, session, true); err != nil {
			persistErr := fmt.Errorf("session: persist starting stop for %q: %w", id, err)
			if run != nil {
				run.cancel(persistErr)
			}
			releaseLaunchCommit()
			return session, run, true, persistErr
		}
	}
	if stopRun != nil {
		m.onStopCommitted(ctx, session, stopRun)
	}
	if run == nil {
		return session, nil, true, nil
	}
	cancelCause := fmt.Errorf("%w for %q", errStartupCanceledByStop, strings.TrimSpace(id))
	if trimmed := strings.TrimSpace(detail); trimmed != "" {
		cancelCause = fmt.Errorf("%w for %q: %s", errStartupCanceledByStop, strings.TrimSpace(id), trimmed)
	}
	run.cancel(cancelCause)
	releaseLaunchCommit()
	return session, run, true, nil
}

// revalidateStartingStopTarget fences deletion and activation changes while Stop waited on the gate.
func (m *Manager) revalidateStartingStopTarget(id string, session *Session, run *sessionStartRun) (bool, error) {
	if current, ok := m.Get(id); !ok || current != session {
		return false, ErrSessionNotFound
	}
	current, currentRun := m.startingStopTarget(id)
	return current == session && currentRun == run, nil
}

func (m *Manager) startingStopTarget(id string) (*Session, *sessionStartRun) {
	session, ok := m.Get(id)
	if !ok || session == nil {
		return nil, nil
	}
	state := session.Info().State
	run := m.sessionStartRun(id)
	if run != nil && run.activationCommitted.Load() {
		return nil, nil
	}
	if state != StateStarting && state != StateStopping &&
		(run == nil || (state != StateActive && state != StateStopped)) {
		return nil, nil
	}
	if run == nil && session.processHandle() != nil {
		return nil, nil
	}
	return session, run
}

// shutdownSessionStarts cancels uncommitted starts and stops activation that wins the launch gate.
func (m *Manager) shutdownSessionStarts(ctx context.Context) error {
	if ctx == nil {
		return errors.New("session: shutdown starts context is required")
	}
	m.startLifecycle.mu.Lock()
	m.startLifecycle.closing = true
	runs := make(map[string]*sessionStartRun, len(m.startLifecycle.runs))
	maps.Copy(runs, m.startLifecycle.runs)
	m.startLifecycle.mu.Unlock()

	var shutdownErr error
	for id, run := range runs {
		session, ok := m.Get(id)
		if ok && session != nil {
			state := session.Info().State
			if state == StateStarting || state == StateStopping ||
				((state == StateActive || state == StateStopped) && !run.activationCommitted.Load()) {
				handled, stopErr := m.stopStartingSession(ctx, id, CauseShutdown, "manager shutdown")
				if !handled && stopErr == nil {
					stopErr = m.StopWithCause(ctx, id, CauseShutdown, "manager shutdown")
				}
				if errors.Is(stopErr, ErrSessionNotFound) {
					if waitErr := waitForSessionStartRun(ctx, run); waitErr != nil && !signalClosed(run.done) {
						shutdownErr = errors.Join(shutdownErr, waitErr)
					}
					continue
				}
				shutdownErr = errors.Join(shutdownErr, stopErr)
				continue
			}
		}
		if waitErr := waitForSessionStartRun(ctx, run); waitErr != nil {
			shutdownErr = errors.Join(shutdownErr, waitErr)
		}
	}
	if shutdownErr != nil {
		return shutdownErr
	}
	m.startLifecycle.wg.Wait()
	return nil
}
