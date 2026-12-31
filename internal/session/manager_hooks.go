package session

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/acp"

	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const (
	hookInputClassUserMessage = acp.EventTypeUserMessage
	hookInputClassSynthetic   = acp.EventTypeSyntheticReentry
	hookInputClassStartup     = "startup_prompt"

	hookMessageRoleAssistant = "assistant"

	hookMessageDeltaTypeFull    = "full"
	hookMessageDeltaTypeText    = "text"
	hookMessageDeltaTypeThought = "thought"
)

func newPromptTurnDispatchState(
	session *Session,
	turnID string,
	turnSource TurnSource,
	userMessage string,
) *promptTurnDispatchState {
	normalizedTurnSource := normalizeTurnSource(turnSource)
	if normalizedTurnSource == "" {
		normalizedTurnSource = TurnSourceUser
	}

	return &promptTurnDispatchState{
		session:     session,
		turnID:      strings.TrimSpace(turnID),
		turnSource:  normalizedTurnSource,
		inputClass:  inputClassForTurnSource(normalizedTurnSource),
		userMessage: userMessage,
	}
}

func newPromptRequestDispatchState(
	session *Session,
	req promptRequest,
	message string,
) *promptTurnDispatchState {
	state := newPromptTurnDispatchState(session, req.turnID, req.turnSource, message)
	state.runID = strings.TrimSpace(req.runID)
	state.quotaWait = req.quotaWaitValue().Clone()
	state.quotaInput = snapshotQuotaTurnInput(req, message)
	return state
}

func inputClassForTurnSource(source TurnSource) string {
	switch normalizeTurnSource(source) {
	case TurnSourceSynthetic:
		return hookInputClassSynthetic
	default:
		return hookInputClassUserMessage
	}
}

func (m *Manager) dispatchSessionPreCreate(ctx context.Context, opts *CreateOpts) (*CreateOpts, error) {
	if opts.Origin.Kind == "" {
		opts.Origin = workspaceaccess.OriginFromContext(ctx)
	}
	if m == nil {
		return opts, nil
	}

	request := hookspkg.SessionPreCreatePayload{
		Event:       hookspkg.HookSessionPreCreate,
		Timestamp:   m.now(),
		ProfileID:   normalizeCreateProfileID(opts.ProfileID),
		SessionName: strings.TrimSpace(opts.Name),
		SessionType: string(normalizeSessionType(opts.Type)),
		AgentName:   strings.TrimSpace(opts.AgentName),
		WorkspaceID: strings.TrimSpace(opts.Workspace),
		Workspace:   strings.TrimSpace(opts.WorkspacePath),
		State:       string(StateStarting),
	}
	if m.workspace != nil && m.hooks.Session != nil && opts.Scope != workspacepkg.ScopeUser {
		ref := request.WorkspaceID
		if ref == "" {
			ref = request.Workspace
		}
		if ref != "" && workspacepkg.ParseRef(ref).Kind != workspacepkg.RefUser {
			project, err := m.workspace.Get(ctx, ref)
			if err != nil && !errors.Is(err, workspacepkg.ErrWorkspaceNotFound) {
				return nil, fmt.Errorf("session: resolve the project for session.pre_create: %w", err)
			}
			request.RegisteredWorkspaceID = project.ID
		}
	}
	payload, err := m.hooks.session().DispatchSessionPreCreate(ctx, request)
	if err != nil {
		return nil, fmt.Errorf("session: dispatch session.pre_create: %w", err)
	}
	if err := validateProtectedPreCreateSessionType(request.SessionContext, payload.SessionContext); err != nil {
		return nil, fmt.Errorf("session: validate session.pre_create patch: %w", err)
	}

	next := opts
	next.Name = strings.TrimSpace(payload.SessionName)
	next.Type = normalizeSessionType(Type(strings.TrimSpace(payload.SessionType)))
	next.AgentName = strings.TrimSpace(payload.AgentName)

	workspaceID := strings.TrimSpace(payload.WorkspaceID)
	workspacePath := strings.TrimSpace(payload.Workspace)
	switch {
	case workspaceID != "" && workspacePath != "":
		return nil, errors.New("session: session.pre_create produced both workspace id and workspace path")
	case workspaceID != "":
		next.Workspace = workspaceID
		next.WorkspacePath = ""
	case workspacePath != "":
		next.Workspace = ""
		next.WorkspacePath = workspacePath
	default:
		next.Workspace = ""
		next.WorkspacePath = ""
	}

	return next, nil
}

