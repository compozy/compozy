package core

import (
	"maps"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/extensionmcp"
	settingspkg "github.com/compozy/compozy/internal/settings"
	"github.com/compozy/compozy/internal/vault"
)

func agentMCPAuthPayload(value compozyconfig.MCPAuthConfig) *contract.SettingsMCPAuthConfigViewPayload {
	if value.IsZero() {
		return nil
	}
	return &contract.SettingsMCPAuthConfigViewPayload{
		Registration:           strings.TrimSpace(string(value.Registration)),
		IssuerURL:              strings.TrimSpace(value.IssuerURL),
		ClientID:               strings.TrimSpace(value.ClientID),
		ClientSecretConfigured: strings.TrimSpace(value.ClientSecretRef) != "",
		Scopes:                 cloneStrings(value.Scopes),
	}
}

func settingsMCPServerItemPayloads(values []settingspkg.MCPServerItem) []contract.SettingsMCPServerItemPayload {
	if len(values) == 0 {
		return []contract.SettingsMCPServerItemPayload{}
	}
	payloads := make([]contract.SettingsMCPServerItemPayload, 0, len(values))
	for i := range values {
		value := &values[i]
		payloads = append(payloads, contract.SettingsMCPServerItemPayload{
			Disabled:         value.Disabled,
			DefinitionSource: value.DefinitionSource,
			Approval: contract.SettingsMCPApprovalStatePayload{
				Reason:           value.Approval.Reason,
				Required:         value.Approval.Required,
				State:            value.Approval.State,
				DefinitionDigest: value.Approval.DefinitionDigest,
			},
			CallableInSessions: value.CallableInSessions,
			HeadersConfigured:  value.HeadersConfigured,
			ReadOnlyTools:      cloneStrings(value.ReadOnlyToolNames()),
			Name:               strings.TrimSpace(value.Name),
			Owner:              vault.NormalizeMCPOwner(value.Owner),
			RuntimeName:        settingsMCPRuntimeName(value),
			Override:           settingsMCPExtensionOverridePayload(value.Override),
			Transport:          strings.TrimSpace(string(value.Transport)),
			Command:            strings.TrimSpace(value.Command),
			Args:               cloneStrings(value.Args),
			EnvKeys:            cloneStrings(value.EnvKeys),
			SecretEnvKeys:      cloneStrings(value.SecretEnvKeys),
			CWD:                value.CWD,
			HomePolicy:         string(value.HomePolicy),
			ToolTimeout:        value.ToolTimeout,
			Launch:             settingsMCPLaunchPayload(value.Launch),
			URL:                strings.TrimSpace(value.URL),
			Auth:               settingsMCPAuthConfigPayload(value.Auth, value.ClientSecretConfigured),
			AuthStatus:         settingsMCPAuthStatusPayload(value.AuthStatus),
			RuntimeStatus:      settingsMCPServerRuntimeStatusPayload(value.RuntimeStatus),
			Scope:              contract.SettingsScopeKind(value.Scope),
			WorkspaceID:        strings.TrimSpace(value.WorkspaceID),
			Profile:            strings.TrimSpace(value.ProfileName),
			CatalogEntry:       strings.TrimSpace(value.CatalogEntry),
			CatalogVersion:     strings.TrimSpace(value.CatalogVersion),
			SourceMetadata:     settingsSourceMetadataPayload(value.SourceMetadata),
		})
	}
	return payloads
}

func settingsMCPLaunchPayload(value *settingspkg.MCPLaunch) *contract.SettingsMCPLaunchPayload {
	if value == nil {
		return nil
	}
	return &contract.SettingsMCPLaunchPayload{
		Folder: value.Folder, FolderError: value.FolderError,
		Home: string(value.Home), HomeFolder: value.HomeFolder,
	}
}

func settingsMCPServerRuntimeStatusPayload(
	value *settingspkg.MCPServerRuntimeStatus,
) *contract.SettingsMCPServerRuntimeStatusPayload {
	if value == nil {
		return nil
	}
	return &contract.SettingsMCPServerRuntimeStatusPayload{
		ObservedAt:      value.ObservedAt,
		Checking:        value.Checking,
		FailureClass:    value.FailureClass,
		Configured:      value.Configured,
		Initialized:     value.Initialized,
		State:           strings.TrimSpace(string(value.State)),
		Probe:           strings.TrimSpace(string(value.Probe)),
		ToolCount:       value.ToolCount,
		ProtocolVersion: strings.TrimSpace(value.ProtocolVersion),
		Reason:          strings.TrimSpace(value.Reason),
		Diagnostic:      strings.TrimSpace(value.Diagnostic),
	}
}

func settingsMCPAuthConfigPayload(
	value compozyconfig.MCPAuthConfig,
	clientSecretConfigured bool,
) *contract.SettingsMCPAuthConfigViewPayload {
	if value.IsZero() {
		return nil
	}
	return &contract.SettingsMCPAuthConfigViewPayload{
		Registration:           strings.TrimSpace(string(value.Registration)),
		IssuerURL:              strings.TrimSpace(value.IssuerURL),
		ClientID:               strings.TrimSpace(value.ClientID),
		ClientSecretConfigured: clientSecretConfigured,
		Scopes:                 cloneStrings(value.Scopes),
	}
}

func mcpSecretPreservationFromPayload(
	payload *contract.SettingsMCPSecretPreservationPayload,
) settingspkg.MCPSecretPreservation {
	if payload == nil {
		return settingspkg.MCPSecretPreservation{}
	}
	return settingspkg.MCPSecretPreservation{
		SecretEnv:         cloneStrings(payload.SecretEnv),
		OAuthClientSecret: payload.OAuthClientSecret,
	}
}

func mcpSecretValuesFromPayload(payload *contract.SettingsMCPSecretValuesPayload) settingspkg.MCPSecretValues {
	if payload == nil {
		return settingspkg.MCPSecretValues{}
	}
	var oauthClientSecret *string
	if payload.OAuthClientSecret != nil {
		oauthClientSecret = new(*payload.OAuthClientSecret)
	}
	return settingspkg.MCPSecretValues{
		SecretEnv:         cloneStringMap(payload.SecretEnv),
		OAuthClientSecret: oauthClientSecret,
	}
}

func settingsMCPRuntimeName(value *settingspkg.MCPServerItem) string {
	if name := strings.TrimSpace(value.RuntimeName); name != "" {
		return name
	}
	return strings.TrimSpace(value.Name)
}

func settingsMCPExtensionOverridePayload(value *extensionmcp.Override) *contract.SettingsMCPExtensionOverridePayload {
	if value == nil {
		return nil
	}
	return &contract.SettingsMCPExtensionOverridePayload{
		Env:     maps.Clone(value.Env),
		Headers: maps.Clone(value.Headers),
		URL:     value.URL,
	}
}
