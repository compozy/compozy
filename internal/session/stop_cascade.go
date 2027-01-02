package session

import "context"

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

// stopCauseCascades reports a cause that also stops the sessions a session owns.
func stopCauseCascades(cause StopCause) bool {
	return cause != CauseNone && cause != CauseShutdown && cause != CauseProcessExited && cause != CauseQuotaWait
}

// cascadeCause returns the cause a request applies to owned sessions. A settlement
// keeps the original cause, but it must not start that cascade again.
func (r *sessionStopRun) cascadeCause(requested StopCause) StopCause {
	if r.settlement && !stopCauseCascades(requested) {
		return requested
	}
	return r.cause
}

func (m *Manager) onStopCommitted(ctx context.Context, target *Session, run *sessionStopRun) {
	parent := target.Info()
	if parent.StopCause != CauseNone {
		run.cause = parent.StopCause
	}
	if run.settlement || parent.State != StateStopping || !stopCauseCascades(parent.StopCause) {
		return
	}
	m.mu.RLock()
	reap, cancelWaits := m.reapBoundChild, m.cancelStopWaits
	m.mu.RUnlock()
	if reap != nil && (run.guard == nil || !run.guard.sourceOnly) {
		m.reapBoundChildren(ctx, parent, reap)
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
	if err := m.cancelSessionInteractions(cleanup, target.ID, interactionSessionStopped); err != nil {
		m.sessionLogger(target).WarnContext(cleanup, "session: cancel pending interactions failed", "error", err)
	}
}

// reapBoundChildren starts each bound child stop at once. A child error never holds the parent.
func (m *Manager) reapBoundChildren(
	ctx context.Context, parent *Info, reap func(context.Context, *Info, *Info) error,
) {
	for _, candidate := range m.activeSessions() {
		child := candidate.Info()
		if child.Type != SessionTypeSpawned || child.Lineage == nil || !child.Lineage.AutoStopOnParent ||
			child.Lineage.ParentSessionID != parent.ID || child.State == StateStopped {
			continue
		}
		m.startTrackedPromptTask(func() {
			base := withStopActor(
				context.WithoutCancel(m.fallbackLifecycleContext()),
				stopActorForRequest(ctx, parent.StopCause),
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

func (m *Manager) notifyParentStop(ctx context.Context, id string, cause StopCause, run *sessionStopRun) {
	service := m.subagentService()
	if service == nil || !run.delegatesNotified.CompareAndSwap(false, true) {
		return
	}
	base := withStopActor(context.WithoutCancel(m.fallbackLifecycleContext()), stopActorForRequest(ctx, cause))
	current := func() bool {
		m.mu.RLock()
		defer m.mu.RUnlock()
		return m.stopRuns[id] == run && (m.sessions[id] == nil || m.sessions[id] == run.session)
	}
	// A finalizer can hold the parent lock across a transcript read. Dispose
	// deliveries at commit, then check the stop generation after taking that lock.
	if !current() {
		return
	}
	launch := m.startTrackedPromptTask
	delegates, managed := service.(*subagentService)
	if managed {
		launch = delegates.launch
		cleanup, cancel := context.WithTimeout(base, defaultLifecycleTimeout)
		if err := delegates.suppressParentWakes(cleanup, id); err != nil {
			m.logger.ErrorContext(cleanup, "subagent.suppress_parent_wakes", "session_id", id, "error", err)
		}
		cancel()
	}
	launch(func() {
		stopCtx, cancel := context.WithTimeout(base, defaultLifecycleTimeout)
		defer cancel()
		var err error
		if managed {
			err = delegates.onParentStopped(stopCtx, id, current)
		} else if current() {
			err = service.OnParentStopped(stopCtx, id)
		}
		if err != nil {
			m.logger.ErrorContext(stopCtx, "subagent.stop_cascade", "session_id", id, "error", err)
		}
	})
}
