package daemon

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/compozy/compozy/internal/agentinstance"
	compozyconfig "github.com/compozy/compozy/internal/config"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type nativeToolPolicyResolverDeps struct {
	ApprovalGrants     toolspkg.ApprovalGrantStore
	ApprovalProjection mcpProjectionGrantReader
	Config             *compozyconfig.Config
	Sessions           nativeToolPolicySessionReader
	WorkspaceResolver  nativeToolPolicyWorkspaceResolver
	ProfileNames       session.ProfileNameResolver
	AgentResolver      nativeToolPolicyAgentResolver
	ExtensionRegistry  *extensionpkg.Registry
	ApprovalAvailable  bool
	MCPSourceGrants    nativeToolPolicyMCPSourceGrants
	MCPResourceNames   func() map[string]string
}

// nativeToolPolicyMCPSourceGrants lists MCP sources the operator authorized for one resolved scope.
type nativeToolPolicyMCPSourceGrants func(context.Context, toolspkg.Scope) ([]toolspkg.SourceGrant, error)

type nativeToolPolicySessionReader interface {
	Status(ctx context.Context, id string) (*session.Info, error)
}

type nativeToolPolicyWorkspaceResolver interface {
	ResolveAgentConfig(ctx context.Context, workspaceRef, profileName string) (workspacepkg.ResolvedAgentConfig, error)
}

type nativeToolPolicyAgentResolver interface {
	ResolvePolicyAgent(
		ctx context.Context,
		name string,
		resolved *workspacepkg.ResolvedAgentConfig,
	) (compozyconfig.AgentDef, error)
}

type nativeToolPolicyResolver struct {
	scopeTools               func(context.Context, toolspkg.Scope, toolspkg.PolicyInputs) ([]toolspkg.ToolView, error)
	readFence                func() sessionMCPReadFence
	authorityMu              sync.Mutex
	authorityCache           map[authorityPolicyKey]authorityPolicyValue
	projectionDefinitions    map[projectionDefinitionKey]projectionDefinition
	observedHeartbeats       map[string]cachedObservedHeartbeat
	heartbeatCatalogRevision func() int64
	toolGrants               store.SessionToolGrantStore
	approvalGrants           toolspkg.ApprovalGrantStore
	approvalProjection       mcpProjectionGrantReader
	instanceCallers          agentinstance.CallerReader
	cfg                      *compozyconfig.Config
	activeConfig             func() *compozyconfig.Config // Overrides cfg when the daemon can apply a new one.
	sessions                 nativeToolPolicySessionReader
	workspaceResolver        nativeToolPolicyWorkspaceResolver
	profileNames             session.ProfileNameResolver
	agentResolver            nativeToolPolicyAgentResolver
	extensionRegistry        *extensionpkg.Registry
	approvalAvailable        bool
	mcpSourceGrants          nativeToolPolicyMCPSourceGrants
	mcpResourceNames         func() map[string]string
}

var _ toolspkg.PolicyInputResolver = (*nativeToolPolicyResolver)(nil)

func newNativeToolPolicyResolver(deps nativeToolPolicyResolverDeps) (*nativeToolPolicyResolver, error) {
	if deps.Config == nil {
		return nil, errors.New("daemon: native tool policy config is required")
	}
	return &nativeToolPolicyResolver{
		cfg:                deps.Config,
		approvalGrants:     deps.ApprovalGrants,
		approvalProjection: deps.ApprovalProjection,
		sessions:           deps.Sessions,
		workspaceResolver:  deps.WorkspaceResolver,
		profileNames:       deps.ProfileNames,
		agentResolver:      deps.AgentResolver,
		extensionRegistry:  deps.ExtensionRegistry,
		approvalAvailable:  deps.ApprovalAvailable,
		mcpSourceGrants:    deps.MCPSourceGrants,
		mcpResourceNames:   deps.MCPResourceNames,
	}, nil
}

