package settings

import (
	"reflect"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/config/lifecycle"
)

func classifyReloadLifecycle(current *compozyconfig.Config, desired *compozyconfig.Config) lifecycle.Lifecycle {
	return classifyReloadPaths(reloadChangedPaths(current, desired))
}

// classifyReloadPaths aggregates the lifecycle of every path a reload changed. An empty or
// unknown diff stays restart-required, so a reload never silently applies a change it could
// not classify.
func classifyReloadPaths(changed []string) lifecycle.Lifecycle {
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
	if current.UserScope.WorkDir != desired.UserScope.WorkDir {
		changed = append(changed, "user_scope.work_dir")
	}
	if current.Client.RequestTimeout != desired.Client.RequestTimeout {
		changed = append(changed, "client.request_timeout")
	}
	// The log level applies live; the rotation settings need a restart. Reporting the
	// concrete fields keeps a level-only edit from asking the operator to restart.
	changed = append(changed, diffLogSettings(current.Log, desired.Log)...)
	changed = append(changed, diffProviderUsageSettings(current.ProviderUsage, desired.ProviderUsage)...)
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

// liveReloadPaths returns the changed paths the running daemon can take without a restart.
// A path without a lifecycle rule stays pending: an unknown path never applies live.
//
// A wildcard path covers a whole section, so it never applies live: the section it names
// still owns a restart-required field. The concrete paths decide.
func liveReloadPaths(changed []string) []string {
	live := make([]string, 0, len(changed))
	for _, path := range changed {
		if strings.Contains(path, "*") {
			continue
		}
		rule, err := lifecycle.ClassifyPath(path)
		if err == nil && rule.Lifecycle != lifecycle.RestartRequired {
			live = append(live, path)
		}
	}
	return live
}

// configChangedPaths names every path whose value differs between two configs. The projection
// reports the live and pending sets, so a path no diff helper covers still reaches the classifier.
func configChangedPaths(current, desired *compozyconfig.Config) []string {
	projection := compozyconfig.ProjectConfig(current, desired, func([]string) bool { return true })
	changed := make([]string, 0, len(projection.Applied)+len(projection.Pending))
	changed = append(changed, projection.Applied...)
	changed = append(changed, projection.Pending...)
	return changed
}

// globalChangedPaths names the paths whose global value really changed. A path whose
// effective value stayed the same is not a change: materializing a default, such as the
// "load" runtime MCP choice, writes the same behavior into the file.
func globalChangedPaths(current, desired *compozyconfig.Config) []string {
	changed := configChangedPaths(current, desired)
	kept := make([]string, 0, len(changed))
	for _, path := range changed {
		if strings.HasPrefix(path, "providers.") && strings.HasSuffix(path, ".runtime_mcp") {
			providerID := strings.TrimSuffix(strings.TrimPrefix(path, "providers."), ".runtime_mcp")
			currentProvider, currentOK := current.Providers[providerID]
			desiredProvider, desiredOK := desired.Providers[providerID]
			if currentOK && desiredOK &&
				currentProvider.EffectiveRuntimeMCP() == desiredProvider.EffectiveRuntimeMCP() {
				continue
			}
		}
		kept = append(kept, path)
	}
	return kept
}

// pendingRestartPaths returns the changed paths that wait for a restart.
func pendingRestartPaths(changed []string) []string {
	pending := make([]string, 0, len(changed))
	for _, path := range changed {
		rule, err := lifecycle.ClassifyPath(path)
		if err != nil || rule.Lifecycle == lifecycle.RestartRequired {
			pending = append(pending, path)
		}
	}
	return pending
}

// diffLogSettings names the log fields that changed. The level applies live, so it is
// reported alone; the rotation settings need a restart.
func diffLogSettings(current compozyconfig.LogConfig, desired compozyconfig.LogConfig) []string {
	changed := make([]string, 0, 5)
	if current.Level != desired.Level {
		changed = append(changed, "log.level")
	}
	if current.MaxSizeMB != desired.MaxSizeMB {
		changed = append(changed, "log.max_size_mb")
	}
	if current.MaxBackups != desired.MaxBackups {
		changed = append(changed, "log.max_backups")
	}
	if current.MaxAgeDays != desired.MaxAgeDays {
		changed = append(changed, "log.max_age_days")
	}
	if current.CompressBackups != desired.CompressBackups {
		changed = append(changed, "log.compress_backups")
	}
	return changed
}