func (m *Manager) dispatchSessionPreResume(ctx context.Context, meta *store.SessionMeta) (store.SessionMeta, error) {
	if meta == nil {
		return store.SessionMeta{}, errors.New("session: pre-resume metadata is required")
	}
	if m == nil {
		return *meta, nil
	}

	request := hookspkg.SessionPreResumePayload{
		Event:       hookspkg.HookSessionPreResume,
		Timestamp:   m.now(),
		ProfileID:   strings.TrimSpace(meta.ProfileID),
		SessionID:   strings.TrimSpace(meta.ID),
		SessionName: strings.TrimSpace(meta.Name),
		SessionType: string(normalizeSessionType(Type(meta.SessionType))),
		AgentName:   strings.TrimSpace(meta.AgentName),
		WorkspaceID: strings.TrimSpace(meta.WorkspaceID),
		SessionRuntimeContext: hookspkg.NewSessionRuntimeContext(
			meta.WorktreeIDValue(), derefString(meta.ACPSessionID),
		),
		State:     strings.TrimSpace(meta.State),
		CreatedAt: meta.CreatedAt,
		UpdatedAt: meta.UpdatedAt,
	}
	payload, err := m.hooks.session().DispatchSessionPreResume(ctx, request)
	if err != nil {
		return store.SessionMeta{}, fmt.Errorf("session: dispatch session.pre_resume: %w", err)
	}
	if err := validateImmutableSessionWorkspace(request.SessionContext, payload.SessionContext); err != nil {
		return store.SessionMeta{}, fmt.Errorf("session: validate session.pre_resume patch: %w", err)
	}
	if err := validateImmutableSessionType(request.SessionContext, payload.SessionContext); err != nil {
		return store.SessionMeta{}, fmt.Errorf("session: validate session.pre_resume patch: %w", err)
	}

	next := *meta
	next.Name = strings.TrimSpace(payload.SessionName)
	next.AgentName = strings.TrimSpace(payload.AgentName)
	next.SessionType = string(normalizeSessionType(Type(strings.TrimSpace(payload.SessionType))))
	return next, nil
}

func (m *Manager) dispatchSessionPostCreate(ctx context.Context, session *Session) {
	m.dispatchSessionLifecycleObservation(ctx, session, hookspkg.HookSessionPostCreate)
}

func (m *Manager) dispatchSessionPostResume(ctx context.Context, session *Session) {
	m.dispatchSessionLifecycleObservation(ctx, session, hookspkg.HookSessionPostResume)
}

func (m *Manager) dispatchSessionPreStop(ctx context.Context, session *Session, run *sessionStopRun) error {
	if m == nil || session == nil {
		return nil
	}
	var checkPatch func(context.Context, *Info) error
	if run != nil && run.guard != nil && run.guard.guardHookPatch {
		checkPatch = run.guard.check
		if err := checkPatch(ctx, session.Info()); err != nil {
			return err
		}
	}
	ctx = hookDispatchContext(ctx, m, session)

	patched, err := m.dispatchPreStopContext(ctx, hookSessionContext(session))
	if err != nil {
		return err
	}
	return session.applyHookSessionContext(ctx, patched, m.now(), checkPatch)
}