func newNativeToolPolicyResolverForBoot(state *bootState) (*nativeToolPolicyResolver, error) {
	var workspaceResolver nativeToolPolicyWorkspaceResolver
	if state.workspaceResolver != nil {
		workspaceResolver = state.workspaceResolver
	}
	resolver, err := newNativeToolPolicyResolver(nativeToolPolicyResolverDeps{
		Config:             &state.cfg,
		ApprovalGrants:     state.deps.ApprovalGrants,
		ApprovalProjection: state.approvalProjection,
		Sessions:           state.sessions,
		WorkspaceResolver:  workspaceResolver,
		ProfileNames:       state.profiles,
		AgentResolver: agentCatalogDependency(state.agentCatalog, agentSidecarCatalogs{
			soul:      state.soulCatalog,
			heartbeat: state.heartbeatCatalog,
		}),
		ExtensionRegistry: extensionRegistryDependency(state.registry),
		ApprovalAvailable: true,
		MCPSourceGrants: func(ctx context.Context, scope toolspkg.Scope) ([]toolspkg.SourceGrant, error) {
			return operatorConsentedSourceGrants(ctx, state, scope)
		},
		MCPResourceNames: func() map[string]string { return mcpResourceLogicalNames(state) },
	})
	if err != nil {
		return nil, err
	}
	if grants, ok := state.registry.(store.SessionToolGrantStore); ok {
		resolver.toolGrants = grants
	}
	resolver.activeConfig = state.currentConfig
	resolver.readFence = state.sessionMCPReadFence
	resolver.heartbeatCatalogRevision = state.heartbeatCatalog.Revision
	if provider, ok := state.registry.(instanceRepositoryProvider); ok {
		resolver.instanceCallers = provider.Instances()
	}
	return resolver, nil
}

func (r *nativeToolPolicyResolver) Resolve(ctx context.Context, scope toolspkg.Scope) (toolspkg.PolicyInputs, error) {
	if r == nil || r.cfg == nil {
		return toolspkg.PolicyInputs{}, errors.New("daemon: native tool policy resolver is not configured")
	}
	ctx = r.PolicyReadContext(ctx, false)
	resolvedScope := normalizeToolPolicyScope(scope)
	info, err := r.sessionInfo(ctx, resolvedScope.SessionID)
	if err != nil {
		return toolspkg.PolicyInputs{}, err
	}
	if info != nil {
		resolvedScope = fillToolPolicyScopeFromSession(resolvedScope, info)
	}
	resolvedWorkspace, cfg, err := r.resolveWorkspaceConfig(ctx, resolvedScope)
	if err != nil {
		return toolspkg.PolicyInputs{}, err
	}
	inputs, err := nativeToolPolicyInputs(cfg)
	if err != nil {
		return toolspkg.PolicyInputs{}, err
	}
	inputs.ApprovalAvailable = r.approvalAvailable
	if r.mcpResourceNames != nil {
		inputs.MCPResourceNames = r.mcpResourceNames()
	}
	if err := r.applyScopedSourceGrants(ctx, &inputs, resolvedScope, resolvedWorkspace); err != nil {
		return toolspkg.PolicyInputs{}, err
	}
	if err := r.applyInstanceToolPolicy(ctx, &inputs, info); err != nil {
		return toolspkg.PolicyInputs{}, err
	}
	if err := r.applyEffectiveSessionToolPolicy(ctx, &inputs, info); err != nil {
		return toolspkg.PolicyInputs{}, err
	}
	if err := r.applySessionToolGrants(ctx, &inputs, info); err != nil {
		return toolspkg.PolicyInputs{}, err
	}
	if resolvedScope.AgentName != "" &&
		workspaceaccess.ActorKind(resolvedScope.ActorKind) != workspaceaccess.ActorDaemon {
		if err := r.applyAgentToolPolicy(ctx, &inputs, resolvedScope.AgentName, resolvedWorkspace, cfg); err != nil {
			if retainMissingAgentPolicy(&inputs, info, err) {
				applySessionPermissionLevel(&inputs, info)
				return inputs, nil
			}
			return toolspkg.PolicyInputs{}, err
		}
	}
	if err := r.applyResolvedMCPReadAuthority(ctx, &inputs, info, resolvedScope, resolvedWorkspace, cfg); err != nil {
		return inputs, err
	}
	applySessionPermissionLevel(&inputs, info)
	if info != nil && info.Type == session.SessionTypeTriage {
		if err := r.resolveCheckInPolicy(ctx, &inputs, info, resolvedScope, resolvedWorkspace, cfg); err != nil {
			return inputs, err
		}
	}
	return inputs, nil
}

