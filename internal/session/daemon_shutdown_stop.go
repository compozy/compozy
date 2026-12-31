package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
)

const (
	daemonStoppedDetail     = "daemon stopped by user"
	daemonRestartStopDetail = "Interrupted by daemon restart."
	// daemonShutdownTurnTerminalGrace is the default bound on how long a shutdown stop keeps a recorder
	// open for the terminal event of the turn it interrupted, once the agent process is gone.
	daemonShutdownTurnTerminalGrace = 5 * time.Second
)

// isDaemonShutdownStop reports whether a stopped session's persisted attribution comes from the
// daemon shutting down (either a restart or an explicit daemon stop). Checks stop_actor before
// detail text so an operator session-level stop (also stop_reason=user_canceled) or another daemon
// lifecycle stop (such as spawn_reaper) never matches.
func isDaemonShutdownStop(reason store.StopReason, actor, detail string) bool {
	if reason == store.StopShutdown {
		return true
	}
	return reason == store.StopUserCanceled &&
		strings.TrimSpace(actor) == stopActorDaemon &&
		strings.TrimSpace(detail) == daemonStoppedDetail
}

// preservesQuotaWaitsForStop reports whether a stop request or cascade belongs to a daemon
// shutdown (or boot recovery of one), a quota wait turn stop failure, a self-detected fatal
// prompt failure, or a start that a daemon crash interrupted. These must leave quota wait rows intact.
func (m *Manager) preservesQuotaWaitsForStop(
	ctx context.Context, sessionID string, cause StopCause, detail string,
) bool {
	if cause == CauseShutdown || cause == CauseProcessExited || cause == CauseQuotaWait {
		return true
	}
	if cause == CauseFailed &&
		(detail == resumeStopDetailStartIncomplete || m.sessionHasFatalPromptFailure(sessionID)) {
		return true
	}
	actor := stopActorForRequest(ctx, cause)
	if m != nil && m.daemonShuttingDown() && actor == stopActorDaemon {
		return true
	}
	stopReason, _ := classifyStopReason(cause, nil, detail)
	return isDaemonShutdownStop(stopReason, actor, detail)
}

func (m *Manager) sessionHasFatalPromptFailure(sessionID string) bool {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return false
	}
	m.mu.RLock()
	target := m.sessions[sessionID]
	if target == nil && m.finalizing[sessionID] != nil {
		target = m.finalizing[sessionID].session
	}
	m.mu.RUnlock()
	return target != nil && target.hasFatalPromptFailure()
}

// preservesQuotaWaitsForFinalization reports whether a live session finalizing to stopped belongs
// to a daemon shutdown and must leave quota wait rows intact. Reads pendingStopActor (defaulting
// to daemon when an agent exited first during shutdown) rather than persisted stopActor.
func (m *Manager) preservesQuotaWaitsForFinalization(session *Session) bool {
	if session == nil {
		return false
	}
	if info := session.Info(); info != nil && info.StopReason == store.StopShutdown {
		return true
	}
	return m != nil && m.daemonShuttingDown() && session.activeStopActor() == stopActorDaemon
}

// ErrDaemonShuttingDown reports that the daemon has begun shutting down, so no agent runtime starts.
var ErrDaemonShuttingDown = errors.New("session: daemon is shutting down")

// daemonShutdownStop is the stop classification the daemon applies while it is shutting down.
type daemonShutdownStop struct {
	cause   StopCause
	detail  string
	restart bool
}

// DaemonShutdownStopCause returns the cause and detail the daemon applies to sessions it stops.
// A restart interrupts sessions for resume; any other shutdown is the operator stopping the daemon.
func DaemonShutdownStopCause(restart bool) (StopCause, string) {
	if restart {
		return CauseShutdown, daemonRestartStopDetail
	}
	return CauseUserRequested, daemonStoppedDetail
}

func (m *Manager) markDaemonShutdown(restart bool) {
	cause, detail := DaemonShutdownStopCause(restart)
	m.daemonShutdown.Store(&daemonShutdownStop{cause: cause, detail: detail, restart: restart})
}

// BeginDaemonShutdown closes agent-runtime admission the moment the daemon starts shutting down,
// before it drains: no provider spawn or automatic recovery is admitted from here on, and an agent
// exit is the daemon's interruption rather than a crash. PrepareDaemonShutdown later writes the
// restart checkpoints with the same decision. The cleanup of deleted sessions also stops here, and the
// next start continues it.
func (m *Manager) BeginDaemonShutdown(restart bool) {
	if m == nil {
		return
	}
	m.markDaemonShutdown(restart)
	m.cancelCheckoutWriterRetries()
	m.deletedSessions.stop()
}