func (m *Manager) dispatchPreStopContext(
	ctx context.Context, session hookspkg.SessionContext,
) (hookspkg.SessionContext, error) {
	payload, err := m.hooks.session().DispatchSessionPreStop(ctx, hookspkg.SessionLifecyclePayload{
		Event: hookspkg.HookSessionPreStop, Timestamp: m.now(), SessionContext: session,
	})
	if err != nil {
		return hookspkg.SessionContext{}, fmt.Errorf("session: dispatch session.pre_stop: %w", err)
	}
	if err := validateImmutableSessionWorkspace(session, payload.SessionContext); err != nil {
		return hookspkg.SessionContext{}, fmt.Errorf("session: validate session.pre_stop patch: %w", err)
	}
	if err := validateImmutableSessionType(session, payload.SessionContext); err != nil {
		return hookspkg.SessionContext{}, fmt.Errorf("session: validate session.pre_stop patch: %w", err)
	}
	return payload.SessionContext, nil
}

// dispatchRecoveredPreStop runs the hook for a new stop of a session that has no live process or recorder.
// The guard runs before the hook and again before its patch, as for a live session.
// Agent replacement owns its source and admitted the change before.
func (m *Manager) dispatchRecoveredPreStop(ctx context.Context, meta *store.SessionMeta, guard *stopGuard) error {
	if meta.State != string(StateActive) || guard != nil && guard.settleUnbound {
		return nil
	}
	check := func(latest *store.SessionMeta) error {
		if guard == nil || !guard.guardHookPatch {
			return nil
		}
		return guard.check(ctx, sessionInfoFromMeta(latest))
	}
	if err := check(meta); err != nil {
		return err
	}
	patched, err := m.dispatchPreStopContext(ctx, hookSessionContextFromInfo(m.sessionInfoFromMeta(ctx, meta)))
	if err != nil {
		return err
	}
	name, agent := strings.TrimSpace(patched.SessionName), strings.TrimSpace(patched.AgentName)
	if name == strings.TrimSpace(meta.Name) && agent == strings.TrimSpace(meta.AgentName) {
		return nil
	}
	// Reparent and take-over change the metadata without the conversation lock.
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	current, err := m.readMetaWithContext(ctx, meta.ID)
	if err != nil {
		return err
	}
	if err := check(&current); err != nil {
		return err
	}
	if _, err := m.renameStoredSession(ctx, &current, name, agent); err != nil {
		return fmt.Errorf("session: persist session.pre_stop patch: %w", err)
	}
	*meta = current
	return nil
}

func (m *Manager) dispatchSessionPostStop(ctx context.Context, session *Session) {
	if session == nil {
		return
	}
	session.postStopOnce.Do(func() {
		m.dispatchSessionLifecycleObservation(ctx, session, hookspkg.HookSessionPostStop)
	})
}

func (m *Manager) dispatchSessionLifecycleObservation(ctx context.Context, session *Session, event hookspkg.HookEvent) {
	if m == nil || session == nil {
		return
	}
	ctx = m.postLifecycleHookContext(ctx, session)

	payload := hookSessionLifecyclePayload(session, event, m.now())
	var err error
	lifecycleHooks := m.hooks.session()
	switch event {
	case hookspkg.HookSessionPostCreate:
		_, err = lifecycleHooks.DispatchSessionPostCreate(ctx, payload)
	case hookspkg.HookSessionPostResume:
		_, err = lifecycleHooks.DispatchSessionPostResume(ctx, payload)
	case hookspkg.HookSessionPostStop:
		_, err = lifecycleHooks.DispatchSessionPostStop(ctx, payload)
	default:
		return
	}
	if err != nil {
		m.warnHookDispatch(ctx, session, event, err)
	}
}

func (m *Manager) hookLifecycleContext(ctx context.Context) context.Context {
	if ctx == nil {
		return m.fallbackLifecycleContext()
	}
	return ctx
}

func (m *Manager) fallbackLifecycleContext() context.Context {
	return m.lifecycleCtx
}

func (m *Manager) postLifecycleHookContext(ctx context.Context, session *Session) context.Context {
	if ctx == nil {
		return hookDispatchContext(m.fallbackLifecycleContext(), m, session)
	}
	ctx = context.WithoutCancel(ctx)
	return hookDispatchContext(ctx, m, session)
}