// applySessionPermissionLevel decides native tools at the level the session
// actually runs at, which the provider gate also uses: an always-on default, a
// narrowed delegation, or a degraded auto. Without it an undeclared always-on
// agent would run native tools at the global mode while its provider asks at
// approve-edits. Triage keeps its read-only level.
func applySessionPermissionLevel(inputs *toolspkg.PolicyInputs, info *session.Info) {
	if info == nil || info.Type == session.SessionTypeTriage {
		return
	}
	if mode := strings.TrimSpace(info.EffectivePermissions); mode != "" {
		inputs.SystemPermissionMode = nativeToolPermissionMode(compozyconfig.PermissionMode(mode))
	}
}

func (r *nativeToolPolicyResolver) applyMCPSourceGrants(
	ctx context.Context,
	inputs *toolspkg.PolicyInputs,
	scope toolspkg.Scope,
) error {
	if r.mcpSourceGrants == nil {
		return nil
	}
	grants, err := r.mcpSourceGrants(ctx, scope)
	if err != nil {
		return err
	}
	for _, grant := range grants {
		if !sourceGrantExists(inputs.AllowSources, grant) {
			inputs.AllowSources = append(inputs.AllowSources, grant)
		}
	}
	return nil
}

func (r *nativeToolPolicyResolver) applyBundledExtensionTrust(inputs *toolspkg.PolicyInputs) error {
	if r == nil || r.extensionRegistry == nil {
		return nil
	}
	names, err := r.extensionRegistry.EnabledBundledNames()
	if err != nil {
		return fmt.Errorf("daemon: list bundled extension tool policy sources: %w", err)
	}
	for _, name := range names {
		if err := grantTrustedExtensionSource(inputs, name, "bundled_extension_source"); err != nil {
			return fmt.Errorf("daemon: bundled extension source %q: %w", name, err)
		}
	}
	return nil
}

func (r *nativeToolPolicyResolver) applyDevelopmentExtensionTrust(
	inputs *toolspkg.PolicyInputs,
	workspaceID string,
) error {
	if r == nil || r.extensionRegistry == nil || strings.TrimSpace(workspaceID) == "" {
		return nil
	}
	names, err := r.extensionRegistry.DevLinkNamesForWorkspace(workspaceID)
	if err != nil {
		return fmt.Errorf("daemon: list development extension tool policy sources: %w", err)
	}
	for _, name := range names {
		if err := grantTrustedExtensionSource(inputs, name, "development_extension_source"); err != nil {
			return fmt.Errorf("daemon: development extension source %q: %w", name, err)
		}
	}
	return nil
}

func grantTrustedExtensionSource(
	inputs *toolspkg.PolicyInputs,
	name string,
	field string,
) error {
	grant := toolspkg.SourceGrant{
		Kind:  toolspkg.SourceExtension,
		Owner: strings.TrimSpace(name),
	}
	if err := grant.Validate(field); err != nil {
		return err
	}
	if !sourceGrantExists(inputs.TrustedSources, grant) {
		inputs.TrustedSources = append(inputs.TrustedSources, grant)
	}
	if !sourceGrantExists(inputs.AllowSources, grant) {
		inputs.AllowSources = append(inputs.AllowSources, grant)
	}
	return nil
}

func sourceGrantExists(grants []toolspkg.SourceGrant, target toolspkg.SourceGrant) bool {
	return slices.Contains(grants, target)
}

