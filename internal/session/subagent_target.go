package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/diagnosticcontract"
	"github.com/compozy/compozy/internal/modelcatalog"
	"github.com/compozy/compozy/internal/providers"
	speedpkg "github.com/compozy/compozy/internal/speed"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

const subagentProviderUnavailable = "provider_unavailable"

// PermissionLimit returns the caller's mode, or the child's configured level in an instance lineage.
func (r managerSubagentRuntime) PermissionLimit(
	ctx context.Context,
	parent *Info,
	requested SubagentTarget,
) (SubagentPermissionLimit, error) {
	return r.m.SubagentPermissionLimit(ctx, parent, requested)
}

// SubagentPermissionLimit resolves the limit for one delegation from parent to the requested target.
func (m *Manager) SubagentPermissionLimit(
	ctx context.Context,
	parent *Info,
	requested SubagentTarget,
) (SubagentPermissionLimit, error) {
	inherited := SubagentPermissionLimit{Mode: permissionMode(parent)}
	if m.instanceCeiling == nil {
		return inherited, nil
	}
	ceiling, err := m.instanceCeiling(ctx, parent.ID, "")
	if err != nil || ceiling == nil {
		return inherited, err
	}
	// Only the child's definition sets its level, so this skips the provider probes Resolve runs.
	workspace, err := m.resolveResumeWorkspace(
		ctx,
		&store.SessionMeta{WorkspaceID: parent.WorkspaceID, ProfileID: parent.ProfileID},
	)
	if err != nil {
		return SubagentPermissionLimit{}, err
	}
	// A pinned request resolves through its own pin, exactly like Resolve, so the
	// preflight cannot fail on a parent provider the pin never uses.
	inheritedTarget := subagentInherited(parent)
	if requested.RuntimePolicy == RuntimePolicyPinned {
		inheritedTarget = SubagentTarget{}
	}
	resolved, _, err := m.resolveSubagentAgent(&workspace, inheritedTarget, requested)
	if err != nil {
		if errors.Is(err, compozyconfig.ErrAgentProviderRequired) ||
			errors.Is(err, compozyconfig.ErrRuntimeModelRequired) {
			return inherited, nil
		}
		return SubagentPermissionLimit{}, err
	}
	return SubagentPermissionLimit{Mode: m.startPermissions(resolved.Permissions), ChildOwnsLevel: true}, nil
}

func (r managerSubagentRuntime) Resolve(
	ctx context.Context,
	parent *Info,
	requested SubagentTarget,
) (SubagentTarget, error) {
	_, err := r.m.requireWorkspaceResolver()
	if err != nil {
		return SubagentTarget{}, err
	}
	workspace, err := r.m.resolveResumeWorkspace(
		ctx,
		&store.SessionMeta{WorkspaceID: parent.WorkspaceID, ProfileID: parent.ProfileID},
	)
	if err != nil {
		return SubagentTarget{}, err
	}
	if requested.RuntimePolicy == RuntimePolicyPinned {
		return r.resolvePinned(ctx, &workspace, requested)
	}
	return r.resolveInherited(ctx, &workspace, parent, requested)
}

func (r managerSubagentRuntime) resolvePinned(
	ctx context.Context,
	workspace *workspacepkg.ResolvedWorkspace,
	requested SubagentTarget,
) (SubagentTarget, error) {
	resolved, _, err := r.m.resolveSubagentAgent(workspace, SubagentTarget{}, requested)
	if err != nil {
		// A pin with no provider, or a pinned provider that cannot resolve a model,
		// is an unpinned runtime: the caller asked for the configured runtime and
		// there is none, which is not the provider being unavailable.
		if errors.Is(err, compozyconfig.ErrAgentProviderRequired) {
			return SubagentTarget{}, runtimeUnpinnedError(requested.Agent)
		}
		if errors.Is(err, compozyconfig.ErrRuntimeModelRequired) {
			return SubagentTarget{}, runtimeUnpinnedModelError(requested.Agent)
		}
		return SubagentTarget{}, err
	}
	if strings.TrimSpace(resolved.Provider) == "" {
		return SubagentTarget{}, runtimeUnpinnedError(requested.Agent)
	}
	option, err := r.validateSubagentProvider(
		ctx,
		&workspace.Config,
		resolved.Provider,
		workspace.ProfileName,
		workspace.RootDir,
	)
	if err != nil {
		return SubagentTarget{}, err
	}
	// An empty speed is filled from the parent at spawn time, which would leak the
	// caller's fast mode into a pinned child; normal is the real absence of a pin.
	speed := resolved.SpeedValue()
	if speed == "" {
		speed = speedpkg.SpeedNormal
	}
	target := SubagentTarget{
		Agent:           requested.Agent,
		Provider:        resolved.Provider,
		Model:           resolved.Model,
		ReasoningEffort: resolved.ReasoningEffort,
		Speed:           string(speed),
		ACPOptions:      acp.CloneSessionConfigOptionSelections(requested.ACPOptions),
		RuntimePolicy:   RuntimePolicyPinned,
	}
	if err := validateSubagentModel(target.Model, target.Provider, option.Models); err != nil {
		return SubagentTarget{}, err
	}
	return target, nil
}

