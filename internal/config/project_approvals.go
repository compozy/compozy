package config

import (
	"cmp"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/compozy/compozy/internal/hooks"
)

var warnProjectTrust = sync.OnceFunc(func() {
	slog.Warn("config: only user and profile settings can grant extension and marketplace hook trust")
})

func (o *configOverlay) restrictProjectSettings(cfg *Config) error {
	if o.Skills.AllowedMarketplaceHooks != nil || o.Extensions.Trust.AllowUnverified != nil {
		warnProjectTrust()
		o.Skills.AllowedMarketplaceHooks = nil
		o.Extensions.Trust = extensionsTrustOverlay{}
	}

	if err := cfg.collectProjectHooks(o.projectSource, o.Hooks); err != nil {
		return err
	}
	o.Hooks = hooksOverlay{}
	cfg.capturePermissionLimits()
	if mode := o.Permissions.Mode; mode != nil && mode.Rank() > cfg.project.mode.Rank() {
		cfg.addProjectValue(o.projectSource, projectPermissionsKey, "mode", *mode, detail("mode", string(*mode)))
	}
	cfg.collectRoutes(o.projectSource, string(RoleAutoTitle), o.Roles.AutoTitle.FallbackChain)
	for name, override := range o.Agents.Overrides {
		cfg.collectRoutes(o.projectSource, "agents."+name, override.FallbackChain)
		if override.Permissions == nil {
			continue
		}
		current, _ := cfg.AgentOverride(name)
		mode := PermissionMode(strings.TrimSpace(*override.Permissions))
		if mode.Rank() > cfg.project.permissionLimit(name).Rank() {
			cfg.addProjectValue(
				o.projectSource,
				projectPermissionsKey,
				"agents."+name,
				mode,
				detail(projectPermissionsKey, string(mode)),
			)
		} else {
			override.permissionsCeiling = current.Permissions == "" || current.permissionsCeiling
			o.Agents.Overrides[name] = override
		}
	}
	for name, provider := range o.Providers {
		if !provider.changesExecution() {
			continue
		}
		provider.Models = nil
		provider.DisplayName = nil
		provider.AutoCompactWindow = nil
		provider.SteerCapability = nil
		provider.MCPServers = nil
		provider.Enabled = nil
		if len(provider.CredentialSlots) > 0 {
			provider.CredentialSlots = slices.Clone(provider.CredentialSlots)
			slices.SortFunc(provider.CredentialSlots, func(a, b providerCredentialOverlay) int {
				return strings.Compare(projectDigest(a), projectDigest(b))
			})
		}
		cfg.addProjectValue(
			o.projectSource,
			"provider",
			CanonicalProviderName(name),
			provider,
			providerDetails(provider)...)
	}
	return nil
}

func (c *Config) capturePermissionLimits() {
	if c.project.mode != "" {
		return
	}
	c.project.mode = c.Permissions.Mode
	c.project.limits = make(map[string]PermissionMode)
	for name, override := range c.Agents.Overrides {
		c.project.limits[name] = PermissionMode(override.Permissions)
	}
}

func (p *projectState) permissionLimit(name string) PermissionMode {
	return cmp.Or(p.limits[NormalizeAgentName(name)], p.mode)
}

func permissionOptions(options []ACPOptionSelection) []ACPOptionSelection {
	var result []ACPOptionSelection
	for _, option := range options {
		if IsPermissionACPOption(option.ID) {
			result = append(result, option)
		}
	}
	slices.SortFunc(result, func(a, b ACPOptionSelection) int { return strings.Compare(a.ID, b.ID) })
	return result
}

func launchRoutes(chain []RoleFallback) []RoleFallback {
	var routes []RoleFallback
	for _, route := range chain {
		opts := permissionOptions(route.ACPOptions)
		if route.Command != "" || len(route.SessionEnv) > 0 || len(opts) > 0 {
			routes = append(
				routes,
				RoleFallback{
					Provider:   route.Provider,
					SessionEnv: route.SessionEnv,
					Command:    route.Command,
					ACPOptions: opts,
				},
			)
		}
	}
	slices.SortFunc(routes, func(a, b RoleFallback) int { return strings.Compare(projectDigest(a), projectDigest(b)) })
	return routes
}

func (c *Config) collectRoutes(source, name string, chain *[]RoleFallback) {
	if chain == nil {
		return
	}
	if routes := launchRoutes(*chain); len(routes) > 0 {
		c.addProjectValue(source, "role", name, routes, routeDetails(routes)...)
	}
}

func routeDetails(routes []RoleFallback) []ProjectDeclarationDetail {
	var details []ProjectDeclarationDetail
	for _, r := range routes {
		details = append(details, detail("fallback_chain", r.Provider))
		if r.Command != "" {
			details = append(details, detail("command", reviewLaunchCommand(r.Command)))
		}
		details = append(details, executionDetails(r.SessionEnv)...)
		details = append(details, optionDetails(r.ACPOptions)...)
	}
	return details
}

