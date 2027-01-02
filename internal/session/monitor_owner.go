package session

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/store"
)

// ErrMonitorOwnerStopped reports an owner that was stopped on purpose, which a monitor must not undo.
var ErrMonitorOwnerStopped = errors.New("session: monitor owner was stopped on purpose")

// MonitorOwnerIneligibleError reports a restart-stopped owner that automatic resume must not revive.
// Reason uses the restart-continuation vocabulary (disabled, archived, permissions_changed, ...).
type MonitorOwnerIneligibleError struct{ Reason string }

func (e *MonitorOwnerIneligibleError) Error() string {
	return "session: monitor owner cannot be resumed: " + e.Reason
}

// MonitorOwnerBinding snapshots a live owner's restart-eligibility binding (route, permissions,
// policy, worktree, runtime revision). It is the monitor-side counterpart of the checkpoint a
// running turn records, taken while the owner is live because an idle owner has no turn boundary.
func MonitorOwnerBinding(active *Session) (string, error) {
	if active == nil {
		return "", ErrSessionNotFound
	}
	meta := active.Meta()
	digest, err := restartPolicyDigest(active.AgentDefinition())
	if err != nil {
		return "", err
	}
	checkpoint := restartCheckpointFromMeta(&meta, "")
	checkpoint.Delivery, checkpoint.PolicyDigest = string(PromptDeliveryNormal), digest
	data, err := json.Marshal(checkpoint, json.Deterministic(true))
	if err != nil {
		return "", fmt.Errorf("session: encode monitor owner binding: %w", err)
	}
	return string(data), nil
}

// MonitorOwnerBinding reads the binding of the live session id.
func (m *Manager) MonitorOwnerBinding(ctx context.Context, id string) (string, error) {
	if err := m.checkPromptAdmissionSuperseded(ctx, id); err != nil {
		return "", err
	}
	active, ok := m.Get(id)
	if !ok {
		return "", fmt.Errorf("%w: %s", ErrSessionNotFound, id)
	}
	return MonitorOwnerBinding(active)
}

func (m *Manager) ReportMonitorInterruption(ctx context.Context, id, monitorID, reason string) error {
	meta, err := m.readMetaWithContext(ctx, id)
	if err != nil {
		return fmt.Errorf("session: read owner %q for monitor %q: %w", id, monitorID, err)
	}
	checkpoint := store.SessionRestartCheckpoint{TurnID: "turn-" + monitorID, Reason: reason}
	if err := m.appendRestartEvent(
		ctx,
		&meta,
		restartSkippedEvent,
		checkpoint,
		monitorID+" · interrupted · "+reason,
	); err != nil {
		return fmt.Errorf("session: record interruption for monitor %q in session %q: %w", monitorID, id, err)
	}
	return nil
}

type restartOwnerResume uint8

const (
	resumeForMonitor restartOwnerResume = iota
	resumeIdleOwner
	resumeIdleInstanceMain
	resumeIdleInstanceChild
)

// ResumeMonitorOwner readmits an ordinary session the daemon interrupted with a restart, so a
// recovered monitor can wake it. It applies the same eligibility rules as restart continuation
// (auto-continue, archive, worktree, route, permission, and policy changes) against the binding
// captured while the owner was live, and never revives a session stopped on purpose.
func (m *Manager) ResumeMonitorOwner(ctx context.Context, id, binding string) error {
	if err := m.checkPromptAdmissionSuperseded(ctx, id); err != nil {
		return err
	}
	move, err := m.sessionMove(ctx, id)
	if err != nil {
		return err
	}
	if err := checkMoveOperation(&move, moveMonitorWake); err != nil {
		if _, moved := errors.AsType[*ErrSessionMoved](err); moved {
			return ErrMonitorOwnerStopped
		}
		return err
	}
	var checkpoint store.SessionRestartCheckpoint
	if binding == "" || json.Unmarshal([]byte(binding), &checkpoint) != nil {
		return &MonitorOwnerIneligibleError{Reason: restartBindingUnknownReason}
	}
	return m.resumeMonitorOwnerBinding(ctx, id, checkpoint, resumeForMonitor)
}

