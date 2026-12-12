package cli

import (
	"fmt"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

const (
	providerAuthLoginCommandKey = "auth_login_command"
	cliTimeoutKey               = "timeout"
	configVertexKey             = "vertex"
)

func classifyConfigMutationPath(path []string) (configSetValueKind, bool, error) {
	joined := strings.Join(path, ".")
	if replacement, removed := removedExtensionConfigSetReplacement(joined); removed {
		return configSetString, false, fmt.Errorf("cli: config path %q was removed; use %q", joined, replacement)
	}
	if kind, ok := configScalarMutationKinds[joined]; ok {
		return kind, false, nil
	}
	if isMarketplaceSourceEnabledPath(path) {
		return configSetBool, false, nil
	}
	if len(path) == 4 && path[0] == compozyconfig.LoopsConfigKey && path[1] == compozyconfig.LoopInputsConfigKey {
		return configSetLoopInput, false, nil
	}
	if isProviderBoolMutationPath(path) {
		return configSetBool, false, nil
	}
	if isProviderMutationPath(path) {
		if path[2] == configCommandKey {
			return configSetStringOrStringSlice, false, nil
		}
		return configSetString, isProviderLoginCommandPath(path), nil
	}
	if isAgentOverrideMutationPath(path) {
		return configSetString, false, nil
	}
	if kind, ok := classifyWindowManagerMutationPath(path); ok {
		return kind, false, nil
	}
	if kind, redacted, ok := classifyAgentMutableConfigPath(path); ok {
		return kind, redacted, nil
	}
	return configSetString, false, fmt.Errorf("cli: config path %q is not supported by config set", joined)
}

func classifyAgentMutableConfigPath(path []string) (configSetValueKind, bool, bool) {
	policy, err := compozyconfig.ClassifyToolConfigPath(path)
	if err != nil || policy.Denial != compozyconfig.ConfigPathAllowed {
		return configSetString, false, false
	}
	var kind configSetValueKind
	switch policy.Kind {
	case compozyconfig.ConfigValueString:
		kind = configSetString
	case compozyconfig.ConfigValueBool:
		kind = configSetBool
	case compozyconfig.ConfigValueInt:
		kind = configSetInt
	case compozyconfig.ConfigValueInt64:
		kind = configSetInt64
	case compozyconfig.ConfigValueUint64:
		kind = configSetUint64
	case compozyconfig.ConfigValueFloat:
		kind = configSetFloat
	case compozyconfig.ConfigValueDuration:
		kind = configSetDuration
	case compozyconfig.ConfigValueStringSlice:
		kind = configSetStringSlice
	case compozyconfig.ConfigValueTable:
		kind = configSetTable
	case compozyconfig.ConfigValueScalar:
		kind = configSetScalar
	case compozyconfig.ConfigValueLoopInput:
		kind = configSetLoopInput
	case compozyconfig.ConfigValueACPOptions:
		kind = configSetACPOptions
	case compozyconfig.ConfigValueSessionEnv:
		kind = configSetSessionEnv
	case compozyconfig.ConfigValueSessionEnvBinding:
		kind = configSetSessionEnvBinding
	default:
		return configSetString, false, false
	}
	return kind, policy.Redacted, true
}

// isProviderBoolMutationPath matches providers.<id>.session_mcp, providers.<id>.enabled,
// providers.<id>.vertex.enabled and providers.<id>.models.discovery.enabled.
func isProviderBoolMutationPath(path []string) bool {
	if len(path) == 3 && path[0] == configProvidersKey {
		return path[2] == configSessionMCPKey || path[2] == configEnabledKey
	}
	if len(path) == 4 && path[0] == configProvidersKey && path[2] == configVertexKey {
		return path[3] == configEnabledKey
	}
	return len(path) == 5 &&
		path[0] == configProvidersKey &&
		path[2] == configModelsKey &&
		path[3] == configDiscoveryKey &&
		path[4] == configEnabledKey
}

func isProviderLoginCommandPath(path []string) bool {
	return len(path) == 3 && path[0] == configProvidersKey && path[2] == providerAuthLoginCommandKey
}

func classifyWindowManagerMutationPath(path []string) (configSetValueKind, bool) {
	spec, ok := lookupWindowManagerMutationSpec(path)
	if !ok {
		return configSetString, false
	}
	return spec.kind, true
}

const (
	configWindowManagerKey                = "window_manager"
	configWindowManagerShortcutsKey       = "shortcuts"
	configWindowManagerGlobalShortcutsKey = "global_shortcuts"
)

func isProviderMutationPath(path []string) bool {
	if len(path) == 3 && path[0] == configProvidersKey {
		switch path[2] {
		case configCommandKey,
			providerAuthModeKey,
			"env_policy",
			"home_policy",
			"runtime_provider",
			"transport",
			"base_url",
			"auth_status_command",
			providerAuthLoginCommandKey:
			return true
		}
	}
	if len(path) == 4 && path[0] == configProvidersKey && path[2] == configModelsKey {
		if path[3] == configDefaultKey {
			return true
		}
	}
	if len(path) == 4 && path[0] == configProvidersKey && path[2] == configVertexKey {
		switch path[3] {
		case "project", "location", providerAuthKey, "credentials_file_ref", "api_key_ref":
			return true
		}
	}
	if len(path) == 5 &&
		path[0] == configProvidersKey &&
		path[2] == configModelsKey &&
		path[3] == configDiscoveryKey {
		switch path[4] {
		case configCommandKey, "endpoint", cliTimeoutKey:
			return true
		}
	}
	return false
}

// isAgentOverrideMutationPath matches agents.overrides.<agent>.<field>; the operator CLI is
// the structured writer for this trust-root table.
func isAgentOverrideMutationPath(path []string) bool {
	if len(path) != 4 || path[0] != "agents" || path[1] != compozyconfig.AgentOverridesConfigKey {
		return false
	}
	switch path[3] {
	case "permissions", "provider", "model", agentReasoningEffortField, "speed":
		return compozyconfig.ValidateAgentName(path[2]) == nil
	default:
		return false
	}
}

// requireOperatorForAgentOverride refuses agent-session writes to a table that can raise a
// permission level, matching the workspace_access operator-only rule.
func requireOperatorForAgentOverride(deps commandDeps, path []string) error {
	if !isAgentOverrideMutationPath(path) || !agentIdentityEnvironmentPresent(deps) {
		return nil
	}
	return fmt.Errorf(
		"cli: agent_override_operator_only: only the operator may change %q",
		strings.Join(path, "."),
	)
}
