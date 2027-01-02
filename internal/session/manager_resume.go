package session

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store"
)

type resumeMode uint8

const (
	resumeAndDispatch resumeMode = iota
	resumeWithoutDispatch
	// An orphan answer can reopen a recoverable crash. The answer transaction owns dispatch.
	resumeForQuestion
	resumeInterruptedTurn
	resumeUnboundAfterShutdown
	// resumeAcceptedAndDispatch refuses a session that stopped after the caller read it.
	resumeAcceptedAndDispatch
	// resumeQuotaWaitReopen revalidates quota wait ownership and pool readiness after owning resume.
	resumeQuotaWaitReopen
)

func (mode resumeMode) dispatches() bool {
	return mode == resumeAndDispatch || mode == resumeAcceptedAndDispatch || mode == resumeQuotaWaitReopen
}

// ResumeWaitingSession reuses the settled prompt's durable binding without replaying that prompt.
func (m *Manager) ResumeWaitingSession(ctx context.Context, id string) error {
	meta, err := m.readMetaWithContext(ctx, id)
	if err != nil {
		return err
	}
	return m.resumeWaitingBinding(ctx, id, meta.RestartBoundary)
}

func (m *Manager) resumeWaitingBinding(ctx context.Context, id string, boundary *store.SessionRestartCheckpoint) error {
	if boundary == nil {
		return &MonitorOwnerIneligibleError{Reason: restartBindingUnknownReason}
	}
	data, err := json.Marshal(boundary, json.Deterministic(true))
	if err != nil {
		return fmt.Errorf("session: encode waiting session binding: %w", err)
	}
	return m.ResumeMonitorOwner(ctx, id, string(data))
}

// Resume restarts a stopped session from its persisted metadata and event history.
func (m *Manager) Resume(ctx context.Context, id string) (*Session, error) {
	return m.resumeUnlessHeld(ctx, id, resumeAndDispatch)
}

func (m *Manager) resumeUnlessHeld(ctx context.Context, id string, mode resumeMode) (*Session, error) {
	if _, held := m.restartInputsHeld.Load(id); held {
		return nil, fmt.Errorf("%w: restart recovery in progress", ErrPromptInProgress)
	}
	return m.resume(ctx, id, mode)
}

func (m *Manager) resume(ctx context.Context, id string, mode resumeMode) (resumed *Session, err error) {
	if ctx == nil {
		return nil, errors.New("session: resume context is required")
	}

	target, err := resumeTarget(id)
	if err != nil {
		return nil, err
	}
	if err := m.repairPendingPromotion(ctx, target); err != nil {
		return nil, err
	}
	admissionCtx := ctx
	ctx, releaseMove, err := m.guardMove(ctx, target, resumeMoveOperation(ctx, target, mode))
	if err != nil {
		return nil, err
	}
	ctx, unlockConversation, err := m.lockConversationOperation(ctx, target)
	if err != nil {
		releaseMove()
		return nil, err
	}
	defer func() {
		unlockConversation()
		releaseMove()
		if err == nil && resumed != nil && mode.dispatches() {
			m.afterSessionResumed(admissionCtx, target)
		}
	}()
	if err := m.refuseReplacedSession(ctx, target, false); err != nil {
		return nil, err
	}
	if m.hasPendingStopSettlement(target) {
		// Settlement retains the original cause; it must not initiate a new parent-stop cascade.
		if err := m.StopWithCause(ctx, target, CauseProcessExited, ""); err != nil {
			return nil, fmt.Errorf("%w: settle recovered stop for %s: %w", ErrRecoveryPersistence, target, err)
		}
	}
	if session, ok := m.Get(target); ok && session.Info().State == StateActive {
		if mode == resumeInterruptedTurn {
			return nil, store.ErrStaleInterruption
		}
		session, err = m.reconcilePromptRewind(ctx, session)
		if err != nil {
			return nil, err
		}
		return m.waitForResumedSession(ctx, target, session)
	}
	run, owner, err := m.beginSessionResume(target)
	if err != nil {
		return nil, err
	}
	if !owner {
		if mode == resumeInterruptedTurn {
			return nil, store.ErrStaleInterruption
		}
		return waitForSessionResume(ctx, run)
	}

	defer func() {
		m.finishSessionResume(target, run, resumed, err)
	}()
	return m.resumeAfterSettlement(ctx, target, mode)
}

