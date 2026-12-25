package terminal

import (
	"context"
	"errors"
	"slices"
	"time"
)

const (
	closeReasonOperator  = "operator_close"
	closeReasonAgentIdle = "agent_idle"
	reaperActorID        = "terminal-reaper"
	// agentIdleCloseTimeout covers two process scans, the hangup and the exit of one shell.
	agentIdleCloseTimeout = 10 * time.Second
)

// idleClose names who closes an idle shell and why.
type idleClose struct {
	reason string
	actor  Actor
	// unattended also requires that nobody views the terminal and that its run ended.
	unattended bool
}

func agentIdleClose(profileID string, unattended bool) idleClose {
	return idleClose{
		reason:     closeReasonAgentIdle,
		actor:      Actor{Kind: ActorKindSystem, ID: reaperActorID, ProfileID: profileID},
		unattended: unattended,
	}
}

// agentShell is true for a shell that an agent opened. The idle rule never sees another terminal.
func (s *session) agentShell() bool {
	return s.origin.Kind == ActorKindAgent && s.vt != nil && !s.runsCommand
}

// agentIdleDue uses only stored facts. It decides when a process scan is worth its cost, and never
// that a shell is idle.
func (s *session) agentIdleDue(now time.Time, ttl time.Duration) bool {
	if ttl <= 0 || !s.agentShell() {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.exit != nil || s.reaping || s.closeReason != "" || !s.unattendedLocked() {
		return false
	}
	since := s.outputAt
	for _, moment := range []time.Time{s.runEndedAt, s.viewerLeftAt, s.idleProbeAt} {
		if moment.After(since) {
			since = moment
		}
	}
	return now.Sub(since) >= ttl
}

func (s *session) unattendedLocked() bool {
	return len(s.subscribers) == 0 && s.info.BoundRun == nil
}

// closeVerifiedIdle closes the shell only when a complete process scan proves that it is idle. It
// uses the same revision guard as an operator close, so new work stops it.
func (s *session) closeVerifiedIdle(ctx context.Context, request idleClose) error {
	ctx, cancel := context.WithTimeout(ctx, agentIdleCloseTimeout)
	defer cancel()
	activity, err := s.inspectActivity(ctx, "")
	if err != nil {
		return err
	}
	if activity.State != ActivityIdle {
		return ErrActivityChanged
	}
	if _, err := s.inspectActivity(ctx, activity.Revision); err != nil {
		return err
	}
	_, err = s.closeAdmittedPrompt(ctx, request, activity.Revision)
	return err
}

// reapIdleAgentShell runs for a due shell only. A shell that is busy or not verified waits one more
// period. The closed terminal then follows the exit retention.
func (m *Service) reapIdleAgentShell(ctx context.Context, item *session) {
	err := item.closeVerifiedIdle(ctx, agentIdleClose(item.info.ProfileID, true))
	if err == nil {
		return
	}
	item.mu.Lock()
	item.idleProbeAt = m.now()
	item.mu.Unlock()
	if !errors.Is(err, ErrActivityChanged) {
		m.logger.Warn("terminal: close idle agent terminal", "terminal_id", item.info.ID, "error", err)
	}
}

// CloseIdleSessionTerminals closes the verified-idle shells that the agent of a session opened. It
// serves the end of a session, so a viewer or an open run does not keep an idle shell. It returns
// the number of closed terminals. A busy shell stays open, and the idle rule can close it later.
func (m *Service) CloseIdleSessionTerminals(ctx context.Context, sessionID string) (int, error) {
	if err := requestContextError(ctx, "close idle session terminals"); err != nil {
		return 0, err
	}
	if sessionID == "" {
		return 0, errors.New("terminal: session id is required")
	}
	var targets []terminalLifecycleTarget
	m.mu.RLock()
	for key, item := range m.terminals {
		if item.agentShell() && item.origin.SessionID == sessionID && !item.exited() {
			targets = append(targets, terminalLifecycleTarget{key: key, item: item})
		}
	}
	m.mu.RUnlock()
	slices.SortFunc(targets, func(left, right terminalLifecycleTarget) int {
		return compareTerminalKeys(left.key, right.key)
	})
	closed := 0
	var closeErrors []error
	for _, target := range targets {
		target.item.releaseRun()
		err := target.item.closeVerifiedIdle(ctx, agentIdleClose(target.key.profileID, false))
		switch {
		case err == nil:
			closed++
		case !errors.Is(err, ErrActivityChanged):
			closeErrors = append(closeErrors, err)
		}
	}
	return closed, errors.Join(closeErrors...)
}
