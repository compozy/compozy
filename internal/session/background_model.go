package session

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"os"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/backgroundmodel"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/store"
)

// BackgroundLaunch contains the resolved identity for a single in-memory ACP session.
type BackgroundLaunch struct {
	firstTaskReady                    func() error
	firstTaskScope                    *acp.FirstTaskScope
	Started                           func(time.Duration)
	Agent                             config.ResolvedAgent
	ProfileID, WorkspaceID, SpawnRole string
}

func (launch *BackgroundLaunch) validRole() bool {
	return launch != nil && (launch.SpawnRole == SpawnRoleActionReview || launch.SpawnRole == SpawnRoleBackground)
}

// RunBackgroundModel uses the manager's driver without opening a session database or a transcript.
func (m *Manager) RunBackgroundModel(
	ctx context.Context, launch *BackgroundLaunch, prompt string,
) (raw []byte, terminal acp.AgentEvent, err error) {
	if !launch.validRole() {
		return nil, terminal, errors.New("session: invalid background role")
	}
	id, err := m.createSessionID("")
	if err != nil {
		return nil, terminal, err
	}
	turn, err := m.newPromptTurnID()
	if err != nil {
		return nil, terminal, err
	}
	dir, err := os.MkdirTemp("", "compozy-background-")
	if err != nil {
		return nil, terminal, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	agent := &launch.Agent
	child := &Session{
		ID: id, AgentName: agent.Name, Provider: agent.Provider, Model: agent.Model,
		ProfileID: launch.ProfileID, WorkspaceID: launch.WorkspaceID, CWD: dir, sessionDir: dir,
		EffectivePermissions: string(config.PermissionModeDenyAll),
		Lineage:              &store.SessionLineage{Kind: store.LineageKindSpawn, SpawnRole: launch.SpawnRole},
	}
	defer child.clearProviderSecretRedactions()
	opts, err := m.backgroundStartOpts(ctx, child, *agent)
	if err != nil {
		return nil, terminal, err
	}
	if launch.firstTaskReady != nil {
		if err := opts.RestrictFirstTask(launch.firstTaskScope); err != nil {
			return nil, terminal, err
		}
	}
	spec := &sessionStartSpec{
		sessionID:   id,
		agentName:   agent.Name,
		provider:    agent.Provider,
		startAction: launch.SpawnRole,
	}
	spec.workspace.ID = launch.WorkspaceID
	started := time.Now()
	proc, err := m.startAgentProcess(ctx, spec, opts)
	if proc != nil {
		defer func() { err = errors.Join(err, m.stopReplacedRuntime(child, proc, false)) }()
	}
	if err != nil {
		return nil, terminal, err
	}
	if proc == nil {
		return nil, terminal, errors.New("session: background process is missing")
	}
	if err := launch.confirmFirstTaskModel(proc, opts.PreferredModel); err != nil {
		return nil, terminal, err
	}
	if launch.Started != nil {
		launch.Started(time.Since(started))
	}
	if releaseProxy := m.trackActiveProviderProxyTurn(proc); releaseProxy != nil {
		defer releaseProxy()
	}
	events, err := m.driver.Prompt(ctx, proc, acp.PromptRequest{
		TurnID: turn, RunID: turn, Generation: 1, Model: agent.Model, Message: prompt,
	})
	if err != nil {
		return nil, terminal, err
	}
	raw, terminal, err = collectBackgroundOutput(ctx, events, turn)
	if launch.firstTaskReady != nil && err == nil {
		raw = []byte(redact.String(string(raw)))
	}
	if agent.Model == "" {
		agent.Model = currentACPModel(proc.CapsSnapshot().ConfigOptions)
	}
	return raw, terminal, err
}

func (launch *BackgroundLaunch) confirmFirstTaskModel(proc *AgentProcess, preferred string) error {
	if launch.firstTaskReady == nil {
		return nil
	}
	if currentACPModel(proc.CapsSnapshot().ConfigOptions) != preferred {
		return acp.ErrTriageUnsupported
	}
	return launch.firstTaskReady()
}

func (m *Manager) backgroundStartOpts(
	ctx context.Context,
	child *Session,
	agent config.ResolvedAgent,
) (acp.StartOpts, error) {
	provider := cmp.Or(agent.RuntimeProvider, agent.Provider)
	transport, err := m.resolveCatalogTransportModel(ctx, provider, RuntimeSelection{
		Provider: agent.Provider, Model: agent.Model, ReasoningEffort: agent.ReasoningEffort,
	}, modelCatalogExecutionContext(child.ProfileID, child.WorkspaceID))
	if err != nil {
		return acp.StartOpts{}, err
	}
	env := sessionStartEnvForProvider(os.Environ(), child, agent.EnvPolicy, agent.ReasoningEffort)
	opts := acp.StartOpts{
		CompozySessionID: child.ID, RuntimeGeneration: 1, AgentName: agent.Name, Command: agent.Command,
		ProfileID: child.ProfileID, WorkspaceID: child.WorkspaceID, Cwd: child.CWD,
		Env:            setSessionStartEnvValue(env, "COMPOZY_HOME", m.homePaths.HomeDir),
		PreferredModel: preferredACPModel(agent, true), ReasoningEffort: agent.ReasoningEffort,
		Permissions: config.PermissionModeDenyAll, InputOnly: true, IsolateProviderMCP: true, LeanEnvironment: true,
		ToolGateway: newProviderNativeToolGateway(m, child, RuntimeModeVerdictOnly, false),
	}
	if provider == runtimeProviderClaude && transport != "" {
		opts.PreferredModel = transport
	}
	if provider == cursorRuntimeProvider {
		opts.LaunchModelID = transport
	}
	opts, err = applyProviderRuntimeAdapter(agent, opts)
	if err != nil {
		return acp.StartOpts{}, err
	}
	opts, err = m.prepareProviderForStart(ctx, child, agent, opts)
	if err != nil {
		return acp.StartOpts{}, err
	}
	opts, err = m.applySessionProviderProxyRoute(ctx, agent, opts)
	if err != nil {
		return acp.StartOpts{}, err
	}
	opts, err = resolveProviderNativeCLI(agent, opts)
	if err != nil {
		return acp.StartOpts{}, err
	}
	return m.finalizeProviderProbeEnvForStart(child, agent, opts), nil
}

func collectBackgroundOutput(
	ctx context.Context,
	events <-chan acp.AgentEvent,
	turnID string,
) ([]byte, acp.AgentEvent, error) {
	var output bytes.Buffer
	var failure error
	var providerFailed bool
	incomplete := func() acp.AgentEvent {
		return acp.AgentEvent{TurnID: turnID, Timestamp: time.Now().UTC()}
	}
	for {
		select {
		case <-ctx.Done():
			return nil, incomplete(), ctx.Err()
		case event, ok := <-events:
			if !ok {
				return nil, incomplete(), errors.New("session: incomplete background response")
			}
			switch event.Type {
			case acp.EventTypeAgentMessage:
				if output.Len()+len(event.Text) > 1<<20 {
					failure = errors.New("session: background response exceeds one MiB")
				} else if failure == nil {
					output.WriteString(event.Text)
				}
			case acp.EventTypeError:
				providerFailed = true
			case acp.EventTypeToolCall, acp.EventTypeToolResult:
				failure = errors.New("session: background model failed or requested a tool")
			case acp.EventTypeDone:
				event.TurnID = turnID
				if providerFailed || event.PromptStopReason == acp.PromptStopReasonCancelled {
					return nil, event, errors.New("session: background model stopped before completion")
				}
				if event.PromptStopReason != acp.PromptStopReasonEndTurn {
					failure = errors.New("session: background model stopped before completion")
				}
				if failure != nil {
					return nil, event, errors.Join(backgroundmodel.ErrInvalidResponse, failure)
				}
				return output.Bytes(), event, nil
			}
		}
	}
}