func applyLoopExtensionOwnerGrant(
	ctx context.Context,
	inputs *toolspkg.PolicyInputs,
	scope toolspkg.Scope,
) error {
	if workspaceaccess.ActorKind(scope.ActorKind) != workspaceaccess.ActorDaemon {
		return nil
	}
	owner := toolspkg.TrustedExtensionOwner(ctx)
	if owner == "" {
		return nil
	}
	grant := toolspkg.SourceGrant{Kind: toolspkg.SourceExtension, Owner: owner}
	if err := grant.Validate("loop_extension_owner"); err != nil {
		return err
	}
	if !sourceGrantExists(inputs.AllowSources, grant) {
		inputs.AllowSources = append(inputs.AllowSources, grant)
	}
	return nil
}

func (r *nativeToolPolicyResolver) sessionInfo(
	ctx context.Context,
	sessionID string,
) (*session.Info, error) {
	if strings.TrimSpace(sessionID) == "" || r.sessions == nil {
		return nil, nil
	}
	var info *session.Info
	var err error
	if reader, ok := r.sessions.(interface {
		StoredStatus(context.Context, string) (*session.Info, error)
	}); ok {
		info, err = reader.StoredStatus(ctx, sessionID)
	} else {
		info, err = r.sessions.Status(ctx, sessionID)
	}
	if err == nil || errors.Is(err, session.ErrSessionNotFound) {
		if build, ok := ctx.Value(projectionPolicyBuildKey{}).(*projectionPolicyBuild); ok {
			build.checkSession(sessionID, info)
		}
		return info, nil
	}
	return nil, fmt.Errorf("daemon: resolve session tool policy %q: %w", sessionID, err)
}

// applyAgentToolPolicy applies resolved agent restrictions and an explicitly configured permission mode.
func (r *nativeToolPolicyResolver) applyAgentToolPolicy(
	ctx context.Context,
	inputs *toolspkg.PolicyInputs,
	agentName string,
	resolvedWorkspace *workspacepkg.ResolvedAgentConfig,
	cfg *compozyconfig.Config,
) error {
	agent, err := r.resolveAgent(ctx, agentName, resolvedWorkspace)
	if err != nil {
		return err
	}
	// Spawn authority can be evaluated before the session has a provider.
	agent = cfg.ApplyAgentOverride(agent)
	policy, err := agentToolPolicy(agent)
	if err != nil {
		return err
	}
	permissions := cmp.Or(compozyconfig.PermissionMode(strings.TrimSpace(agent.Permissions)), cfg.Permissions.Mode)
	if permissions != "" {
		if err := permissions.Validate("agent.permissions"); err != nil {
			return fmt.Errorf("daemon: resolve agent tool policy %q: %w", agentName, err)
		}
		inputs.SystemPermissionMode = nativeToolPermissionMode(permissions)
	}
	inputs.Agent = policy
	return nil
}

// resolveAgent uses the policy catalog when available and otherwise resolves from the workspace snapshot.
func (r *nativeToolPolicyResolver) resolveAgent(
	ctx context.Context,
	agentName string,
	resolvedWorkspace *workspacepkg.ResolvedAgentConfig,
) (compozyconfig.AgentDef, error) {
	if r.agentResolver != nil {
		agent, err := r.agentResolver.ResolvePolicyAgent(ctx, agentName, resolvedWorkspace)
		if err != nil {
			return compozyconfig.AgentDef{}, fmt.Errorf("daemon: resolve agent tool policy %q: %w", agentName, err)
		}
		return agent, nil
	}
	agent, err := resolvePolicyAgentFromWorkspaceSnapshot(agentName, resolvedWorkspace)
	if err != nil {
		return compozyconfig.AgentDef{}, fmt.Errorf("daemon: resolve agent tool policy %q: %w", agentName, err)
	}
	return agent, nil
}