func (m *Manager) resumeAfterSettlement(ctx context.Context, target string, mode resumeMode) (*Session, error) {
	meta, err := m.reconcileInactiveSession(ctx, target)
	if err != nil {
		return nil, err
	}
	if err := checkPromptStopActor(ctx, State(meta.State), meta.StopActor, meta.PendingStopActor); err != nil {
		return nil, err
	}
	if mode == resumeAcceptedAndDispatch && !acceptedWithoutProcess(&meta) {
		return nil, fmt.Errorf("%w: %s (%s)", ErrSessionNotActive, target, meta.State)
	}
	if err := m.requireSessionUnarchived(ctx, meta.WorkspaceID, target); err != nil {
		return nil, err
	}
	if err := m.requireSessionNotInLater(ctx, meta.WorkspaceID, target); err != nil {
		return nil, err
	}
	if mode != resumeQuotaWaitReopen {
		if err := m.rejectDeadSessionAttachment(ctx, target, &meta); err != nil {
			return nil, err
		}
	}
	if mode == resumeQuotaWaitReopen {
		if err := m.verifyQuotaWaitReopenAdmitted(ctx, target); err != nil {
			return nil, err
		}
	}
	return m.resumeFromRecorder(ctx, &meta, mode)
}

// Resume owns the recorder until the accepted start takes it for the same database.
type resumeRecorder struct {
	target   storedRecorderTarget
	recorder EventRecorder
}

func (m *Manager) resumeFromRecorder(
	ctx context.Context, meta *store.SessionMeta, mode resumeMode,
) (_ *Session, retErr error) {
	id := meta.ID
	target, err := m.resolveRecorderOpenTarget(ctx, id, false)
	if err != nil {
		return nil, err
	}
	if err := m.waitForStoppedChildSettlement(ctx, id); err != nil {
		return nil, err
	}
	// Resolve an interrupted clear before validating the file. Opening a writer can initialize an empty database.
	if err := m.validateEventStore(meta); err != nil {
		return nil, err
	}
	recorder, cleanup, err := m.openResolvedMutationRecorder(ctx, target)
	if err != nil {
		return nil, err
	}
	receipt, pending, err := readPendingRewind(ctx, recorder)
	if err != nil {
		return nil, errors.Join(err, cleanup())
	}
	if pending {
		// Recovery restarts from sanitized metadata and needs its own recorder.
		if err := cleanup(); err != nil {
			return nil, err
		}
		recovered, err := m.reconcileRewindReceipt(ctx, id, receipt)
		if err != nil || (recovered != nil && recovered.Info().State == StateActive) {
			return recovered, err
		}
		return m.resumeSession(ctx, id, mode, nil)
	}
	if target.active != nil {
		return m.resumeSession(ctx, id, mode, nil)
	}
	prepared := &resumeRecorder{target: *target.stored, recorder: recorder}
	defer func() {
		if prepared.recorder != nil {
			retErr = errors.Join(retErr, cleanup())
		}
	}()
	return m.resumeSession(ctx, id, mode, prepared)
}

func resumeMoveOperation(ctx context.Context, target string, mode resumeMode) moveOperation {
	if !mode.dispatches() {
		return moveRestart
	}
	if ctx.Value(moveHumanPromptContextKey{}) == target {
		return moveHumanPrompt
	}
	return moveWrite
}

func (m *Manager) afterSessionResumed(ctx context.Context, id string) {
	m.clearLaterReturn(ctx, id)
	if service := m.ReplyWatches(); service != nil {
		service.OnSessionResumed(ctx, id)
	}
	m.dispatchResumedInputs(ctx, id)
}

