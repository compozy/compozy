package config

import (
	"fmt"
	"maps"

	"slices"

	"strings"
)

func flattenConfigValue(entries *[]Entry, path string, value any, redacted bool) {
	switch typed := value.(type) {
	case map[string]any:
		if len(typed) == 0 {
			if path != "" {
				*entries = append(*entries, Entry{Path: path, Value: map[string]any{}, Redacted: redacted})
			}
			return
		}
		keys := slices.Sorted(maps.Keys(typed))
		for _, key := range keys {
			nextPath := key
			if path != "" {
				nextPath = path + "." + key
			}
			loopInput := strings.HasPrefix(path, LoopsConfigKey+"."+LoopInputsConfigKey+".")
			flattenConfigValue(
				entries,
				nextPath,
				typed[key],
				redacted || key == "env" || key == "secret_env" || key == toolSurfaceAuthLoginCommandKey ||
					(loopInput && configPathIsSecret([]string{key})),
			)
		}
	case []any:
		if len(typed) == 0 {
			if path != "" {
				*entries = append(*entries, Entry{Path: path, Value: []any{}, Redacted: redacted})
			}
			return
		}
		for i, item := range typed {
			flattenConfigValue(entries, fmt.Sprintf("%s[%d]", path, i), item, redacted)
		}
	default:
		if path != "" {
			if redacted {
				typed = RedactedValue()
			}
			*entries = append(*entries, Entry{Path: path, Value: typed, Redacted: redacted})
		}
	}
}

// maskLoopInputSecrets hides each Loop input default that has a secret name, so all readers of the map
// get the same mask.
func maskLoopInputSecrets(values map[string]any) {
	loops, ok := values[LoopsConfigKey].(map[string]any)
	if !ok {
		return
	}
	loopInputs, ok := loops[LoopInputsConfigKey].(map[string]any)
	if !ok {
		return
	}
	for _, inputs := range loopInputs {
		maskSecretKeys(inputs)
	}
}

func maskSecretKeys(value any) {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			if configPathIsSecret([]string{key}) {
				typed[key] = RedactedValue()
				continue
			}
			maskSecretKeys(child)
		}
	case []any:
		for _, item := range typed {
			maskSecretKeys(item)
		}
	}
}

func configPathHasArraySyntax(path []string) bool {
	for _, segment := range path {
		if strings.ContainsAny(segment, "[]") {
			return true
		}
	}
	return false
}

func configPathIsSecret(path []string) bool {
	for _, segment := range path {
		lower := strings.ToLower(strings.TrimSpace(segment))
		switch lower {
		case "env", "secret_env", "secret_ref", "client_secret_ref", toolSurfaceWebhookSecretRefKey:
			return true
		}
		if strings.Contains(lower, "secret") ||
			strings.Contains(lower, "token") ||
			strings.Contains(lower, "password") ||
			strings.Contains(lower, "authorization") {
			return true
		}
	}
	return false
}

func configPathIsTrustRoot(path []string) bool {
	if len(path) == 0 {
		return true
	}
	switch path[0] {
	case daemonConfigKey,
		string(MCPServerTransportHTTP),
		nativeAppsConfigKey,
		toolSurfacePermissionsKey,
		observabilityConfigKey,
		"log",
		toolSurfaceMCPServersKey,
		"autonomy":
		return true
	case browserConfigKey:
		return browserGlobalPath(path)
	case toolSurfaceHooksKey:
		return true
	case providersConfigKey:
		return providerConfigPathIsTrustRoot(path)
	case "tools":
		return toolsConfigPathIsTrustRoot(path)
	case SkillsDirName:
		return skillsConfigPathIsTrustRoot(path)
	case "extensions", vaultConfigKey:
		return true
	case AgentsDirName:
		// Per-agent overrides can raise a permission level, so only the operator writes them.
		return len(path) >= 2 && path[1] == AgentOverridesConfigKey
	case toolSurfaceMarketplaceKey:
		return len(path) >= 3 && path[1] == "catalog" && path[2] == configBaseURLKey
	case sessionConfigKey:
		// The dictation endpoint receives microphone audio, so agents must not redirect it.
		return len(path) >= 3 && path[1] == "voice" && path[2] == "endpoint"
	}
	return false
}

func providerConfigPathIsTrustRoot(path []string) bool {
	if len(path) < 3 {
		return false
	}
	return path[2] == toolSurfaceCommandKey || path[2] == toolSurfaceMCPServersKey
}

func toolsConfigPathIsTrustRoot(path []string) bool {
	if len(path) < 2 {
		return false
	}
	switch path[1] {
	case string(ToolsExternalDefaultEnabled), "hosted_mcp_enabled", "hosted_mcp", "policy":
		return true
	default:
		return false
	}
}

func skillsConfigPathIsTrustRoot(path []string) bool {
	if len(path) < 2 {
		return false
	}
	switch path[1] {
	case "sources", "custom_sources", "allowed_marketplace_hooks":
		return true
	default:
		return false
	}
}
