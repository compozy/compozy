package config

import (
	"fmt"
	"slices"
	"strings"
)

const toolSurfaceShellKey = "shell"

// globalOnlyConfigRoots are sections that only the home config may set.
var globalOnlyConfigRoots = []string{
	toolSurfaceMarketplaceKey, "provider_proxy", ProviderUsageConfigKey, ProviderAdaptersConfigKey, toolSurfaceShellKey,
	desktopConfigKey, vaultConfigKey, "credentials", remoteConfigKey,
}

const (
	skillsConfigSection           = "skills"
	skillsSourcesField            = "sources"
	skillsCustomSourcesField      = "custom_sources"
	workspaceFieldForbiddenCode   = "workspace_scope_field_forbidden"
	workspaceFieldForbiddenReason = "only sources and custom_sources may be written at this scope"
)

// bootConsumedGlobalPath reports keys the daemon reads once at boot from the home config; a
// workspace-layered write would validate yet never take effect.
func bootConsumedGlobalPath(clean []string) bool {
	hasPrefix := func(prefix []string) bool {
		return slices.Equal(clean[:min(len(clean), len(prefix))], prefix)
	}
	return slices.Equal(clean, []string{daemonConfigKey, "restart", "ask_after"}) ||
		slices.Equal(clean, []string{daemonConfigKey, "keep_awake"}) ||
		slices.Equal(clean, toolSurfaceToolsClarifyTimeoutSegments) ||
		slices.Equal(clean, mcpStatusProbeTimeoutSegments) ||
		slices.Equal(clean, mcpToolCallTimeoutSegments) ||
		hasPrefix(mcpStdioConfigSegments) ||
		hasPrefix(sessionAuthRecoverySegments) ||
		hasPrefix(sessionSpawnSegments) ||
		hasPrefix(sessionMaxHopsSegments) ||
		hasPrefix([]string{observabilityConfigKey, "pyroscope"}) ||
		hasPrefix([]string{observabilityConfigKey, "slow"}) ||
		hasPrefix([]string{observabilityConfigKey, "capture"}) ||
		hasPrefix(otelConfigSegments)
}

// IsMonthlyBudgetConfigPath identifies limits that only the operator manages in the home configuration.
func IsMonthlyBudgetConfigPath(path []string) bool {
	return len(path) == 3 && path[0] == AgentsDirName && path[1] == "always_on" &&
		(path[2] == "monthly_token_limit" || path[2] == "monthly_usd_limit")
}

// ValidateConfigWriteScope rejects paths that the selected runtime scope cannot consume.
func ValidateConfigWriteScope(scope WriteScope, path []string) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	clean, err := normalizeMutationPath(path)
	if err != nil {
		return err
	}
	if scope != WriteScopeUser && (clean[0] == "computers" || IsMonthlyBudgetConfigPath(clean)) {
		return fmt.Errorf("config: path %q is global-only; write this key with --scope user", strings.Join(clean, "."))
	}
	if scope == WriteScopeWorkspace && slices.Contains(globalOnlyConfigRoots, clean[0]) {
		return fmt.Errorf(
			"config: path %q is global-only and cannot be written at workspace scope",
			strings.Join(clean, "."),
		)
	}
	if scope == WriteScopeWorkspace && (bootConsumedGlobalPath(clean) || browserGlobalPath(clean)) {
		return fmt.Errorf(
			"config: path %q is global-only and cannot be written at workspace scope; write this key with --scope user",
			strings.Join(clean, "."),
		)
	}
	if scope == WriteScopeWorkspace && clean[0] == skillsConfigSection {
		isSourceField := len(clean) == 2 &&
			(clean[1] == skillsSourcesField || clean[1] == skillsCustomSourcesField)
		if !isSourceField {
			field := skillsConfigSection
			if len(clean) > 1 {
				field = clean[1]
			}
			return &SkillSourceValidationError{
				Code: workspaceFieldForbiddenCode, Field: field,
				Message: workspaceFieldForbiddenReason,
			}
		}
	}
	if scope == WriteScopeProfile {
		return validateProfileMutationPath(clean)
	}
	return nil
}
