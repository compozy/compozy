package config

import (
	"fmt"

	"strings"
)

func validateResolvedProvider(name string, provider ProviderConfig) error {
	if err := ValidateAutoCompactWindow(
		provider.AutoCompactWindow,
		"providers."+name+".auto_compact_window",
	); err != nil {
		return err
	}
	if IsUnrestrictedACPMode(provider.RuntimeProviderName(name), strings.TrimSpace(provider.ReviewerMode)) {
		return fmt.Errorf("providers.%s.reviewer_mode cannot select unrestricted mode %q", name, provider.ReviewerMode)
	}
	if err := provider.SteerCapability.Validate(fmt.Sprintf("providers.%s.steer_capability", name)); err != nil {
		return err
	}
	if strings.TrimSpace(provider.Command) == "" {
		return fmt.Errorf("provider %q command is required", name)
	}
	if err := provider.Models.Validate(fmt.Sprintf("providers.%s.models", name)); err != nil {
		return err
	}
	if err := provider.EffectiveHarness().Validate(fmt.Sprintf("providers.%s.harness", name)); err != nil {
		return err
	}
	if err := provider.EffectiveAuthMode().Validate(fmt.Sprintf("providers.%s.auth_mode", name)); err != nil {
		return err
	}
	if err := validateProviderLaunchPolicies(name, provider); err != nil {
		return err
	}
	if err := ValidateACPMethod(provider.AuthACPMethod, fmt.Sprintf("providers.%s.auth_acp_method", name)); err != nil {
		return err
	}
	if err := validateProviderACPAuthentication(name, provider); err != nil {
		return err
	}
	if provider.EffectiveHarness() == ProviderHarnessPiACP &&
		strings.TrimSpace(provider.RuntimeProviderName(name)) == "" {
		return fmt.Errorf("providers.%s.runtime_provider is required for pi_acp providers", name)
	}
	slots, err := validateProviderAuthSlots(name, provider)
	if err != nil {
		return err
	}
	for i, slot := range slots {
		if err := slot.Validate(fmt.Sprintf("providers.%s.credential_slots[%d]", name, i)); err != nil {
			return err
		}
	}

	if err := validateProviderVertex(name, provider); err != nil {
		return err
	}

	if err := rejectConfiguredMCPReferences(provider.MCPServers); err != nil {
		return err
	}
	for i, server := range provider.MCPServers {
		if err := server.Validate(fmt.Sprintf("providers.%s.mcp_servers[%d]", name, i)); err != nil {
			return err
		}
	}

	return provider.SessionEnv.Validate("providers." + name + ".session_env")
}

func validateProviderAuthSlots(name string, provider ProviderConfig) ([]ProviderCredentialSlot, error) {
	authMode := provider.EffectiveAuthMode()
	slots := provider.EffectiveLaunchCredentialSlots()
	if builtinNativeAuthProvider(name) && provider.AuthMode == "" && len(provider.EffectiveCredentialSlots()) > 0 {
		return nil, fmt.Errorf(
			"providers.%s.auth_mode must be %q before credential_slots can override native CLI authentication",
			name,
			ProviderAuthModeBoundSecret,
		)
	}
	switch authMode {
	case ProviderAuthModeBoundSecret:
		if len(slots) == 0 {
			return nil, fmt.Errorf("providers.%s.credential_slots is required when auth_mode is bound_secret", name)
		}
	case ProviderAuthModeNativeCLI:
		if len(slots) > 0 {
			return nil, fmt.Errorf(
				"providers.%s.credential_slots requires auth_mode = %q; native_cli uses provider-owned login state",
				name,
				ProviderAuthModeBoundSecret,
			)
		}
	case ProviderAuthModeNone:
		if len(slots) > 0 {
			return nil, fmt.Errorf("providers.%s.credential_slots cannot be set when auth_mode is none", name)
		}
		if strings.TrimSpace(provider.AuthStatusCmd) != "" {
			return nil, fmt.Errorf("providers.%s.auth_status_command cannot be set when auth_mode is none", name)
		}
		if strings.TrimSpace(provider.AuthLoginCmd) != "" {
			return nil, fmt.Errorf("providers.%s.auth_login_command cannot be set when auth_mode is none", name)
		}
		if provider.EffectiveACPMethod() != "" {
			return nil, fmt.Errorf("providers.%s.auth_acp_method cannot be set when auth_mode is none", name)
		}
	}
	return slots, nil
}

