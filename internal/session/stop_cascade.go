package session

import (
	"context"

	"github.com/compozy/compozy/internal/store"
)

// SetSpawnStopHandler connects the daemon's lease and hook owner to committed parent stops.
func (m *Manager) SetSpawnStopHandler(reap func(context.Context, *Info, *Info) error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reapBoundChild = reap
}

// SetStopWaitCanceler connects the daemon's interaction owners to the stop transition.
func (m *Manager) SetStopWaitCanceler(cancel func(context.Context, string) error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cancelStopWaits = cancel
}

func (m *Manager) onStopCommitted(ctx context.Context, target *Session, run *sessionStopRun) {
	parent := target.Info()
	if parent.StopCause != CauseNone {
		run.cause = parent.StopCause
	}
	if parent.State != StateStopping || parent.StopCause == CauseNone ||
		parent.StopCause == CauseShutdown || parent.StopCause == CauseProcessExited {
		return
	}
	m.mu.RLock()
	reap, cancelWaits := m.reapBoundChild, m.cancelStopWaits
	hasDelegates := m.subagents != nil
	m.mu.RUnlock()
	if reap != nil && (run.guard == nil || !run.guard.sourceOnly) {
		for _, candidate := range m.activeSessions() {
			child := candidate.Info()
			if child.Type != SessionTypeSpawned || child.Lineage == nil || !child.Lineage.AutoStopOnParent ||
				child.Lineage.ParentSessionID != parent.ID || child.State == StateStopped ||
				(hasDelegates && child.Lineage.SpawnRole == store.SubagentSpawnRole) {
				continue
			}
			m.startTrackedPromptTask(func() {
				base := withStopActor(
					context.WithoutCancel(m.fallbackLifecycleContext()),
					m.stopActorForRequest(ctx, parent.StopCause),
				)
				childCtx, cancel := context.WithTimeout(base, TerminationBudget(m.stopConfig))
				defer cancel()
				if err := reap(childCtx, parent, child); err != nil {
					m.logger.ErrorContext(
						childCtx,
						"session.spawn.stop_cascade",
						"parent_session_id",
						parent.ID,
						"session_id",
						child.ID,
						"error",
						err,
					)
				}
			})
		}
	}
	if run.guard == nil || !run.guard.sourceOnly {
		m.notifyParentStop(ctx, parent.ID, parent.StopCause, run)
	}
	if proc := target.nativeACPProcess(); proc != nil {
		proc.CancelPendingPermissions()
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	if cancelWaits != nil {
		if err := cancelWaits(cleanup, target.ID); err != nil {
			m.sessionLogger(target).WarnContext(cleanup, "session: cancel stop waits failed", "error", err)
		}
	}
	if err := m.cancelSessionInteractions(cleanup, target.ID, "session-stopped"); err != nil {
		m.sessionLogger(target).WarnContext(cleanup, "session: cancel pending interactions failed", "error", err)
	}
}