// interruptStartForDaemonShutdown settles a start that failed after shutdown began as the shutdown
// stop it is. Whether the spawn was refused or its dependencies were torn down, the failure says
// nothing about the agent, so it must not be retained as a session failure or as failure transcript
// rows; the next boot resumes the session. The caller holds the start's launch commit.
func (m *Manager) interruptStartForDaemonShutdown(
	ctx context.Context,
	accepted *acceptedSessionStart,
	startErr error,
) bool {
	stop := m.daemonShutdown.Load()
	if stop == nil || accepted == nil || accepted.run == nil {
		return false
	}
	session := accepted.session
	writeMeta, _, err := session.prepareStopWithIdleGuard(m.now(), stop.cause, stop.detail, false, stopActorDaemon)
	if err != nil {
		m.sessionLogger(session).Warn(
			"session: start failure during daemon shutdown could not settle as interrupted",
			"error", err,
			"start_error", startErr,
		)
		return false
	}
	accepted.run.markStopRequested()
	if writeMeta {
		// As for any stop that lands during startup, the catalog leaves Starting with the stop intent.
		if err := m.persistSessionLifecycleState(ctx, session, true); err != nil {
			m.sessionLogger(session).Warn("session: persist daemon shutdown start interruption failed", "error", err)
		}
	}
	m.sessionLogger(session).Info(
		"session: start interrupted by daemon shutdown",
		"stop_cause", stop.cause.String(),
		"start_error", startErr,
	)
	return true
}

// awaitStoppedTurnTerminal keeps storage open until the interrupted turn releases its prompt slot.
func (m *Manager) awaitStoppedTurnTerminal(ctx context.Context, promptDone <-chan struct{}) error {
	if promptDone == nil {
		return nil
	}
	grace := m.daemonShutdownTurnGrace
	if grace <= 0 {
		grace = daemonShutdownTurnTerminalGrace
	}
	wait, cancel := context.WithTimeout(ctx, grace)
	defer cancel()
	select {
	case <-promptDone:
		return nil
	case <-wait.Done():
		return wait.Err()
	}
}

// A prompt can read its checkpoint before it releases the slot, so join it before claiming finalization.
func (m *Manager) awaitDaemonShutdownPrompt(ctx context.Context, session *Session, waitErr error) error {
	stop := m.daemonShutdown.Load()
	promptDone := session.currentPromptCompletion()
	if stop == nil || promptDone == nil || ctx == nil {
		return nil
	}
	if !stop.restart {
		classified := m.classifyDaemonShutdownExit(session, waitErr)
		if cause, detail := session.stopCauseDetail(); cause == CauseUserRequested {
			markInterruptedDaemonStop(session, cause, detail, classified)
			if err := m.persistSessionLifecycleState(ctx, session, false); err != nil {
				return fmt.Errorf("session: persist explicit daemon stop: %w", err)
			}
		}
	}
	if err := m.awaitStoppedTurnTerminal(ctx, promptDone); err != nil {
		return fmt.Errorf("session: wait for interrupted turn: %w", err)
	}
	return nil
}

func markInterruptedDaemonStop(session *Session, cause StopCause, detail string, waitErr error) {
	reason, summary := classifyStopReason(cause, waitErr, detail)
	session.setStopClassification(reason, summary)
}

// Join the remaining recorder writers before storing the terminal receipt.
func (m *Manager) joinShutdownRecorderWriters(ctx context.Context, session *Session) error {
	join, cancel := context.WithTimeout(ctx, defaultLifecycleTimeout)
	defer cancel()
	if err := m.QuiesceReplyWatches(join); err != nil {
		return fmt.Errorf("session: wait for reply watches before recorder close: %w", err)
	}
	if err := m.awaitTurnRecord(join, session.ID); err != nil {
		return fmt.Errorf("session: wait for interrupted turn record: %w", err)
	}
	return nil
}

// daemonShutdownCaptureReason is the restart checkpoint reason for a turn interrupted by daemon shutdown.
// A restart leaves it empty so the turn continues after boot; a stop records that the user stopped it.
func daemonShutdownCaptureReason(restart bool) string {
	if restart {
		return ""
	}
	return "daemon_stopped_by_user"
}