func builtinNativeAuthProvider(name string) bool {
	builtin, ok := builtinProviders[name]
	return ok && builtin.EffectiveAuthMode() == ProviderAuthModeNativeCLI
}

func mergeMCPServerInto(merged *MCPServer, override MCPServer) {
	if override.Disabled != nil {
		merged.Disabled = new(*override.Disabled)
	}
	if override.DefinitionSource != "" {
		merged.DefinitionSource = override.DefinitionSource
	}
	if strings.TrimSpace(override.Name) != "" {
		merged.Name = override.Name
	}
	if override.Transport != "" {
		merged.Transport = override.Transport
	}
	if strings.TrimSpace(override.Command) != "" {
		merged.Command = override.Command
	}
	if len(override.Args) > 0 {
		merged.Args = append([]string(nil), override.Args...)
	}
	if len(override.Env) > 0 {
		merged.Env = mergeStringMaps(merged.Env, override.Env)
	}
	if len(override.SecretEnv) > 0 {
		merged.SecretEnv = mergeStringMaps(merged.SecretEnv, override.SecretEnv)
	}
	if strings.TrimSpace(override.URL) != "" {
		merged.URL = override.URL
	}
	if !override.Auth.IsZero() {
		merged.Auth = mergeMCPAuthConfig(merged.Auth, override.Auth)
	}
	if strings.TrimSpace(override.CatalogEntry) != "" {
		merged.CatalogEntry = override.CatalogEntry
	}
	if strings.TrimSpace(override.CatalogVersion) != "" {
		merged.CatalogVersion = override.CatalogVersion
	}
}

func mergeMCPAuthConfig(base MCPAuthConfig, override MCPAuthConfig) MCPAuthConfig {
	merged := cloneMCPAuthConfig(base)
	if override.Registration != "" {
		merged.Registration = override.Registration
	}
	if strings.TrimSpace(override.IssuerURL) != "" {
		merged.IssuerURL = override.IssuerURL
	}
	if strings.TrimSpace(override.ClientID) != "" {
		merged.ClientID = override.ClientID
	}
	if strings.TrimSpace(override.ClientSecretRef) != "" {
		merged.ClientSecretRef = override.ClientSecretRef
	}
	if len(override.Scopes) > 0 {
		merged.Scopes = append([]string(nil), override.Scopes...)
	}
	return merged
}

func validateProviderACPAuthentication(name string, provider ProviderConfig) error {
	if provider.EffectiveACPMethod() != "" {
		if provider.EffectiveHarness() != ProviderHarnessACP {
			return fmt.Errorf("providers.%s.auth_acp_method requires harness = %q", name, ProviderHarnessACP)
		}
		if provider.EffectiveAuthMode() != ProviderAuthModeNativeCLI {
			return fmt.Errorf(
				"providers.%s.auth_acp_method requires auth_mode = %q",
				name,
				ProviderAuthModeNativeCLI,
			)
		}
	}
	return nil
}

func validateSessionMCPTransport(provider ProviderConfig, path string) error {
	switch provider.SessionMCPTransport {
	case "", MCPServerTransportStdio:
		return nil
	case MCPServerTransportHTTP:
		if provider.EffectiveHarness() != ProviderHarnessACP {
			return fmt.Errorf("%s = %q requires harness = %q", path, MCPServerTransportHTTP, ProviderHarnessACP)
		}
		return nil
	default:
		return fmt.Errorf("%s must be one of stdio or http", path)
	}
}

// validateProviderLaunchPolicies checks the environment, home, no-auth, and
// session MCP delivery policies that shape a provider launch.
func validateProviderLaunchPolicies(name string, provider ProviderConfig) error {
	if err := validateRuntimeMCP(name, provider); err != nil {
		return err
	}
	if err := provider.EffectiveEnvPolicy().Validate(fmt.Sprintf("providers.%s.env_policy", name)); err != nil {
		return err
	}
	if err := provider.EffectiveHomePolicy().Validate(fmt.Sprintf("providers.%s.home_policy", name)); err != nil {
		return err
	}
	if err := provider.EffectiveNoneSecurity().Validate(fmt.Sprintf("providers.%s.none_security", name)); err != nil {
		return err
	}
	return validateSessionMCPTransport(provider, fmt.Sprintf("providers.%s.session_mcp_transport", name))
}