func executionDetails(env SessionEnv) []ProjectDeclarationDetail {
	if len(env) == 0 {
		return nil
	}
	return []ProjectDeclarationDetail{detail("session_env", strings.Join(slices.Sorted(maps.Keys(env)), ", "))}
}

func (c *Config) collectProjectHooks(path string, overlay hooksOverlay) error {
	for i := range overlay.Declarations {
		h, err := overlay.Declarations[i].toHookDecl(hooks.HookSourceConfig, "")
		if err != nil {
			return fmt.Errorf("%s: hooks.declarations[%d]: %w", path, i, err)
		}
		c.AddProjectHook(path, h)
	}
	return nil
}

func (o providerOverlay) changesExecution() bool {
	return o.Command != nil || o.BaseURL != nil || o.EnvPolicy != nil || o.AuthMode != nil ||
		o.AuthStatusCmd != nil || o.AuthLoginCmd != nil || o.AuthACPMethod != nil || o.ReviewerMode != nil ||
		o.Harness != nil || o.RuntimeProvider != nil || o.Transport != nil || o.RuntimeMCP != nil ||
		o.HomePolicy != nil || o.NoneSecurity != nil || len(o.CredentialSlots) > 0 || len(o.SessionEnv) > 0 ||
		o.SessionMCP != nil || o.SessionMCPTransport != nil
}

func (c *Config) RestrictProjectAgent(agent *AgentDef) {
	switch agent.SourceLayer {
	case AgentLayerName(WorkspaceDiscoverySourceWorkspace),
		AgentLayerName(WorkspaceDiscoverySourceWorkspaceProfile),
		AgentLayerName(WorkspaceDiscoverySourceAdditional):
	default:
		return
	}
	c.capturePermissionLimits()
	for _, hook := range agent.Hooks {
		c.AddProjectHook(agent.SourcePath, hook)
	}
	agent.Hooks = nil
	if d, ok := c.ProjectAgentDeclaration(*agent); ok {
		c.project.items = append(c.project.items, projectCandidate{declaration: d, path: agent.SourcePath})
	}
}

func (c *Config) ProjectAgentDeclaration(agent AgentDef) (ProjectDeclaration, bool) {
	routes := launchRoutes(agent.FallbackChain)
	options := permissionOptions(agent.ACPOptionsValue())
	var rules []PermissionRule
	if slices.ContainsFunc(agent.PermissionRules, func(r PermissionRule) bool { return r.Decision == "allow" }) {
		rules = slices.Clone(agent.PermissionRules)
		slices.SortFunc(rules, func(a, b PermissionRule) int {
			return cmp.Or(
				strings.Compare(a.Kind, b.Kind),
				strings.Compare(a.Path, b.Path),
				strings.Compare(a.Decision, b.Decision),
			)
		})
	}
	mode := PermissionMode(agent.Permissions)
	limit := cmp.Or(c.project.permissionLimit(agent.Name), c.Permissions.Mode)
	if mode.Rank() <= limit.Rank() {
		mode = ""
	}
	if agent.Command == "" && len(agent.SessionEnv) == 0 && mode == "" && len(rules) == 0 && len(options) == 0 &&
		len(routes) == 0 &&
		agent.WorkspaceAccess == "" &&
		agent.SessionApproval == "" {
		return ProjectDeclaration{}, false
	}
	details := executionDetails(agent.SessionEnv)
	if agent.Command != "" {
		details = append(details, detail("command", reviewLaunchCommand(agent.Command)))
	}
	if mode != "" {
		details = append(details, detail(projectPermissionsKey, string(mode)))
	}
	for _, rule := range rules {
		details = append(
			details,
			detail("permission_rules", strings.TrimSpace(rule.Decision+" "+rule.Kind+" "+rule.Path)),
		)
	}
	details = append(details, optionDetails(options)...)
	if agent.WorkspaceAccess != "" {
		details = append(details, detail("workspace_access", agent.WorkspaceAccess))
	}
	if agent.SessionApproval != "" {
		details = append(details, detail("session_approval", agent.SessionApproval))
	}
	details = append(details, routeDetails(routes)...)
	value := struct {
		Command, WorkspaceAccess, SessionApproval string
		SessionEnv                                SessionEnv
		Mode                                      PermissionMode
		Rules                                     []PermissionRule
		Options                                   []ACPOptionSelection
		Routes                                    []RoleFallback
	}{agent.Command, agent.WorkspaceAccess, agent.SessionApproval, agent.SessionEnv, mode, rules, options, routes}
	return ProjectDeclaration{
		Kind:    string(AgentResourceKind),
		Name:    agent.Name,
		Digest:  projectDigest(value),
		Details: details,
	}, true
}
