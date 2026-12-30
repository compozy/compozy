package session

import (
	"context"
	"fmt"
	goruntime "runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/mcpbridge"
	"github.com/compozy/compozy/internal/providerexec"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/toolmeta"
	toolspkg "github.com/compozy/compozy/internal/tools"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

func (m *Manager) prepareSessionLaunch(
	ctx context.Context,
	spec *sessionStartSpec,
	session *Session,
	runtime *sessionStartRuntime,
	run *sessionStartRun,
) (acp.StartOpts, error) {
	startOpts, err := m.sessionStartOpts(ctx, spec, session, runtime.agent, runtime.mcpServers)
	if err != nil {
		return acp.StartOpts{}, startupFailure("session runtime adapter failed", err)
	}
	session.mu.Lock()
	session.commandsHandler = m.sessionStateHandler(session)
	session.mu.Unlock()
	startOpts.StartupManifest = runtime.startupManifest
	startOpts, err = m.prepareProviderForStart(ctx, session, runtime.agent, startOpts)
	if err != nil {
		return acp.StartOpts{}, startupFailure("session provider startup failed", err)
	}
	startOpts, err = m.applySessionProviderProxyRoute(ctx, runtime.agent.Provider, startOpts)
	if err != nil {
		return acp.StartOpts{}, startupFailure("session provider proxy route failed", err)
	}
	preHookCommand := strings.TrimSpace(startOpts.Command)
	preHookOpts := startOpts
	preHookOpts.MCPServers = slices.Clone(startOpts.MCPServers)
	startOpts, err = m.dispatchAgentPreStart(ctx, session, runtime.agent, startOpts)
	if err != nil {
		return acp.StartOpts{}, startupFailure("session pre-start hook failed", err)
	}
	if spec.sessionType == SessionTypeTriage && startOpts.Command != preHookCommand {
		return acp.StartOpts{}, acp.ErrTriageUnsupported
	}
	if err := validateInstanceLaunch(spec, preHookOpts, startOpts); err != nil {
		return acp.StartOpts{}, err
	}
	launchAgent := runtime.agent
	if strings.TrimSpace(startOpts.Command) != preHookCommand {
		launchAgent.CommandIsBuiltin = false
	}
	startOpts.Cwd, err = normalizeSessionLaunchCWD(spec, startOpts.Cwd)
	if err != nil {
		return acp.StartOpts{}, startupFailure("session pre-start hook cwd is invalid", err)
	}
	if err := validateCreatorLaunch(spec, startOpts.Permissions, startOpts.Cwd, startOpts.AdditionalDirs); err != nil {
		return acp.StartOpts{}, err
	}
	startOpts, err = resolveProviderNativeCLI(launchAgent, startOpts)
	if err != nil {
		return acp.StartOpts{}, startupFailure("session native provider startup failed", err)
	}
	startOpts, err = m.prepareRuntimeMCPStartup(ctx, spec, runtime, startOpts)
	if err != nil {
		return acp.StartOpts{}, startupFailure("session runtime MCP startup failed", err)
	}
	startOpts = m.finalizeProviderProbeEnvForStart(session, launchAgent, startOpts)
	startOpts = m.preparePiBridgeStartup(spec, session, runtime, startOpts)
	startOpts = m.prepareHostedMCPStartup(session, runtime, startOpts)
	m.constrainTriageLaunch(spec, runtime, &startOpts)
	startOpts.MCPServers = m.hostedMCPBudgetedServers(runtime.agent.Harness, startOpts)
	startOpts.MCPStartup = m.hostedMCPRetryHooks(spec, runtime, run, startOpts)

	if spec.resumeReplay || spec.resumeReplayBlock != "" {
		if err := m.prepareSessionReplay(ctx, spec, session, runtime, startOpts.Command); err != nil {
			return acp.StartOpts{}, err
		}
	}
	if err := m.commitSessionLaunchIdentity(ctx, spec, session, run, startOpts.Permissions); err != nil {
		return acp.StartOpts{}, err
	}
	// Native tool availability reads the effective permissions from the committed launch identity.
	if err := m.prepareActivationCatalog(ctx, session, runtime); err != nil {
		return acp.StartOpts{}, err
	}
	return startOpts, nil
}

// The previous process consumed its launch nonce. A retry must use the same policy and a fresh launch.
func (m *Manager) hostedMCPRetryHooks(
	spec *sessionStartSpec,
	runtime *sessionStartRuntime,
	run *sessionStartRun,
	opts acp.StartOpts,
) *acp.MCPStartupHooks {
	hooks := opts.MCPStartup.Value()
	index := acp.HostedMCPServerIndex(opts.MCPServers)
	if hooks.StartHTTP == nil || index < 0 {
		return opts.MCPStartup
	}
	hooks.Renew = func(ctx context.Context) ([]compozyconfig.MCPServer, error) {
		release, err := acquireSessionStartLaunchCommit(ctx, run)
		if err != nil {
			return nil, err
		}
		defer release()
		if err := context.Cause(ctx); err != nil {
			return nil, err
		}
		servers, err := m.sessionMCPServers(ctx, spec, runtime.agent, runtime.agentDef)
		if err != nil {
			return nil, err
		}
		fresh := acp.HostedMCPServerIndex(servers)
		if fresh < 0 {
			return nil, ErrHostedMCPUnavailable
		}
		// Preserve the other entries and their order after the pre-start hook.
		retry := opts
		retry.MCPServers = slices.Clone(opts.MCPServers)
		retry.MCPServers[index] = servers[fresh]
		return m.hostedMCPBudgetedServers(runtime.agent.Harness, retry), nil
	}
	return &hooks
}

func (m *Manager) commitSessionLaunchIdentity(
	ctx context.Context,
	spec *sessionStartSpec,
	session *Session,
	run *sessionStartRun,
	permissions compozyconfig.PermissionMode,
) error {
	releaseCommit, err := acquireSessionStartLaunchCommit(ctx, run)
	if err != nil {
		return fmt.Errorf("session: acquire launch commit for %q: %w", spec.sessionID, err)
	}
	defer releaseCommit()
	if err := context.Cause(ctx); err != nil {
		return err
	}
	session.SetEffectivePermissions(string(permissions))
	if err := finalizeStartCreationIdentityIfEnabled(spec, session); err != nil {
		return startupFailure("session creation identity changed", err)
	}
	if err := m.revalidateSessionWorktree(ctx, spec); err != nil {
		return startupFailure("session worktree binding changed", err)
	}
	if err := m.persistSessionLifecycleState(ctx, session, true); err != nil {
		m.sessionLogger(session).Warn("session.start.meta_write_failed", "phase", spec.startAction, "error", err)
		return fmt.Errorf(
			"session: persist %s launch identity for %q: %w",
			spec.startAction,
			spec.sessionID,
			err,
		)
	}
	return nil
}

type hostedHTTPLauncher interface {
	StartHostedMCPHTTP(context.Context, string, compozyconfig.MCPServer) (*mcpbridge.Bridge, error)
}

func (m *Manager) prepareHostedMCPStartup(
	session *Session,
	runtime *sessionStartRuntime,
	startOpts acp.StartOpts,
) acp.StartOpts {
	claude := providerexec.IsClaudeAgentBridge(startOpts.Command)
	if claude && m.hostedMCP != nil && len(runtime.mcpServers) > 0 {
		startOpts.ProviderConfig = claudeHostedProvider(startOpts.ProviderConfig, goruntime.GOOS)
	}
	// Only Claude over stdio is verified to consume list_changed. Other
	// transports reload at the turn boundary when the tool digest changes.
	reloadTools := !claude || (startOpts.ProviderConfig != nil && startOpts.ProviderConfig.SessionMCPOverHTTP())
	pi := runtime.agent.Harness == compozyconfig.ProviderHarnessPiACP
	required := claude || providerexec.IsCodexAgentBridge(startOpts.Command)
	gated := !pi && m.hostedMCP != nil && len(startOpts.MCPServers) > 0 &&
		(required || connectsToolsAtStart(startOpts.ProviderName))
	session.mu.Lock()
	// The bridge of Pi reports its own tools.
	session.startReportsHostedTools = pi || gated
	session.hostedMCPRequiresReload = m.hostedMCP != nil && len(runtime.mcpServers) > 0 && reloadTools
	session.hostedMCPDigest = ""
	session.directMCPDigest = ""
	if m.hostedMCP == nil {
		session.directMCPDigest = directMCPDigest(runtime.mcpServers)
	}
	session.mu.Unlock()
	if gated {
		gate := hostedMCPGate{
			required: required, reloadTools: reloadTools,
			agentName: startOpts.AgentName, provider: startOpts.ProviderName, command: startOpts.Command,
		}
		m.configureHostedHTTP(session, &gate, &startOpts)
		prompt, manifest := startOpts.SystemPrompt, startOpts.StartupManifest
		finalize := startOpts.FinalizeStartup
		startOpts.FinalizeStartup = func(ctx context.Context) (string, acp.StartupManifest, error) {
			if finalize != nil {
				var err error
				prompt, manifest, err = finalize(ctx)
				if err != nil {
					return prompt, manifest, err
				}
			}
			return prompt, manifest, m.awaitHostedMCPBind(ctx, session, gate)
		}
	}

	return startOpts
}

func (m *Manager) configureHostedHTTP(session *Session, gate *hostedMCPGate, opts *acp.StartOpts) {
	launcher, ok := m.hostedMCP.(hostedHTTPLauncher)
	if !ok || !gate.required {
		return
	}
	hooks := opts.MCPStartup.Value()
	activate := hooks.Activate
	hooks.Activate = func(ctx context.Context) error {
		// A new process can advertise different MCP capabilities.
		gate.direct = false
		if activate != nil {
			return activate(ctx)
		}
		return nil
	}
	hooks.StartHTTP = func(ctx context.Context, server compozyconfig.MCPServer) (*mcpbridge.Bridge, error) {
		if m.hostedHTTPRefusals.contains(gate.command) {
			return nil, nil
		}
		bridge, err := launcher.StartHostedMCPHTTP(ctx, session.ID, server)
		gate.direct = bridge != nil
		return bridge, err
	}
	opts.MCPStartup = &hooks
}

// On Windows, launch the hosted child directly so its bind does not depend
// on Claude Code spawning a second stdio process. The authenticated bridge
// completes the bind and initial tool projection before session/new.
func claudeHostedProvider(provider *compozyconfig.ProviderConfig, goos string) *compozyconfig.ProviderConfig {
	if goos != providerOSWindows || provider == nil || provider.SessionMCPTransport != "" ||
		provider.EffectiveHarness() != compozyconfig.ProviderHarnessACP {
		return provider
	}
	config := *provider
	config.SessionMCPTransport = compozyconfig.MCPServerTransportHTTP
	return &config
}

func usesHostedCatalog(provider, command string, triage bool) bool {
	name := compozyconfig.CanonicalProviderName(provider)
	return triage || name == "agy" || name == runtimeProviderCodex ||
		compozyconfig.IsNativeAgyACPCommand(command) || providerexec.IsCodexAgentBridge(command)
}

func (m *Manager) hostedMCPBudgetedServers(
	harness compozyconfig.ProviderHarness, opts acp.StartOpts,
) []compozyconfig.MCPServer {
	if m.hostedMCP == nil || harness == compozyconfig.ProviderHarnessPiACP {
		return opts.MCPServers
	}
	isClaude := providerexec.IsClaudeAgentBridge(opts.Command)
	catalog := usesHostedCatalog(
		opts.ProviderName,
		opts.Command,
		opts.ExecutionPolicyValue() == acp.ExecutionPolicyTriage,
	)
	if !catalog && (!isClaude || m.hostedMCPToolListThreshold <= 0) {
		return opts.MCPServers
	}
	index := acp.HostedMCPServerIndex(opts.MCPServers)
	if index < 0 {
		return opts.MCPServers
	}
	servers := slices.Clone(opts.MCPServers)
	args := slices.Clone(servers[index].Args)
	if catalog {
		args = append(args, toolmeta.HostedCatalogFlag)
	} else {
		args = append(args, toolmeta.HostedToolListThresholdFlag, strconv.Itoa(m.hostedMCPToolListThreshold))
	}
	servers[index].Args = args
	return servers
}

func (m *Manager) prepareSessionReplay(
	ctx context.Context,
	spec *sessionStartSpec,
	session *Session,
	runtime *sessionStartRuntime,
	command string,
) error {
	tools, err := concreteDelegationTools(runtime.agent, m.toolsetCatalog, m.toolUniverse)
	if err != nil {
		return startupFailure("session replay tool surface resolution failed", err)
	}
	historyAvailable := runtime.agent.SessionMCP && m.hostedMCP != nil &&
		slices.Contains(tools, toolspkg.ToolIDSessionHistory.String())
	meta := session.Meta()
	policy := store.NormalizeSessionLineage(meta.ID, meta.Lineage).PermissionPolicy.Thaw()
	if len(policy.Tools) > 0 {
		historyAvailable = historyAvailable && slices.Contains(policy.Tools, toolspkg.ToolIDSessionHistory.String())
	}
	options := rebuildReplayContext{
		workspace: &spec.workspace, historyAvailable: historyAvailable, reason: spec.resumeReplayReason,
		command: command,
	}
	if spec.resumeReplayBlock != "" {
		spec.resumeReplayBlock, spec.resumeReplayMessageCount, err = m.reboundResumeReplay(
			session, spec.resumeReplayBlock, options,
		)
	} else {
		spec.resumeReplayBlock, spec.resumeReplayMessageCount, err = m.buildResumeReplay(ctx, session, options)
	}
	if err != nil {
		return startupFailure("session replay preparation failed", err)
	}
	return nil
}

func normalizeSessionLaunchCWD(spec *sessionStartSpec, requested string) (string, error) {
	if spec == nil {
		return "", fmt.Errorf("session: start spec is required")
	}
	cwd, err := resolveContainedDirectory(spec.executionRoot(), requested)
	if err != nil {
		return "", fmt.Errorf("%w: pre-start hook cwd escapes execution root: %w", ErrValidation, err)
	}
	return cwd, nil
}

func (m *Manager) constrainTriageLaunch(
	spec *sessionStartSpec,
	runtime *sessionStartRuntime,
	startOpts *acp.StartOpts,
) {
	if spec.sessionType == SessionTypeTriage {
		startOpts.SetExecutionPolicy(acp.ExecutionPolicyTriage)
		startOpts.Permissions = lowerLevel(spec.permissions, compozyconfig.PermissionModeApproveReads)
		startOpts.MCPServers = slices.Clone(runtime.mcpServers)
		m.configureSessionMCPActivation(spec.sessionID, startOpts)
		startOpts.CheckInTools = len(runtime.mcpServers) > 0
	}
}