func (r managerSubagentRuntime) resolveInherited(
	ctx context.Context,
	workspace *workspacepkg.ResolvedWorkspace,
	parent *Info,
	requested SubagentTarget,
) (SubagentTarget, error) {
	inherited := subagentInherited(parent)
	resolved, namedRuntime, err := r.m.resolveSubagentAgent(workspace, inherited, requested)
	if err != nil {
		return SubagentTarget{}, err
	}
	option, err := r.validateSubagentProvider(
		ctx,
		&workspace.Config,
		resolved.Provider,
		workspace.ProfileName,
		workspace.RootDir,
	)
	if err != nil {
		return SubagentTarget{}, err
	}
	target := resolveSubagentTarget(
		inherited,
		requested,
		SubagentTarget{
			Provider:        resolved.Provider,
			Model:           resolved.Model,
			ReasoningEffort: resolved.ReasoningEffort,
			Speed:           string(resolved.SpeedValue()),
		},
		namedRuntime,
	)
	if err := validateSubagentModel(target.Model, target.Provider, option.Models); err != nil {
		return SubagentTarget{}, err
	}
	return target, nil
}

func (r managerSubagentRuntime) validateSubagentProvider(
	ctx context.Context,
	cfg *compozyconfig.Config,
	provider string,
	profileName, cwd string,
) (SubagentProviderOption, error) {
	// Gate before probes and delegation reservation, so a disabled target is refused with
	// provider_disabled instead of provider_unavailable or a settled failed child (BR-4).
	if err := cfg.RequireEnabledProvider(provider); err != nil {
		return SubagentProviderOption{}, &SubagentError{
			Code:    diagnosticcontract.CodeProviderDisabled,
			Message: err.Error(),
			Err:     err,
		}
	}
	option, err := r.providerOption(ctx, cfg, provider, profileName, cwd)
	if err != nil {
		return SubagentProviderOption{}, err
	}
	if !option.CanDelegate {
		return SubagentProviderOption{}, &SubagentError{
			Code: subagentProviderUnavailable,
			Message: fmt.Sprintf(
				"Provider %s is unavailable: %s",
				provider,
				strings.Join(option.Constraints, " "),
			),
			Err: ErrSubagentTargetUnavailable,
		}
	}
	return option, nil
}

func (m *Manager) resolveSubagentAgent(
	workspace *workspacepkg.ResolvedWorkspace,
	inherited, requested SubagentTarget,
) (compozyconfig.ResolvedAgent, bool, error) {
	agentName := cmp.Or(requested.Agent, inherited.Agent)
	agent, err := resolveWorkspaceSessionAgentDefinition(agentName, SessionTypeSpawned, workspace, m.agentResolver)
	if err != nil {
		return compozyconfig.ResolvedAgent{}, false, subagentResolveError(agentName, err)
	}

	cfg := workspace.Config
	override, _ := cfg.AgentOverride(agentName)
	configuredProvider := cmp.Or(strings.TrimSpace(override.Provider), strings.TrimSpace(agent.Provider))
	namedRuntime := requested.Agent != "" && (configuredProvider != "" ||
		override.Model != "" || strings.TrimSpace(agent.Model) != "" ||
		override.ReasoningEffort != "" || strings.TrimSpace(agent.ReasoningEffort) != "")
	provider := requested.Provider
	if !namedRuntime {
		provider = cmp.Or(provider, inherited.Provider)
	} else if configuredProvider == "" && strings.TrimSpace(cfg.Defaults.Provider) == "" {
		cfg.Defaults.Provider = inherited.Provider
	}
	resolved, err := cfg.ResolveSessionAgent(agent, provider)
	if err != nil {
		return compozyconfig.ResolvedAgent{}, false, subagentResolveError(agentName, err)
	}
	return resolved, namedRuntime, nil
}