func (m *Manager) resumeSession(
	ctx context.Context, target string, mode resumeMode, prepared *resumeRecorder,
) (*Session, error) {
	if session, ok := m.Get(target); ok {
		if mode == resumeInterruptedTurn {
			return nil, store.ErrStaleInterruption
		}
		return m.waitForResumedSession(ctx, target, session)
	}
	defer m.trackSessionStartAdmission()()
	if err := m.checkNewWorkAdmission(ctx); err != nil {
		return nil, err
	}

	meta, err := m.reconcileInactiveSession(ctx, target)
	if err != nil {
		return nil, err
	}
	if err := checkPromptStopActor(ctx, State(meta.State), meta.StopActor, meta.PendingStopActor); err != nil {
		return nil, err
	}
	if mode == resumeUnboundAfterShutdown {
		if err := requireUnboundShutdownResume(&meta); err != nil {
			return nil, err
		}
	}
	if mode == resumeForQuestion && !canResumeForQuestion(&meta) {
		return nil, ErrSessionNotActive
	}
	if (mode == resumeWithoutDispatch || mode == resumeInterruptedTurn) &&
		(State(meta.State) != StateStopped ||
			!isDaemonShutdownStop(sessionMetaStopReason(&meta), meta.StopActor, meta.StopDetail)) {
		return nil, ErrMonitorOwnerStopped
	}
	if err := requirePersistedProvider(&meta); err != nil {
		return nil, err
	}
	if validationErrs := m.validateInfrastructure(ctx, &meta); len(validationErrs) > 0 {
		m.logResumeValidationFailures(&meta, validationErrs)
		return nil, fmt.Errorf(
			"session: validate resume infrastructure for %q: %w",
			target,
			errors.Join(validationErrs...),
		)
	}
	if _, err := m.RecoverPendingInteractions(ctx, target); err != nil {
		return nil, err
	}

	spec, err := m.prepareResumeStart(ctx, &meta)
	if err != nil {
		return nil, err
	}
	if mode == resumeInterruptedTurn {
		spec.acceptedRoute = store.CloneSessionAcceptedRoute(meta.AcceptedRoute)
		if err := m.pinRestartRuntime(ctx, &spec, meta.RestartBoundary); err != nil {
			return nil, err
		}
	}
	spec.resumeRecorder = prepared
	var resumed *Session
	if isUnboundLogicalResume(&meta) {
		resumed, err = m.resumeAcceptedLogicalSession(ctx, &spec)
	} else {
		resumed, err = m.startResumedSession(ctx, target, &meta, &spec)
	}
	if err != nil {
		return nil, err
	}
	return resumed, nil
}

func (m *Manager) waitForResumedSession(
	ctx context.Context,
	target string,
	session *Session,
) (*Session, error) {
	if run := m.sessionStartRun(target); run != nil {
		if err := waitForSessionStartRun(ctx, run); err != nil {
			return nil, err
		}
		active, ok := m.Get(target)
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrSessionNotFound, target)
		}
		session = active
	}
	if state := session.Info().State; state != StateActive {
		return nil, fmt.Errorf("%w: %s (%s)", ErrSessionNotActive, target, state)
	}
	return session, nil
}

func resumeTarget(id string) (string, error) {
	target := strings.TrimSpace(id)
	if target == "" {
		return "", errors.New("session: session id is required")
	}
	return target, nil
}

// rejectDeadSessionAttachment keeps terminal process failures out of runtime attachment paths.
func (m *Manager) rejectDeadSessionAttachment(ctx context.Context, target string, meta *store.SessionMeta) error {
	if meta == nil || isUnboundLogicalResume(meta) {
		return nil
	}
	if meta.Failure == nil || meta.Failure.Kind != store.FailureProcess {
		return nil
	}
	health, err := m.GetSessionHealth(ctx, target)
	if err != nil {
		return fmt.Errorf("session: read health before attachment %q: %w", target, err)
	}
	if health.Health != heartbeat.SessionHealthDead || health.Attachable || health.EligibleForWake {
		return nil
	}
	return fmt.Errorf("%w: session %q has a dead runtime", store.ErrSessionNotAttachable, target)
}

// isUnboundLogicalResume identifies accepted sessions that must bind a provider at their next prompt.
func isUnboundLogicalResume(meta *store.SessionMeta) bool {
	return meta != nil && meta.RuntimeStatus == RuntimeStatusUnbound &&
		meta.RuntimeTransition == RuntimeTransitionNone &&
		strings.TrimSpace(derefString(meta.ACPSessionID)) == ""
}

// resumeAcceptedLogicalSession reopens durable intent without binding or validating the obsolete default model.
func (m *Manager) resumeAcceptedLogicalSession(
	ctx context.Context,
	spec *sessionStartSpec,
) (*Session, error) {
	// Like initial logical acceptance, resume does not bind the old default runtime.
	// Validate the next prompt's concrete selection at initial bind instead.
	spec.deferRuntimeValidation = true
	accepted, err := m.acceptSessionStart(ctx, m.lifecycleCtx, spec)
	if err != nil {
		return nil, err
	}
	if err := m.activateAcceptedLogicalSession(accepted); err != nil {
		return nil, err
	}
	return accepted.session, nil
}