func (m *Manager) resumeMonitorOwnerBinding(
	ctx context.Context, id string, checkpoint store.SessionRestartCheckpoint, purpose restartOwnerResume,
) error {
	ctx, releaseMove, err := m.guardMonitorOwnerMove(ctx, id, purpose)
	if err != nil {
		return err
	}
	defer releaseMove()
	if active, ok := m.Get(id); ok && active.Info().State == StateActive {
		// A restart continuation or an operator may already have resumed the owner under a new route
		// or policy; an old monitor must not be delivered under it.
		return monitorOwnerBindingMatches(active, checkpoint)
	}
	meta, err := m.readMetaWithContext(ctx, id)
	if err != nil {
		return err
	}
	if err := m.checkMonitorOwnerResume(&meta); err != nil {
		return err
	}
	if normalizeSessionType(Type(meta.SessionType)) == SessionTypeSpawned {
		// A recovered monitor is pending work even when neither owner nor parent had an
		// interrupted turn. Resume the required parent before taking the shared spawn lock.
		if err := m.resumeMonitorOwnerParent(ctx, &meta, checkpoint); err != nil {
			return err
		}
		admitted, release, err := m.lockSpawnResumeAdmission(ctx)
		if err != nil {
			return err
		}
		defer release()
		ctx = admitted
	}
	reason, err := m.restartSkipReason(ctx, &meta, checkpoint)
	if err != nil {
		return err
	}
	if reason != "" {
		return &MonitorOwnerIneligibleError{Reason: reason}
	}
	if _, held := m.restartInputsHeld.LoadOrStore(id, true); held {
		return fmt.Errorf("%w: restart recovery already running", ErrPromptInProgress)
	}
	defer m.restartInputsHeld.Delete(id)
	if purpose != resumeForMonitor {
		if err := m.appendRestartEvent(ctx, &meta, restartAttemptEvent, checkpoint, ""); err != nil {
			return err
		}
	}
	active, err := m.resume(ctx, id, resumeWithoutDispatch)
	if err != nil {
		return m.recordRestartStartFailure(ctx, &meta, checkpoint, err)
	}
	if err := monitorOwnerBindingMatches(active, checkpoint); err != nil {
		return errors.Join(err, m.StopWithCause(ctx, id, CauseShutdown, "Monitor owner needs review."))
	}
	if purpose == resumeIdleInstanceMain || purpose == resumeIdleInstanceChild {
		if err := m.checkReopenedInstance(ctx, id, purpose); err != nil {
			return err
		}
	}
	m.restartInputsHeld.Delete(id)
	m.dispatchResumedInputs(ctx, id)
	return nil
}

func (m *Manager) checkMonitorOwnerResume(meta *store.SessionMeta) error {
	if !restartResumeOwns(normalizeSessionType(Type(meta.SessionType)), meta.Lineage) {
		return &MonitorOwnerIneligibleError{Reason: "session_type"}
	}
	if sessionMetaStopReason(meta) != store.StopShutdown || m.restartBoot.stopped(meta.UpdatedAt) {
		return ErrMonitorOwnerStopped
	}
	return nil
}

func (m *Manager) guardMonitorOwnerMove(
	ctx context.Context, id string, purpose restartOwnerResume,
) (context.Context, func(), error) {
	operation := moveRestart
	if purpose == resumeForMonitor {
		operation = moveMonitorWake
	}
	ctx, releaseMove, err := m.guardMove(ctx, id, operation)
	if err != nil {
		if _, moved := errors.AsType[*ErrSessionMoved](err); moved && purpose == resumeForMonitor {
			return ctx, nil, ErrMonitorOwnerStopped
		}
		return ctx, nil, err
	}
	return ctx, releaseMove, nil
}

func (m *Manager) resumeMonitorOwnerParent(
	ctx context.Context, meta *store.SessionMeta, checkpoint store.SessionRestartCheckpoint,
) error {
	if meta.Lineage == nil || !meta.Lineage.AutoStopOnParent {
		return nil
	}
	parent, err := m.Status(ctx, meta.Lineage.ParentSessionID)
	if errors.Is(err, ErrSessionNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if parent.State != StateStopped || parent.StopReason != store.StopShutdown {
		return nil
	}
	reason, err := m.restartSkipReason(ctx, meta, checkpoint)
	if err != nil {
		return err
	}
	if reason != restartParentStoppedReason {
		if reason != "" {
			return &MonitorOwnerIneligibleError{Reason: reason}
		}
		return nil
	}
	return m.resumeRestartWaitingSession(ctx, parent.ID)
}

func monitorOwnerBindingMatches(active *Session, checkpoint store.SessionRestartCheckpoint) error {
	current := active.Meta()
	digest, err := restartPolicyDigest(active.AgentDefinition())
	if err != nil {
		return err
	}
	if !sameRestartBinding(checkpoint, &current) ||
		(checkpoint.PolicyDigest != "" && digest != checkpoint.PolicyDigest) {
		return &MonitorOwnerIneligibleError{Reason: restartBindingChangedReason}
	}
	return nil
}

// SyntheticWakeAdmitted reports whether a synthetic wake with messageID was already admitted for the
// session. A recovered monitor uses it so a wake whose queue entry was already sent is not replayed.
func (m *Manager) SyntheticWakeAdmitted(ctx context.Context, id, messageID string) (bool, error) {
	if m.inputQueue == nil {
		return false, nil
	}
	return m.inputQueue.SyntheticAdmitted(ctx, id, messageID)
}