func subagentResolveError(agent string, err error) error {
	if errors.Is(err, workspacepkg.ErrAgentNotAvailable) {
		return &SubagentError{
			Code:    "agent_not_found",
			Message: fmt.Sprintf("Agent %s not found.", agent),
			Err:     ErrSubagentTargetUnavailable,
		}
	}
	return &SubagentError{
		Code:    subagentProviderUnavailable,
		Message: err.Error(),
		Err:     errors.Join(ErrSubagentTargetUnavailable, err),
	}
}

func runtimeUnpinnedError(agent string) error {
	return &SubagentError{
		Code: "runtime_unpinned",
		Message: fmt.Sprintf(
			"agent %s has no pinned provider; set agents.overrides.%s.provider or defaults.provider",
			agent,
			agent,
		),
		Err: ErrSubagentTargetUnavailable,
	}
}

// runtimeUnpinnedModelError keeps the runtime_unpinned code but names the missing
// piece, so a configured provider without a resolvable model does not send the
// caller to fix a provider that is already set.
func runtimeUnpinnedModelError(agent string) error {
	return &SubagentError{
		Code: "runtime_unpinned",
		Message: fmt.Sprintf(
			"agent %s has no pinned model; set agents.overrides.%s.model or a default model on its provider",
			agent,
			agent,
		),
		Err: ErrSubagentTargetUnavailable,
	}
}

// Capabilities describes provider and agent targets available in the parent session's profile.
func (r managerSubagentRuntime) Capabilities(
	ctx context.Context,
	parent *Info,
) ([]SubagentAgentOption, []SubagentProviderOption, error) {
	_, err := r.m.requireWorkspaceResolver()
	if err != nil {
		return nil, nil, err
	}
	workspace, err := r.m.resolveResumeWorkspace(
		ctx,
		&store.SessionMeta{WorkspaceID: parent.WorkspaceID, ProfileID: parent.ProfileID},
	)
	if err != nil {
		return nil, nil, err
	}
	names := make(map[string]bool)
	for name := range compozyconfig.BuiltinProviders() {
		names[name] = true
	}
	for name := range workspace.Config.Providers {
		names[name] = true
	}
	ordered := make([]string, 0, len(names))
	for name := range names {
		ordered = append(ordered, name)
	}
	slices.Sort(ordered)
	options := make([]SubagentProviderOption, 0, len(names))
	byName := make(map[string]SubagentProviderOption)
	for _, name := range ordered {
		if workspace.Config.IsProviderDisabled(name) {
			continue
		}
		option, err := r.providerOption(ctx, &workspace.Config, name, workspace.ProfileName, workspace.RootDir)
		if err != nil {
			return nil, nil, err
		}
		provider, err := workspace.Config.ResolveProvider(name)
		if err != nil {
			return nil, nil, err
		}
		current := ""
		if inherited := subagentInherited(parent); inherited.Provider == name {
			current = inherited.Model
		}
		option = subagentCapabilityModels(option, current, provider.Models.Default)
		options = append(options, option)
		byName[name] = option
	}
	definitions := workspace.Agents
	if catalog, ok := r.m.agentResolver.(AgentCatalogResolver); ok {
		definitions = catalog.ListAgentDefinitions(&workspace)
	}
	agents := make([]SubagentAgentOption, 0, len(definitions))
	for _, agent := range definitions {
		resolved, err := workspace.Config.ResolveAgent(agent)
		option := SubagentAgentOption{Name: agent.Name, Constraints: []string{}}
		if err != nil {
			option.Constraints = []string{err.Error()}
		} else {
			option.Provider = resolved.Provider
			option.Model = resolved.Model
			option.ReasoningEffort = resolved.ReasoningEffort
			option.Speed = string(resolved.SpeedValue())
			if disabledErr := workspace.Config.RequireEnabledProvider(resolved.Provider); disabledErr != nil {
				option.Constraints = []string{disabledErr.Error()}
			} else {
				provider := byName[resolved.Provider]
				option.CanDelegate = provider.CanDelegate
				option.Constraints = slices.Clone(provider.Constraints)
			}
		}
		agents = append(agents, option)
	}
	return agents, options, nil
}

