package session

import (
	"context"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

type instanceManagedRunKey struct{}

// WithManagedRun marks a daemon-owned Goal/Loop prompt; it is not a public caller override.
func WithManagedRun(ctx context.Context, runID string) context.Context {
	return context.WithValue(ctx, instanceManagedRunKey{}, strings.TrimSpace(runID))
}

func (m *Manager) admitManagedInstancePrompt(ctx context.Context, sessionID string) error {
	runID, ok := ctx.Value(instanceManagedRunKey{}).(string)
	if !ok || runID == "" {
		return nil
	}
	guard, ok := m.promptAdmissionStore.(interface {
		RequireInstanceSessionActive(context.Context, string) error
	})
	if !ok {
		return errors.New("session: managed prompt instance guard unavailable")
	}
	return guard.RequireInstanceSessionActive(ctx, sessionID)
}

// ReleaseInstanceInputs rebinds a stopped session when necessary and nudges its durable selector.
// Later remains an independent operator hold through lookupOrResumePromptSession.
func (m *Manager) ReleaseInstanceInputs(ctx context.Context, sessionID string) error {
	if _, err := m.lookupOrResumePromptSession(ctx, sessionID, false); err != nil {
		return err
	}
	m.startNextQueuedInputPrompt(sessionID)
	return nil
}

// ReleaseInstanceChildInputs never uses a general prompt resume for an unattended child.
func (m *Manager) ReleaseInstanceChildInputs(ctx context.Context, id string) error {
	if _, live := m.Get(id); live {
		m.startNextQueuedInputPromptWithContext(ctx, id)
		return nil
	}
	meta, err := m.readMetaWithContext(ctx, id)
	if err != nil {
		return err
	}
	if acceptedWithoutProcess(&meta) {
		_, err := m.restoreAcceptedPromptSession(ctx, id)
		return err
	}
	if State(meta.State) != StateStopped || sessionMetaStopReason(&meta) != store.StopShutdown {
		return nil
	}
	// Boot reconciles instances before checkout recovery publishes its restart filter.
	// Leave the row for maintenance if the journal is unavailable or recovery is still in progress.
	filter := m.actRestartFilter.Load()
	if filter == nil {
		return nil
	}
	ctx = filter.WithContext(ctx)
	if RestartResumeBlocked(ctx, id) || m.restartAncestorBlocked(ctx, meta.Lineage) {
		return nil
	}
	err = m.resumeQueuedInstanceChild(ctx, &meta)
	if _, refused := errors.AsType[*MonitorOwnerIneligibleError](err); refused ||
		errors.Is(err, ErrMonitorOwnerStopped) || errors.Is(err, ErrRestartContinuationSkipped) ||
		errors.Is(err, ErrSessionInLater) || errors.Is(err, store.ErrDailyBudgetTurnBlocked) ||
		errors.Is(err, store.ErrDailyBudgetRecoveryPending) {
		m.sessionLogger(nil).DebugContext(ctx, "session: child message waits for restart eligibility",
			"session_id", id, "error", err)
		return nil
	}
	return err
}

// The message can be canceled or replaced after the reconciler selected the session.
func (m *Manager) hasQueuedChildMessage(ctx context.Context, id string) (bool, error) {
	if m.inputQueue == nil {
		return false, nil
	}
	entries, err := m.inputQueue.List(ctx, id)
	if err != nil {
		return false, err
	}
	for i := range entries {
		entry := &entries[i]
		if entry.Status != store.SessionInputQueueStatusQueued || entry.Held || !entry.Dispatchable ||
			entry.OwnerKind != "" {
			continue
		}
		if entry.OriginClass == store.SessionInputOriginClassAgent {
			return true, nil
		}
		if entry.OriginClass == store.SessionInputOriginClassSynthetic {
			origin, err := decodePromptOrigin(entry.Origin)
			if err != nil {
				return false, err
			}
			if origin.IsExtension() {
				return true, nil
			}
		}
	}
	return false, nil
}

func (m *Manager) resumeQueuedInstanceChild(ctx context.Context, meta *store.SessionMeta) error {
	if err := m.checkPromptAdmissionSuperseded(ctx, meta.ID); err != nil {
		return err
	}
	if queued, err := m.hasQueuedChildMessage(ctx, meta.ID); err != nil || !queued {
		return err
	}
	if err := m.requireSettledRestartTurn(ctx, meta); err != nil {
		return err
	}
	if err := m.checkInstanceChildRestart(ctx, meta.ID); err != nil {
		return err
	}
	if meta.RestartBoundary == nil {
		if normalizeSessionType(Type(meta.SessionType)) != SessionTypeUser {
			return &MonitorOwnerIneligibleError{Reason: restartBindingUnknownReason}
		}
		return m.resumeUnboundInstanceAfterRestart(ctx, meta, resumeIdleInstanceChild)
	}
	return m.resumeMonitorOwnerBinding(ctx, meta.ID, *meta.RestartBoundary, resumeIdleInstanceChild)
}

func (m *Manager) checkInstanceChildRestart(ctx context.Context, id string) error {
	if m.instanceCeiling == nil {
		return &MonitorOwnerIneligibleError{Reason: restartInstanceInactiveReason}
	}
	instance, err := m.instanceCeiling(ctx, id, "")
	if err != nil {
		return err
	}
	if instance == nil || instance.Main || instance.ActiveMainID == "" {
		return &MonitorOwnerIneligibleError{Reason: restartInstanceInactiveReason}
	}
	// Provenance children do not inherit spend ownership. Check the main before automatic recovery.
	return m.CheckInstanceBudget(ctx, instance.ActiveMainID)
}

// Recheck before dispatch so a pause or authority change during activation wins.
func (m *Manager) checkReopenedInstance(ctx context.Context, id string, purpose restartOwnerResume) error {
	var err error
	if purpose == resumeIdleInstanceChild {
		err = m.checkInstanceChildRestart(ctx, id)
	} else {
		var instance *InstanceCeiling
		instance, err = m.instanceCeiling(ctx, id, "")
		if err == nil && (instance == nil || !instance.ActiveMain) {
			err = &MonitorOwnerIneligibleError{Reason: restartInstanceInactiveReason}
		}
	}
	if err == nil {
		return nil
	}
	cleanupCtx, cancel := m.lifecycleCleanupContext()
	defer cancel()
	return errors.Join(err, m.StopWithCause(cleanupCtx, id, CauseShutdown, "Instance is unavailable after restart."))
}