// daemonShutdownCaptureAttempts bounds retries of a transient checkpoint write before the turn ends.
const daemonShutdownCaptureAttempts = 3

// captureDaemonShutdownTurn records the restart checkpoint of a turn the pump is about to end as
// canceled because the daemon is shutting down. The canceled terminal would otherwise land first
// and make the turn look finished to restart capture. Capture is idempotent, so racing the
// PrepareDaemonShutdown scan and retrying are safe. A turn the user already canceled is not resumable.
func (m *Manager) captureDaemonShutdownTurn(ctx context.Context, session *Session, turnID string) {
	stop := m.daemonShutdown.Load()
	if stop == nil || session == nil || session.promptCancellationRequested(turnID) {
		return
	}
	captureCtx, cancel := detachedPromptStopContext(ctx, m)
	defer cancel()
	meta := session.Meta()
	reason := daemonShutdownCaptureReason(stop.restart)
	var err error
	for range daemonShutdownCaptureAttempts {
		if err = m.captureRestartInterruption(captureCtx, &meta, reason); err == nil || captureCtx.Err() != nil {
			break
		}
	}
	if session.promptCancellationRequested(turnID) {
		m.skipDaemonShutdownResume(ctx, session, turnID)
	}
	if err != nil {
		m.sessionLogger(session).Warn("session: capture daemon shutdown interruption failed",
			"turn_id", turnID, "attempts", daemonShutdownCaptureAttempts, "error", err)
	}
}

// DaemonShutdownStop returns the shutdown stop classification recorded by PrepareDaemonShutdown, so
// the daemon stops sessions with the same restart decision it captured.
func (m *Manager) DaemonShutdownStop() (StopCause, string, bool) {
	stop := m.daemonShutdown.Load()
	if stop == nil {
		return CauseNone, "", false
	}
	return stop.cause, stop.detail, true
}

// daemonShuttingDown reports that agent runtime loss is the daemon's shutdown, so a prompt ends as interrupted.
func (m *Manager) daemonShuttingDown() bool {
	return m.daemonShutdown.Load() != nil
}

// classifyDaemonShutdownExit reclassifies an unrequested process exit observed during daemon shutdown.
// The OS or desktop host signals the daemon and its agents together, so an agent can exit before the
// daemon stops it; that exit is the shutdown interruption, not a crash. It returns the wait error that
// finalization should use: nil once reclassified, so no failure, crash bundle or agent_crashed follows.
func (m *Manager) classifyDaemonShutdownExit(session *Session, waitErr error) error {
	stop := m.daemonShutdown.Load()
	if stop == nil || !session.reclassifyDaemonShutdownExit(stop.cause, stop.detail) {
		return waitErr
	}
	if waitErr != nil {
		m.sessionLogger(session).Info(
			"session: agent exit during daemon shutdown classified as interrupted",
			"stop_cause", stop.cause.String(),
			"exit_error", waitErr.Error(),
		)
	}
	return nil
}

// skipDaemonShutdownResume settles a turn stopped during daemon shutdown. The turn was ended
// deliberately, so restart must not continue it. The skip is written whether or not the shutdown scan
// has captured the interruption yet, because restart continuation rejects any turn with a skip.
func (m *Manager) skipDaemonShutdownResume(ctx context.Context, session *Session, turnID string) {
	if !m.daemonShuttingDown() || session == nil || turnID == "" {
		return
	}
	skipCtx, cancel := detachedPromptStopContext(ctx, m)
	defer cancel()
	var err error
	for range daemonShutdownCaptureAttempts {
		if err = m.appendDaemonShutdownResumeSkip(skipCtx, session, turnID); err == nil || skipCtx.Err() != nil {
			break
		}
	}
	if err != nil {
		m.sessionLogger(session).Warn("session: skip restart continuation of canceled turn failed",
			"turn_id", turnID, "error", err)
	}
}

func (m *Manager) appendDaemonShutdownResumeSkip(ctx context.Context, session *Session, turnID string) error {
	meta := session.Meta()
	checkpoint, found, err := m.latestRestartBoundary(ctx, &meta)
	if err != nil || !found || checkpoint.TurnID != turnID {
		return err
	}
	checkpoint.Reason = "turn_canceled"
	return m.appendRestartEvent(ctx, &meta, restartSkippedEvent, checkpoint, "Turn canceled.")
}