func (m *Manager) startResumedSession(
	ctx context.Context,
	target string,
	meta *store.SessionMeta,
	spec *sessionStartSpec,
) (*Session, error) {
	if strings.TrimSpace(spec.acpSessionID) == "" {
		spec.resumeReplay = true
	}

	optionSource := captureResumeOptionSource(spec)
	session, err := m.startSession(ctx, spec)
	if err == nil {
		return session, nil
	}
	return m.recoverFailedResumeStart(ctx, target, meta, optionSource.guide(err), spec.restartRuntimePinned)
}

func (m *Manager) recoverFailedResumeStart(
	ctx context.Context,
	target string,
	meta *store.SessionMeta,
	startErr error,
	pinned bool,
) (*Session, error) {
	// Only a classified load failure clears the stored provider session id: an unsupported
	// or missing session, or one that belongs to another provider account or backend.
	clearACP := acp.LoadSessionRequiresFreshThread(startErr)
	// A provider can reject its native session after a directory change. Match
	// released-runtime rebinding: preserve the stored transcript through replay.
	if meta.WorktreeTransition != nil && meta.WorktreeTransition.NoticePending && ctx.Err() == nil &&
		errors.Is(startErr, acp.ErrLoadSessionFailed) {
		clearACP = true
	}
	prior := *meta
	if pinned && clearACP {
		// Discard the unusable native ID. A failed replay must retain the shutdown
		// checkpoint and accepted route for the next bounded attempt.
		prior.ACPSessionID = nil
	}
	restoredMeta, err := m.restoreResumeSnapshot(ctx, target, &prior, clearACP && !pinned)
	if err != nil {
		return nil, errors.Join(startErr, err)
	}
	if !clearACP {
		return nil, startErr
	}
	return m.resumeWithContextReplay(ctx, meta, &restoredMeta, startErr, pinned)
}

func (m *Manager) restoreResumeSnapshot(
	ctx context.Context, target string, prior *store.SessionMeta, clearACP bool,
) (store.SessionMeta, error) {
	path := store.SessionMetaFile(filepath.Join(m.homePaths.SessionsDir, target))
	restored, err := m.restoreFailedResumeStart(path, prior, clearACP)
	if err != nil {
		return store.SessionMeta{}, err
	}
	err = m.persistSessionCatalogFromMeta(ctx, &restored)
	return restored, err
}

func (m *Manager) resumeWithContextReplay(
	ctx context.Context,
	meta *store.SessionMeta,
	restoredMeta *store.SessionMeta,
	startErr error,
	pinned bool,
) (*Session, error) {
	m.resumeLogger(meta).Info(
		"session.resume.context_replay_fallback",
		"phase", "resume",
		"fallback_reason", resumeFallbackReason(startErr),
		"error", startErr,
	)

	fallbackSpec, err := m.prepareResumeStart(ctx, restoredMeta)
	if err != nil {
		return nil, errors.Join(startErr, err)
	}
	if pinned {
		// A fresh native thread still belongs to the route that accepted this turn.
		fallbackSpec.acceptedRoute = store.CloneSessionAcceptedRoute(restoredMeta.AcceptedRoute)
		if err := m.pinRestartRuntime(ctx, &fallbackSpec, restoredMeta.RestartBoundary); err != nil {
			return nil, errors.Join(startErr, err)
		}
	}
	fallbackSpec.resumeReplay = true
	fallbackSpec.resumeReplayReason = resumeFallbackReason(startErr)

	optionSource := captureResumeOptionSource(&fallbackSpec)
	session, err := m.startSession(ctx, &fallbackSpec)
	if err != nil {
		var restoreErr error
		if pinned {
			_, restoreErr = m.restoreResumeSnapshot(ctx, restoredMeta.ID, restoredMeta, false)
		}
		return nil, errors.Join(startErr, optionSource.guide(err), restoreErr)
	}
	return session, nil
}

// providerMismatchReplayReason marks a replay that replaced a provider thread owned by
// another provider account or backend (see acp.IsLoadSessionProviderMismatch).
const providerMismatchReplayReason = "load_session_provider_mismatch"

func resumeFallbackReason(err error) string {
	if errors.Is(err, acp.ErrAgentDoesNotSupportSession) {
		return "load_session_unsupported"
	}
	if acp.IsLoadSessionProviderMismatch(err) {
		return providerMismatchReplayReason
	}
	return "load_session_resource_missing"
}
