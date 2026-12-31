package session

import (
	"context"
	"errors"
	"fmt"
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
	if err := m.releaseInstanceChildInputs(ctx, id); err != nil {
		return fmt.Errorf("session: release queued child inputs for %q: %w", id, err)
	}
	return nil
}

func (m *Manager) releaseInstanceChildInputs(ctx context.Context, id string) error {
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
	return m.childRestartResult(ctx, &meta, err)
}

func (m *Manager) childRestartResult(ctx context.Context, meta *store.SessionMeta, err error) error {
	if err == nil {
		return nil
	}
	// A refusal can also carry a failed stop or a failed history write. Preserve both causes.
	if joined, ok := err.(interface{ Unwrap() []error }); ok && len(joined.Unwrap()) > 1 {
		return err
	}
	if refusal, ok := errors.AsType[*MonitorOwnerIneligibleError](err); ok {
		if !childRestartRequiresOperator(refusal.Reason) {
			return nil
		}
		// A skipped event on the last completed prompt would mark its admission as canceled.
		return m.recordRestartRefusal(ctx, meta, nil, refusal.Reason)
	}
	if errors.Is(err, ErrMonitorOwnerStopped) || errors.Is(err, ErrRestartContinuationSkipped) ||
		errors.Is(err, ErrSessionInLater) || errors.Is(err, store.ErrDailyBudgetTurnBlocked) ||
		errors.Is(err, store.ErrDailyBudgetRecoveryPending) {
		return nil
	}
	return err
}

func childRestartRequiresOperator(reason string) bool {
	switch reason {
	case "", restartInstanceInactiveReason, restartSpawnBudgetReason,
		restartAttemptLimitReason, restartParentStoppedReason:
		return false
	default:
		return true
	}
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
	checkpoint, err := m.queuedChildRestartBinding(ctx, meta)
	if err != nil {
		return err
	}
	if checkpoint == nil {
		return m.resumeUnboundInstanceAfterRestart(ctx, meta, resumeIdleInstanceChild)
	}
	return m.resumeMonitorOwnerBinding(ctx, meta.ID, *checkpoint, resumeIdleInstanceChild)
}

func (m *Manager) queuedChildRestartBinding(
	ctx context.Context, meta *store.SessionMeta,
) (*store.SessionRestartCheckpoint, error) {
	if meta.RestartBoundary != nil {
		return meta.RestartBoundary, nil
	}
	if meta.AcceptedRoute == nil {
		// Logical acceptance is available only to user sessions. Spawn always starts a provider.
		if normalizeSessionType(Type(meta.SessionType)) != SessionTypeUser {
			return nil, &MonitorOwnerIneligibleError{Reason: restartBindingUnknownReason}
		}
		return nil, nil
	}
	// Spawn can bind a provider before the first prompt. Never infer a lost turn boundary from that route.
	if err := m.requireNoPreviousPrompt(ctx, meta.ID); err != nil {
		return nil, err
	}
	turnID, err := m.idleRestartTurnID(ctx, meta)
	if err != nil {
		return nil, err
	}
	checkpoint := restartCheckpointFromMeta(meta, turnID)
	checkpoint.Delivery = string(PromptDeliveryNormal)
	return &checkpoint, nil
}

// Report known policy holds without starting a provider or consuming a restart attempt.
func (m *Manager) childShutdownRequiresOperator(ctx context.Context, meta *store.SessionMeta) bool {
	kind := normalizeSessionType(Type(meta.SessionType))
	if !restartResumeOwns(kind, meta.Lineage) || restartFailureRequiresOperator(meta.Failure) {
		return true
	}
	if kind == SessionTypeSpawned {
		if meta.AcceptedRoute == nil {
			return true
		}
		if m.restartWorkerExpired(meta.Lineage) {
			waiting, waitErr := m.hasPendingQuotaWait(ctx, meta.ID)
			if waitErr != nil {
				m.sessionLogger(nil).WarnContext(ctx, "session: read quota wait status for prompt receipt",
					"session_id", meta.ID, "error", waitErr)
			} else if !waiting {
				return true
			}
		}
	}
	if boundary := meta.RestartBoundary; boundary != nil && !sameRestartBinding(*boundary, meta) {
		return true
	}
	config, err := m.resolveStoredSessionConfig(ctx, meta)
	if err == nil && !config.Config.Session.Restart.AutoContinue {
		return true
	}
	skipped, err := m.childRestartSkipped(ctx, meta)
	if err != nil {
		m.sessionLogger(nil).WarnContext(ctx, "session: read restart status for prompt receipt",
			"session_id", meta.ID, "error", err)
	}
	return skipped
}

