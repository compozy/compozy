package session

import (
	"context"
	"os"
	"runtime"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/providerenv"
	"github.com/compozy/compozy/internal/providerexec"
	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) sessionStartOpts(
	ctx context.Context,
	s *sessionStartSpec,
	session *Session,
	resolved compozyconfig.ResolvedAgent,
	mcpServers []compozyconfig.MCPServer,
) (acp.StartOpts, error) {
	env := sessionStartEnvForProvider(
		os.Environ(),
		session,
		resolved.EnvPolicy,
		strings.TrimSpace(s.reasoningEffort),
	)
	env = setSessionStartEnvValue(env, "COMPOZY_HOME", m.homePaths.HomeDir)
	env, forwardTraceParent := m.forwardProviderTelemetry(env, s.sessionID, resolved.Name)
	providerID := strings.TrimSpace(resolved.RuntimeProvider)
	if providerID == "" {
		providerID = strings.TrimSpace(resolved.Provider)
	}
	preferredModel := preferredACPModel(resolved, startModelSelectionIsExplicit(s, resolved))
	launchModelID := ""
	switch providerID {
	case runtimeProviderClaude:
		if transportModel := strings.TrimSpace(s.transportModel); transportModel != "" {
			preferredModel = transportModel
		}
	case cursorRuntimeProvider:
		launchModelID = strings.TrimSpace(s.transportModel)
	}
	shellWaitGuard := m.sessionCanRedirectShellWaits(s, resolved)
	opts := acp.StartOpts{
		PermissionPolicy:   m.startPermissionPolicy(s, session, resolved),
		AgentName:          resolved.Name,
		CompozySessionID:   s.sessionID,
		WorkspaceID:        s.workspace.ID,
		ProfileID:          s.profileID,
		RuntimeGeneration:  max(session.RuntimeGeneration, 1),
		Command:            resolved.Command,
		Cwd:                s.cwd,
		AdditionalDirs:     s.executionAdditionalDirs(ctx),
		Env:                env,
		MCPServers:         mcpServers,
		Permissions:        m.startPermissions(startSpecPermissions(s, resolved.Permissions)),
		SystemPrompt:       resolved.Prompt,
		PreferredModel:     preferredModel,
		LaunchModelID:      launchModelID,
		ReasoningEffort:    strings.TrimSpace(s.reasoningEffort),
		Speed:              s.speed,
		ACPOptions:         acp.CloneSessionConfigOptionSelections(s.acpOptions),
		ResumeSessionID:    s.acpSessionID,
		InputOnly:          IsInternalSpawnRole(store.NormalizeSessionLineage(s.sessionID, s.lineage).SpawnRole),
		ShellWaitGuard:     shellWaitGuard,
		ForwardTraceParent: forwardTraceParent,
		LeanEnvironment:    sessionLeanEnvironment(s.sessionType, resolved.LeanEnvironmentValue()),
		IsolateProviderMCP: sessionIsolatesProviderMCP(
			session.AgentDefinition().EffectiveKind(), resolved.LeanEnvironmentValue(),
		),
		ToolGateway: newProviderNativeToolGateway(m, session, s.runtimeMode, shellWaitGuard),
	}
	m.configureSessionMCPActivation(s.sessionID, &opts)
	if s.sessionType == SessionTypeTriage {
		session.checkInToolsStatus = s.checkInToolsStatus
		opts.SetExecutionPolicy(acp.ExecutionPolicyTriage)
		opts.Permissions = lowerLevel(opts.Permissions, compozyconfig.PermissionModeApproveReads)
		opts.CheckInTools = len(mcpServers) > 0
		opts.ShellWaitGuard = false
	}
	return applyProviderRuntimeAdapter(resolved, opts)
}

func (m *Manager) startPermissionPolicy(
	s *sessionStartSpec,
	session *Session,
	resolved compozyconfig.ResolvedAgent,
) *acp.StartPermissionPolicy {
	workspaceID, profileID := s.workspace.ID, s.profileID
	patterns := s.workspace.Config.Tools.Terminal.Patterns()
	policy := &acp.StartPermissionPolicy{
		RepeatGate: func(call acp.ProviderRepeatCall) bool { return m.providerRepeat(session, call) },
		InspectionPatterns: func(ctx context.Context) [][]string {
			if resolver, ok := m.workspace.(currentConfigResolver); ok && workspaceID != "" {
				resolved, err := resolveConfigForProfile(ctx, resolver, m.profileNames, workspaceID, profileID)
				if err != nil {
					return nil
				}
				return resolved.Config.Tools.Terminal.Patterns()
			}
			return patterns
		},
		Rules:        configuredPermissionRules(s.permissionRules),
		Denials:      session.permissionDenialsState(),
		EventHandler: m.permissionEventHandler(session),
		// Provider questions and tool approvals share one session operator.
		ElicitationAsker: m.elicitationAsker(
			s.sessionID,
			s.workspace.ID,
			s.profileID,
			resolved.Name,
			s.sessionType,
		),
	}
	if hooks, ok := m.hooks.Tools.(interface {
		RequiresToolGateway(hookspkg.SessionContext) bool
	}); ok {
		policy.RequireToolGateway = hooks.RequiresToolGateway(hookSessionContext(session))
	}
	// Attach the resumed Codex turn's run/sink before the async clarify accept
	// response is returned (#2170). Only Codex launches register the callback:
	// the ACP metadata already namespaces codex delivery, but a non-Codex adapter
	// must not be able to claim a synthetic turn by emitting that metadata.
	if isCodexResolvedProvider(resolved) {
		policy.AsyncElicitationResolved = m.asyncElicitationResolved(s.sessionID)
	}
	return policy
}

