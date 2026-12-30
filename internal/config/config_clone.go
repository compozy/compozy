package config

import (
	"maps"
	"slices"
)

// CloneConfig returns an ownership-safe copy of the complete runtime configuration.
func CloneConfig(source *Config) Config {
	if source == nil {
		return Config{}
	}

	cloned := *source
	cloned.project.items = slices.Clone(source.project.items)
	cloned.HTTP.Enabled = cloneBoolPtr(source.HTTP.Enabled)
	cloned.ProviderProxy.Providers = maps.Clone(source.ProviderProxy.Providers)
	cloned.ProviderUsage = source.ProviderUsage.Clone()
	cloned.Marketplace.PluginSources = cloneMarketplacePluginSources(source.Marketplace.PluginSources)
	cloned.WindowManager = cloneWindowManagerConfig(source.WindowManager)
	cloned.Terminal = source.Terminal
	cloned.Browser.VaultAllowedOrigins = slices.Clone(source.Browser.VaultAllowedOrigins)
	cloned.CmdPalette = CloneCmdPaletteConfig(source.CmdPalette)
	cloned.MCPServers = cloneMCPServers(source.MCPServers)
	cloned.Providers = cloneProviders(source.Providers)
	cloned.ModelCatalog.Sources.ModelsDev.Enabled = cloneBoolPtr(
		source.ModelCatalog.Sources.ModelsDev.Enabled,
	)
	cloned.Agents.Overrides = cloneAgentOverrides(source.Agents.Overrides)
	cloned.Agents.Heartbeat.TriageModels = maps.Clone(source.Agents.Heartbeat.TriageModels)
	cloned.Agents.Heartbeat.Sources.EnvAllow = slices.Clone(source.Agents.Heartbeat.Sources.EnvAllow)
	cloned.Observability.OTel = source.Observability.OTel.clone()
	cloned.Roles = CloneRolesConfig(&source.Roles)
	cloned.RoleSources = CloneRoleFieldSources(source.RoleSources)
	cloned.Skills = cloneSkillsConfig(source.Skills)
	cloned.Extensions.Resources.AllowedKinds = slices.Clone(source.Extensions.Resources.AllowedKinds)
	cloned.Tools.Terminal = source.Tools.Terminal.Clone()
	cloned.Tools.Policy.TrustedSources = slices.Clone(source.Tools.Policy.TrustedSources)
	cloned.Session.Move.IgnoredRegenerable = slices.Clone(source.Session.Move.IgnoredRegenerable)
	cloned.Session.Attachments.AllowedMIME = slices.Clone(source.Session.Attachments.AllowedMIME)
	if source.Session.Supervision.compatibilityQuietPolicy != nil {
		cloned.Session.Supervision.compatibilityQuietPolicy = new(*source.Session.Supervision.compatibilityQuietPolicy)
	}
	cloned.Automation = cloneAutomationConfig(source.Automation)
	cloned.Loops = cloneLoopsConfig(&source.Loops)
	cloned.Remote = source.Remote.Clone()
	cloned.Hooks.Declarations = cloneHookDecls(source.Hooks.Declarations)
	cloned.Worktrees.CopyList = slices.Clone(source.Worktrees.CopyList)
	return cloned
}

func cloneAgentOverrides(source map[string]AgentOverride) map[string]AgentOverride {
	if source == nil {
		return nil
	}
	cloned := make(map[string]AgentOverride, len(source))
	for name, override := range source {
		override.FallbackChain = cloneRoleFallbacks(override.FallbackChain)
		cloned[name] = override
	}
	return cloned
}
