package settings

import (
	"reflect"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/config/lifecycle"
)

func classifyReloadLifecycle(current *compozyconfig.Config, desired *compozyconfig.Config) lifecycle.Lifecycle {
	changed := reloadChangedPaths(current, desired)
	if len(changed) == 0 {
		return lifecycle.RestartRequired
	}
	configLifecycle, _, err := lifecycle.ClassifyPaths(changed)
	if err != nil {
		return lifecycle.RestartRequired
	}
	return configLifecycle
}

func reloadChangedPaths(current *compozyconfig.Config, desired *compozyconfig.Config) []string {
	var changed []string
	if current.Session.Checkpoints != desired.Session.Checkpoints {
		changed = append(changed, "session.checkpoints.*")
	}
	if current.UserScope.WorkDir != desired.UserScope.WorkDir {
		changed = append(changed, "user_scope.work_dir")
	}
	if current.Remote.Push != desired.Remote.Push {
		changed = append(changed, "remote.push.*")
	}
	if current.Client.RequestTimeout != desired.Client.RequestTimeout {
		changed = append(changed, "client.request_timeout")
	}
	// Log settings are restart-required, so they must appear in the diff: otherwise a
	// live change next to a log change would report the whole reload as applied.
	if current.Log != desired.Log {
		changed = append(changed, "log.*")
	}
	changed = append(changed, diffProviderUsageSettings(current.ProviderUsage, desired.ProviderUsage)...)
	changed = append(changed, diffProviderAdaptersSettings(current.ProviderAdapters, desired.ProviderAdapters)...)
	if current.Subagents.ResultMaxChars != desired.Subagents.ResultMaxChars {
		changed = append(changed, "subagents.result_max_chars")
	}
	changed = append(changed, diffGeneralSettings(current, generalSettingsFromConfig(desired))...)
	changed = append(changed, diffSkillsSettings(current.Skills, desired.Skills)...)
	changed = append(changed, diffRolesSettings(&current.Roles, &desired.Roles)...)
	changed = append(changed, diffAutomationSettings(current, storedAutomationSettings(desired))...)
	if current.Automation.Suggestions.PendingCap != desired.Automation.Suggestions.PendingCap {
		changed = append(changed, "automation.suggestions.pending_cap")
	}
	changed = append(changed, diffWindowManagerSettings(
		current.WindowManager,
		current.CmdPalette.Aliases,
		desired.WindowManager,
		desired.CmdPalette.Aliases,
	)...)
	changed = append(changed, diffCmdPaletteConfig(current.CmdPalette, desired.CmdPalette)...)
	changed = append(changed, diffAttentionSettings(current.Attention, desired.Attention)...)
	changed = append(changed, diffObservabilitySettings(current.Observability, desired.Observability)...)
	changed = append(changed, diffObservabilityOTelSettings(current.Observability.OTel, desired.Observability.OTel)...)
	changed = append(changed, diffExtensionsSettings(current.Extensions, desired.Extensions)...)
	changed = append(changed, diffMarketplaceCatalog(current.Marketplace.Catalog, desired.Marketplace.Catalog)...)
	changed = append(changed, diffProviderSettings(current.Providers, desired.Providers)...)
	if current.MCP.OAuth.ClientMetadataURL != desired.MCP.OAuth.ClientMetadataURL {
		changed = append(changed, "mcp.oauth.client_metadata_url")
	}
	if current.MCP.OAuth.RedirectURI != desired.MCP.OAuth.RedirectURI {
		changed = append(changed, "mcp.oauth.redirect_uri")
	}
	if current.MCP.Stdio != desired.MCP.Stdio {
		changed = append(changed, "mcp.stdio.*")
	}
	if current.MCP.StatusProbeTimeout != desired.MCP.StatusProbeTimeout {
		changed = append(changed, "mcp.status_probe_timeout")
	}
	if current.MCP.ToolCallTimeout != desired.MCP.ToolCallTimeout {
		changed = append(changed, "mcp.tool_call_timeout")
	}
	if !reflect.DeepEqual(current.MCPServers, desired.MCPServers) {
		changed = append(changed, "mcp-servers.*")
	}
	if !reflect.DeepEqual(current.Hooks.Declarations, desired.Hooks.Declarations) {
		changed = append(changed, "hooks.*")
	}
	return changed
}

func diffMarketplaceCatalog(
	current compozyconfig.MarketplaceCatalogConfig,
	desired compozyconfig.MarketplaceCatalogConfig,
) []string {
	changed := make([]string, 0, 3)
	if current.BaseURL != desired.BaseURL {
		changed = append(changed, "marketplace.catalog.base_url")
	}
	if current.TTL != desired.TTL {
		changed = append(changed, "marketplace.catalog.ttl")
	}
	if current.Timeout != desired.Timeout {
		changed = append(changed, "marketplace.catalog.timeout")
	}
	return changed
}