// isCodexResolvedProvider reports whether the resolved agent runs the Codex
// provider/runtime (builtin "codex" or a codex runtime provider) or launches
// the codex-acp bridge under a custom provider name. The async clarification
// metadata is emitted by codex-acp regardless of the configured provider label,
// so the launch command is the authoritative identity for renamed providers.
func isCodexResolvedProvider(resolved compozyconfig.ResolvedAgent) bool {
	if strings.EqualFold(strings.TrimSpace(resolved.Provider), runtimeProviderCodex) ||
		strings.EqualFold(strings.TrimSpace(resolved.RuntimeProvider), runtimeProviderCodex) {
		return true
	}
	return providerexec.IsCodexAgentBridge(resolved.Command)
}

func startModelSelectionIsExplicit(s *sessionStartSpec, resolved compozyconfig.ResolvedAgent) bool {
	if s != nil && strings.TrimSpace(s.model) != "" {
		return true
	}
	runtimeProvider := strings.TrimSpace(resolved.RuntimeProvider)
	if runtimeProvider == "" {
		runtimeProvider = strings.TrimSpace(resolved.Provider)
	}
	return runtimeProvider == cursorRuntimeProvider && strings.TrimSpace(resolved.Model) != ""
}

func startSpecPermissions(s *sessionStartSpec, fallback string) string {
	if s == nil || strings.TrimSpace(string(s.permissions)) == "" {
		return fallback
	}
	return string(s.permissions)
}

func sessionStartEnv(base []string, session *Session) []string {
	reasoningEffort := ""
	if session != nil {
		reasoningEffort = session.ReasoningEffort
	}
	return sessionStartEnvForProvider(
		base,
		session,
		compozyconfig.ProviderEnvPolicyFiltered,
		reasoningEffort,
	)
}

func sessionStartEnvForProvider(
	base []string,
	session *Session,
	envPolicy compozyconfig.ProviderEnvPolicy,
	reasoningEffort string,
) []string {
	env := procutil.FilteredDaemonEnv(base)
	if envPolicy == compozyconfig.ProviderEnvPolicyIsolated {
		env = procutil.IsolatedDaemonEnv(base)
	}
	identity := session.IdentityInfo()
	if identity == nil {
		return env
	}

	agentName := strings.TrimSpace(identity.AgentName)
	env = setSessionStartEnvValue(env, "COMPOZY_SESSION_ID", strings.TrimSpace(identity.ID))
	env = setSessionStartEnvValue(env, "COMPOZY_PROFILE_ID", identity.ProfileID)
	env = setSessionStartEnvValue(env, "COMPOZY_WORKSPACE_ID", identity.WorkspaceID)
	env = setSessionStartEnvValue(env, "COMPOZY_AGENT", agentName)
	env = setSessionStartEnvValue(env, "COMPOZY_AGENT_NAME", agentName)

	if effort := strings.TrimSpace(reasoningEffort); effort != "" {
		env = setSessionStartEnvValue(env, "COMPOZY_REASONING_EFFORT", effort)
	} else {
		env = unsetSessionStartEnvKeys(env, "COMPOZY_REASONING_EFFORT")
	}

	return env
}

func setSessionStartEnvValue(env []string, key string, value string) []string {
	trimmedKey := strings.TrimSpace(key)
	if trimmedKey == "" {
		return env
	}
	entry := trimmedKey + "=" + value
	for i, current := range env {
		existingKey, _, ok := strings.Cut(current, "=")
		if ok && sessionEnvironmentKey(existingKey) == sessionEnvironmentKey(trimmedKey) {
			env[i] = entry
			return env
		}
	}
	return append(env, entry)
}

func unsetSessionStartEnvKeys(env []string, keys ...string) []string {
	if len(env) == 0 || len(keys) == 0 {
		return env
	}

	blocked := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		trimmedKey := strings.TrimSpace(key)
		if trimmedKey != "" {
			blocked[sessionEnvironmentKey(trimmedKey)] = struct{}{}
		}
	}
	if len(blocked) == 0 {
		return env
	}

	filtered := make([]string, 0, len(env))
	for _, current := range env {
		existingKey, _, ok := strings.Cut(current, "=")
		if ok {
			if _, blockedKey := blocked[sessionEnvironmentKey(existingKey)]; blockedKey {
				continue
			}
		}
		filtered = append(filtered, current)
	}
	return filtered
}

func sessionEnvironmentKey(name string) string {
	if runtime.GOOS == providerOSWindows {
		return strings.ToUpper(name)
	}
	return name
}

// sessionIsolatesProviderMCP keeps an always-on agent's tool surface to what
// CompozyOS passes and governs. A long-lived agent otherwise inherits every MCP
// server and connector of the operator's own Claude setup, outside tool policy.
// An authored lean_environment decides instead: true is the wider lean mode,
// false opts back into the operator's environment.
func sessionIsolatesProviderMCP(agentKind string, authoredLean *bool) bool {
	return agentKind == compozyconfig.AgentKindAlwaysOn && authoredLean == nil
}

func sessionLeanEnvironment(sessionType Type, authored *bool) bool {
	if sessionType == SessionTypeSystem || sessionType == SessionTypeTriage {
		return true
	}
	return authored != nil && *authored
}

// forwardProviderTelemetry applies the operator's provider telemetry forwarding to env and reports whether the
// provider also gets the spawn's TRACEPARENT. It runs before agent-defined session_env and command assignments are
// applied, so agent OTEL_* values win.
func (m *Manager) forwardProviderTelemetry(env []string, sessionID, agentName string) ([]string, bool) {
	var forward []string
	if m.providerTelemetryEnv != nil {
		forward = m.providerTelemetryEnv()
	}
	return providerenv.ApplyTelemetryForwarding(env, forward, sessionID, agentName), len(forward) > 0
}