// Boot records a skipped interruption on the turn. Idle recovery records it on the current stop.
func (m *Manager) childRestartSkipped(ctx context.Context, meta *store.SessionMeta) (bool, error) {
	blocked, review, err := m.restartInterruptionHold(ctx, meta)
	if err != nil || blocked {
		return review, err
	}
	turnID, err := m.idleRestartTurnID(ctx, meta)
	if err != nil {
		return false, err
	}
	skipped, err := m.restartEventExists(ctx, meta.ID, turnID, restartSkippedEvent)
	if err != nil {
		return false, err
	}
	if !skipped {
		// A skipped parent interruption can block the worker before it records its own refusal.
		return m.requiredParentWait(ctx, meta)
	}
	// A policy change can remove an idle refusal before maintenance retries the message.
	checkpoint, err := m.queuedChildRestartBinding(ctx, meta)
	if err == nil && checkpoint != nil {
		reason, err := m.restartSkipReason(ctx, meta, *checkpoint)
		if err == nil && reason == restartParentStoppedReason {
			return m.requiredParentWait(ctx, meta)
		}
		return childRestartRequiresOperator(reason), err
	}
	if err == nil {
		err = m.requireUnboundInstanceRestart(ctx, meta)
	}
	if refusal, ok := errors.AsType[*MonitorOwnerIneligibleError](err); ok {
		return childRestartRequiresOperator(refusal.Reason), nil
	}
	return false, err
}

// Follow only parents that recovery must reopen. A receipt cannot start a provider.
func (m *Manager) requiredParentWait(ctx context.Context, meta *store.SessionMeta) (bool, error) {
	seen := map[string]bool{meta.ID: true}
	for Type(meta.SessionType) == SessionTypeSpawned && meta.Lineage != nil && meta.Lineage.AutoStopOnParent {
		id := meta.Lineage.ParentSessionID
		if id == "" || seen[id] {
			return false, nil
		}
		seen[id] = true
		parent, err := m.readSessionMetaReadOnly(ctx, id)
		if err != nil || State(parent.State) != StateStopped {
			return false, err
		}
		if sessionMetaStopReason(&parent) != store.StopShutdown {
			return true, nil
		}
		blocked, review, err := m.restartInterruptionHold(ctx, &parent)
		if err != nil || blocked {
			return review, err
		}
		reason, err := m.requiredParentSkipReason(ctx, &parent)
		if err != nil || reason != restartParentStoppedReason {
			return childRestartRequiresOperator(reason), err
		}
		meta = &parent
	}
	return false, nil
}

func (m *Manager) requiredParentSkipReason(ctx context.Context, parent *store.SessionMeta) (string, error) {
	boundary, err := m.restartWaitingBoundary(ctx, parent)
	if err != nil {
		return "", err
	}
	instance, err := m.restartWaitingInstance(ctx, parent)
	if err == nil && boundary != nil {
		return m.restartSkipReason(ctx, parent, *boundary)
	}
	if err == nil {
		if instance == nil || !instance.ActiveMain {
			return restartBindingUnknownReason, nil
		}
		err = m.requireUnboundInstanceRestart(ctx, parent)
	}
	if refusal, ok := errors.AsType[*MonitorOwnerIneligibleError](err); ok {
		return refusal.Reason, nil
	}
	return "", err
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
