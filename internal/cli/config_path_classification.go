package cli

import (
	"fmt"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

const (
	providerAuthLoginCommandKey = "auth_login_command"
	cliTimeoutKey               = "timeout"
)

func classifyConfigMutationPath(path []string) (configSetValueKind, bool, error) {
	joined := strings.Join(path, ".")
	if replacement, removed := removedExtensionConfigSetReplacement(joined); removed {
		return configSetString, false, &cliContextError{render: func(format OutputFormat) string {
			const message = "cli: config path %q was removed; use %q"
			return fmt.Sprintf(format.label(message), joined, format.label(replacement))
		}}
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
	return configSetString, false, cliErrorf("cli: config path %q is not supported by config set", joined)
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

// isProviderBoolMutationPath matches providers.<id>.session_mcp, providers.<id>.enabled and
// providers.<id>.models.discovery.enabled.
func isProviderBoolMutationPath(path []string) bool {
	if len(path) == 3 && path[0] == configProvidersKey {
		return path[2] == configSessionMCPKey || path[2] == configEnabledKey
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
	case configPermissionsKey, "provider", agentModelKey, agentReasoningEffortField, "speed":
		return compozyconfig.ValidateAgentName(path[2]) == nil
	default:
		return false
	}
}

func requireOperatorForPermissionMutation(deps commandDeps, path []string) error {
	defaultMode := len(path) == 2 && path[0] == configPermissionsKey && path[1] == "mode"
	networkAccess := len(path) == 2 && path[0] == "http" && path[1] == configEnabledKey
	role := len(path) > 0 && path[0] == "roles"
	protected := defaultMode || networkAccess || role || isAgentControlMutationPath(path) ||
		len(path) > 0 && path[0] == "native_apps" || isAgentOverrideMutationPath(path)
	if !protected {
		return nil
	}
	return requireConfigOperator(deps, strings.Join(path, "."))
}

func isAgentControlMutationPath(path []string) bool {
	alwaysOn := len(path) >= 2 && (path[0] == "agents" && path[1] == "always_on" ||
		path[0] == "remote" && path[1] == "push")
	inspection := len(path) >= 3 && path[0] == "tools" && path[1] == "terminal" && path[2] == "inspection"
	return alwaysOn || inspection
}

func requireConfigOperator(deps commandDeps, key string) error {
	if !agentIdentityEnvironmentPresent(deps) {
		return nil
	}
	return cliErrorf("cli: agent_override_operator_only: only the operator may change %q",
		key,
	)
}