func (r managerSubagentRuntime) providerOption(
	ctx context.Context,
	cfg *compozyconfig.Config,
	name string,
	profileName, cwd string,
) (SubagentProviderOption, error) {
	option := SubagentProviderOption{
		Provider:    name,
		CanDelegate: true,
		Constraints: []string{},
		Models:      []SubagentModelOption{},
	}
	provider, err := cfg.ResolveProvider(name)
	if err != nil {
		return option, &SubagentError{
			Code:    subagentProviderUnavailable,
			Message: err.Error(),
			Err:     ErrSubagentTargetUnavailable,
		}
	}
	option.DisplayName = provider.DisplayName
	probeCtx, cancel := context.WithTimeout(ctx, defaultLifecycleTimeout)
	defer cancel()
	env := providers.ProbeEnv{ProviderName: name, HomePaths: r.m.homePaths}
	if provider.VertexEnabled() {
		metadata := providerSecretMetadataResolver{resolver: r.m.providerSecrets}
		provider, err = providers.ProfileProviderConfig(probeCtx, name, profileName, provider, metadata)
		if err != nil {
			return option, fmt.Errorf("session: resolve subagent Vertex profile: %w", err)
		}
		env, err = providers.DaemonProbeEnv(probeCtx, providers.DaemonProbeEnvOptions{
			HomePaths:  r.m.homePaths,
			CommandDir: cwd,
			Vault:      metadata,
		}, name, provider)
		if err != nil {
			return option, fmt.Errorf("session: prepare subagent Vertex probe: %w", err)
		}
	}
	probe := providers.NewPreStarter().PreStart(probeCtx, provider, &env)
	if probe.Item != nil {
		option.CanDelegate = false
		constraint := probe.Item.Message
		switch probe.Item.Code {
		case diagnosticcontract.CodeProviderCLIMissing:
			constraint = "Provider is not installed."
		case diagnosticcontract.CodeProviderNotAuthenticated, diagnosticcontract.CodeProviderCredentialUnresolved:
			constraint = "Provider is not authenticated."
		}
		option.Constraints = append(option.Constraints, constraint)
	}
	if r.m.modelCatalog != nil {
		models, err := r.m.modelCatalog.ListModels(ctx, modelcatalog.ListOptions{ProviderID: name})
		if err != nil {
			return option, err
		}
		for _, model := range models {
			item := SubagentModelOption{
				ID:               model.ModelID,
				Label:            model.DisplayName,
				ReasoningEfforts: []string{},
				Speeds:           []string{string(speedpkg.SpeedNormal)},
			}
			for _, effort := range model.ReasoningEfforts {
				item.ReasoningEfforts = append(item.ReasoningEfforts, string(effort))
			}
			for _, binding := range model.TransportBindings {
				if binding.Fast != nil && *binding.Fast {
					item.Speeds = append(item.Speeds, "fast")
					break
				}
			}
			option.Models = append(option.Models, item)
		}
	}
	if option.CanDelegate && len(option.Models) == 0 {
		option.Constraints = append(
			option.Constraints,
			"Model catalog unavailable; the agent default model will be used.",
		)
	}
	return option, nil
}

func validateSubagentModel(model, provider string, options []SubagentModelOption) error {
	if model == "" || len(options) == 0 {
		return nil
	}
	ids := make([]string, 0, len(options))
	for _, option := range options {
		if option.ID == model {
			return nil
		}
		ids = append(ids, option.ID)
	}
	return &SubagentError{
		Code: "model_unavailable",
		Message: fmt.Sprintf(
			"Model %s is not available on %s. Available: %s.",
			model, provider,
			strings.Join(ids[:min(10, len(ids))], ", "),
		),
		Err: ErrSubagentTargetUnavailable,
	}
}

// Capabilities previews must not restrict the full catalog used by Resolve.
func subagentCapabilityModels(option SubagentProviderOption, current, fallback string) SubagentProviderOption {
	const limit = 40
	option.ModelsTotal = len(option.Models)
	models := make([]SubagentModelOption, 0, min(limit, option.ModelsTotal))
	if option.CanDelegate {
		for _, preferred := range []string{current, fallback} {
			if preferred == "" || (len(models) > 0 && models[0].ID == preferred) {
				continue
			}
			for _, model := range option.Models {
				if model.ID == preferred {
					models = append(models, model)
					break
				}
			}
		}
		for _, model := range option.Models {
			if len(models) == limit {
				break
			}
			if model.ID != current && model.ID != fallback {
				models = append(models, model)
			}
		}
	}
	option.Models = models
	option.ModelsTruncated = len(models) < option.ModelsTotal
	return option
}