func agentToolPolicy(agent compozyconfig.AgentDef) (toolspkg.AgentToolPolicy, error) {
	tools, err := toolspkg.ParseToolPatterns(agent.Tools)
	if err != nil {
		return toolspkg.AgentToolPolicy{}, fmt.Errorf("daemon: agent %q tools: %w", agent.Name, err)
	}
	denyTools, err := toolspkg.ParseToolPatterns(agent.DenyTools)
	if err != nil {
		return toolspkg.AgentToolPolicy{}, fmt.Errorf("daemon: agent %q deny_tools: %w", agent.Name, err)
	}
	toolsets, err := parseAgentToolsets(agent)
	if err != nil {
		return toolspkg.AgentToolPolicy{}, err
	}
	return toolspkg.AgentToolPolicy{
		Enforced:  len(agent.Tools) > 0 || len(agent.Toolsets) > 0,
		Tools:     tools,
		Toolsets:  toolsets,
		DenyTools: denyTools,
	}, nil
}

func parseAgentToolsets(agent compozyconfig.AgentDef) ([]toolspkg.ToolsetID, error) {
	toolsets := make([]toolspkg.ToolsetID, 0, len(agent.Toolsets))
	for i, raw := range agent.Toolsets {
		id := toolspkg.ToolsetID(strings.TrimSpace(raw))
		if err := id.Validate(); err != nil {
			return nil, fmt.Errorf("daemon: agent %q toolsets[%d]: %w", agent.Name, i, err)
		}
		toolsets = append(toolsets, id)
	}
	return toolsets, nil
}

func applySessionToolPolicy(inputs *toolspkg.PolicyInputs, info *session.Info) error {
	if info == nil {
		return nil
	}
	inputs.AlwaysOnLineage = inputs.AlwaysOnLineage || info.InstanceID != ""
	if info.Type == session.SessionTypeTriage {
		inputs.CheckIn = &toolspkg.CheckInPolicy{}
		inputs.ApprovalAvailable = false
		inputs.SystemPermissionMode = toolspkg.PermissionModeApproveReads
		return nil
	}
	switch info.Type {
	case session.SessionTypeSpawned, session.SessionTypeCoordinator:
	default:
		return nil
	}
	lineage := store.NormalizeSessionLineage(info.ID, info.Lineage)
	if lineage == nil {
		return nil
	}
	return applyConcreteSessionToolPolicy(inputs, info.ID, lineage.PermissionPolicy)
}

func applyConcreteSessionToolPolicy(
	inputs *toolspkg.PolicyInputs,
	sessionID string,
	ceiling store.SessionPermissionPolicy,
) error {
	policy := store.NormalizeSessionPermissionPolicy(ceiling)
	ids := make([]toolspkg.ToolID, 0, len(policy.Tools))
	for i, raw := range policy.Tools {
		id := toolspkg.ToolID(strings.TrimSpace(raw))
		if err := id.Validate(); err != nil {
			return fmt.Errorf("daemon: session %q lineage tools[%d]: %w", sessionID, i, err)
		}
		ids = append(ids, id)
	}
	inputs.Session = toolspkg.SessionToolPolicy{
		Enforced:          true,
		Tools:             ids,
		MCPServers:        append([]string(nil), policy.MCPServers...),
		MCPByServer:       true,
		ExtensionsInherit: policy.ToolsMode == store.PermissionInherit,
	}
	return nil
}

func (r *nativeToolPolicyResolver) applyInstanceToolPolicy(
	ctx context.Context,
	inputs *toolspkg.PolicyInputs,
	info *session.Info,
) error {
	if info != nil && r.instanceCallers != nil {
		caller, err := r.projectionInstanceCaller(ctx, info.ID)
		if err != nil {
			return err
		}
		if caller.InstanceID != "" {
			inputs.AlwaysOnLineage = true
			if err := applyConcreteSessionToolPolicy(inputs, info.ID, caller.PermissionPolicy); err != nil {
				return err
			}
			// The instance ceiling names the agent's MCP servers, never their dynamic tool IDs, so a
			// listed server admits its tools unless the ceiling lists specific tools of that server.
			inputs.Session.MCPByServer = true
		}
	}
	return nil
}

func retainMissingAgentPolicy(inputs *toolspkg.PolicyInputs, info *session.Info, err error) bool {
	return inputs.Session.Enforced && info != nil && info.Lineage != nil &&
		errors.Is(err, workspacepkg.ErrAgentNotAvailable)
}
