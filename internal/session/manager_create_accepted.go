package session

import (
	"context"
	"errors"
	"fmt"

	hookspkg "github.com/compozy/compozy/internal/hooks"
)

// CreateAccepted durably creates an active logical user session. The ACP
// process is intentionally left unbound until the first prompt supplies its
// runtime snapshot.
func (m *Manager) CreateAccepted(ctx context.Context, optsInput *CreateAcceptedOpts) (*Info, error) {
	opts := *optsInput

	if ctx == nil {
		return nil, errors.New("session: create accepted context is required")
	}
	defer m.trackSessionStartAdmission()()
	if err := m.checkSessionCreationAdmission(ctx); err != nil {
		return nil, err
	}
	if opts.Annotation != nil {
		opts.Session.deriveSelectsRuntime = true
	}
	spec, err := m.prepareCreateStart(ctx, &opts.Session)
	if err != nil {
		return nil, err
	}
	// A logical session has no ACP process yet. Catalog validation belongs to
	// the first runtime bind, where the concrete per-prompt selection is known.
	spec.deferRuntimeValidation = true
	spec.annotation = opts.Annotation
	spec.annotationIntent = opts.AnnotationIntent
	spec.childToolGrant = opts.ChildToolGrant
	accepted, err := m.acceptSessionStart(ctx, m.lifecycleCtx, &spec)
	if err != nil {
		return nil, err
	}
	if err := m.activateAcceptedLogicalSession(accepted); err != nil {
		return nil, err
	}
	if opts.ChildToolGrant != nil && opts.ChildToolGrant.Applied {
		m.invalidateSessionToolGrants()
	}
	return accepted.session.Info(), nil
}

func (m *Manager) activateAcceptedLogicalSession(accepted *acceptedSessionStart) (err error) {
	if accepted == nil || accepted.run == nil || accepted.session == nil {
		return errors.New("session: accepted logical session is required")
	}
	defer func() {
		if !accepted.cleanupPending {
			m.finishSessionStartRun(accepted.spec.sessionID, accepted.run, err)
		}
	}()

	ctx := accepted.run.ctx
	storage, err := m.openSessionStartRecorder(ctx, accepted.spec, accepted.storage)
	if err != nil {
		return m.discardLogicalSessionStart(accepted, fmt.Errorf(
			"session: open logical session event store for %q: %w",
			accepted.spec.sessionID,
			err,
		))
	}
	accepted.storage = storage
	accepted.session.setRecorder(storage.recorder)
	accepted.run.signalRecorderReady()
	if err := m.projectInputClearTraces(ctx, accepted.session); err != nil {
		return m.discardLogicalSessionStart(accepted, fmt.Errorf("session: project queue clear traces: %w", err))
	}

	runtime := accepted.runtime
	if err := m.prepareAcceptedSessionDefinition(ctx, accepted.spec, &runtime, m.now()); err != nil {
		return m.discardLogicalSessionStart(accepted, err)
	}
	accepted.runtime = runtime
	accepted.session.setAgentDefinition(runtime.agentDef, runtime.startupManifest)
	accepted.session.updateSoulSnapshot(accepted.spec.soulSnapshot, accepted.spec.parentSoulDigest, m.now())
	accepted.session.SetEffectivePermissions(string(m.startPermissions(
		startSpecPermissions(accepted.spec, runtime.agent.Permissions),
	)))
	if err := prepareStartCreationIdentityIfEnabled(accepted.spec, runtime.agent); err != nil {
		return m.discardLogicalSessionStart(accepted, err)
	}
	if err := finalizeStartCreationIdentityIfEnabled(accepted.spec, accepted.session); err != nil {
		return m.discardLogicalSessionStart(accepted, err)
	}
	if err := m.persistSessionLifecycleState(ctx, accepted.session, true); err != nil {
		return m.discardLogicalSessionStart(accepted, err)
	}
	// A derived child is committed (catalog row + identity + receipt) by the write above.
	m.recordSessionDerivedEvent(ctx, accepted.spec, accepted.session)
	if err := accepted.session.activateWithProcess(nil, m.now(), false, false); err != nil {
		return m.discardLogicalSessionStart(accepted, err)
	}
	if err := m.persistSessionLifecycleState(ctx, accepted.session, true); err != nil {
		return m.discardLogicalSessionStart(accepted, err)
	}

	if err := m.commitSessionStartActivation(ctx, accepted.session); err != nil {
		return m.discardLogicalSessionStart(accepted, err)
	}

	switch accepted.spec.postEvent {
	case hookspkg.HookSessionPostCreate:
		m.dispatchSessionPostCreate(ctx, accepted.session)
	case hookspkg.HookSessionPostResume:
		m.dispatchSessionPostResume(ctx, accepted.session)
	}
	if accepted.spec.resumeReplayBlock != "" {
		m.stageResumeReplay(accepted.spec.sessionID, accepted.spec.resumeReplayBlock)
	}

	m.notifyActivatedSession(ctx, accepted.session)
	if _, err := m.persistSessionPresence(ctx, accepted.session, m.now()); err != nil {
		m.sessionLogger(accepted.session).Warn(
			"session: persist logical session presence failed",
			"error",
			err,
		)
	}
	return nil
}

func (m *Manager) discardLogicalSessionStart(accepted *acceptedSessionStart, cause error) error {
	cleanupCtx, cancel := m.lifecycleCleanupContext()
	defer cancel()
	return m.discardAcceptedSessionStart(cleanupCtx, accepted, cause)
}
