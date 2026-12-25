package settings

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/extensionmcp"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/vault"
)

// MCPServerItem is one MCP server collection row.
type MCPServerItem struct {
	Disabled               bool
	Approval               MCPApprovalState
	CallableInSessions     bool
	readOnlyTools          *[]string
	Owner                  string
	RuntimeName            string
	Override               *extensionmcp.Override
	Name                   string
	Transport              compozyconfig.MCPServerTransport
	Command                string
	Args                   []string
	EnvKeys                []string
	SecretEnvKeys          []string
	CWD                    string
	HomePolicy             compozyconfig.MCPHomePolicy
	ToolTimeout            string
	Launch                 *MCPLaunch
	URL                    string
	Auth                   compozyconfig.MCPAuthConfig
	HeadersConfigured      bool
	ClientSecretConfigured bool
	AuthStatus             *mcpauth.Status
	RuntimeStatus          *MCPServerRuntimeStatus
	Scope                  ScopeKind
	WorkspaceID            string
	ProfileName            string
	CatalogEntry           string
	CatalogVersion         string
	DefinitionSource       string
	SourceMetadata         SourceMetadata
}

func baseMCPServerItem(
	effective mcpSourceEntry,
	entries []mcpSourceEntry,
	scope ScopeKind,
	workspaceID string,
	profileName string,
) MCPServerItem {
	profileName = strings.TrimSpace(profileName)
	shadowed := make([]SourceRef, 0, len(entries)-1)
	for idx := len(entries) - 2; idx >= 0; idx-- {
		shadowed = append(shadowed, entries[idx].Source)
	}
	auth := effective.Server.Auth
	clientSecretConfigured := strings.TrimSpace(auth.ClientSecretRef) != ""
	auth.ClientSecretRef = ""
	return MCPServerItem{
		Disabled:               effective.Server.IsDisabled(),
		Name:                   effective.Server.Name,
		DefinitionSource:       effective.Server.DefinitionSource,
		readOnlyTools:          new(slices.Clone(effective.Server.ReadOnlyTools)),
		Owner:                  vault.NormalizeMCPOwner(effective.Server.Owner),
		RuntimeName:            effective.Server.EffectiveRuntimeName(),
		Transport:              effective.Server.EffectiveTransport(),
		Command:                effective.Server.Command,
		Args:                   append([]string(nil), effective.Server.Args...),
		EnvKeys:                mcpEnvKeys(effective.Server.Env),
		SecretEnvKeys:          mcpSecretEnvKeys(effective.Server.SecretEnv),
		HeadersConfigured:      len(effective.Server.Headers) > 0 || len(effective.Server.SecretHeaders) > 0,
		CWD:                    strings.TrimSpace(effective.Server.CWD),
		HomePolicy:             effective.Server.HomePolicy,
		ToolTimeout:            strings.TrimSpace(effective.Server.ToolTimeout),
		URL:                    strings.TrimSpace(effective.Server.URL),
		Auth:                   auth,
		ClientSecretConfigured: clientSecretConfigured,
		Scope:                  scope,
		WorkspaceID:            workspaceID,
		ProfileName:            profileName,
		CatalogEntry:           strings.TrimSpace(effective.Server.CatalogEntry),
		CatalogVersion:         strings.TrimSpace(effective.Server.CatalogVersion),
		SourceMetadata: SourceMetadata{
			EffectiveSource:  effective.Source,
			ShadowedSources:  shadowed,
			AvailableTargets: availableTargetsForScope(scope),
		},
	}
}

func mcpEnvKeys(env map[string]string) []string {
	if len(env) == 0 {
		return nil
	}
	keys := make([]string, 0, len(env))
	for key := range env {
		if trimmed := strings.TrimSpace(key); trimmed != "" {
			keys = append(keys, trimmed)
		}
	}
	slices.Sort(keys)
	return keys
}

func mcpSecretEnvKeys(secretEnv map[string]string) []string {
	if len(secretEnv) == 0 {
		return nil
	}
	keys := make([]string, 0, len(secretEnv))
	for key := range secretEnv {
		if trimmed := strings.TrimSpace(key); trimmed != "" {
			keys = append(keys, trimmed)
		}
	}
	slices.Sort(keys)
	return keys
}

func cloneMCPServerItem(source *MCPServerItem) MCPServerItem {
	value := *source
	if value.readOnlyTools != nil {
		value.readOnlyTools = new(slices.Clone(*value.readOnlyTools))
	}
	if value.Override != nil {
		override := *value.Override
		override.Env, override.Headers = maps.Clone(override.Env), maps.Clone(override.Headers)
		value.Override = &override
	}
	value.Args = append([]string(nil), value.Args...)
	value.EnvKeys = append([]string(nil), value.EnvKeys...)
	value.SecretEnvKeys = append([]string(nil), value.SecretEnvKeys...)
	value.Auth.Scopes = append([]string(nil), value.Auth.Scopes...)
	if value.AuthStatus != nil {
		status := *value.AuthStatus
		status.Scopes = append([]string(nil), value.AuthStatus.Scopes...)
		if value.AuthStatus.ExpiresAt != nil {
			status.ExpiresAt = new(*value.AuthStatus.ExpiresAt)
		}
		if value.AuthStatus.UpdatedAt != nil {
			status.UpdatedAt = new(*value.AuthStatus.UpdatedAt)
		}
		value.AuthStatus = &status
	}
	if value.Launch != nil {
		value.Launch = new(*value.Launch)
	}
	if value.RuntimeStatus != nil {
		value.RuntimeStatus = new(*value.RuntimeStatus)
	}
	value.SourceMetadata = cloneSourceMetadata(value.SourceMetadata)
	return value
}

func committedMCPServerItem(
	server compozyconfig.MCPServer,
	scope ScopeKind,
	workspaceID string,
	profileName string,
	target WriteTargetKind,
	sources map[string][]mcpSourceEntry,
) MCPServerItem {
	committed := mcpSourceEntry{
		Source: sourceRefForWriteTarget(target, workspaceID, profileName),
		Target: target,
		Server: server,
	}
	entries := append([]mcpSourceEntry(nil), sources[strings.TrimSpace(server.Name)]...)
	replaced := false
	for idx := range entries {
		if entries[idx].Target == target {
			entries[idx] = committed
			replaced = true
			break
		}
	}
	if !replaced {
		entries = append(entries, committed)
	}
	slices.SortStableFunc(entries, func(left, right mcpSourceEntry) int {
		return cmp.Compare(mcpSourcePrecedence(left.Target), mcpSourcePrecedence(right.Target))
	})
	return baseMCPServerItem(entries[len(entries)-1], entries, scope, workspaceID, profileName)
}

func mcpSourcePrecedence(target WriteTargetKind) int {
	switch target {
	case WriteTargetGlobalConfig:
		return 0
	case WriteTargetGlobalMCPSidecar:
		return 1
	case WriteTargetProfileConfig:
		return 2
	case WriteTargetProfileMCPSidecar:
		return 3
	case WriteTargetWorkspaceConfig:
		return 4
	case WriteTargetWorkspaceMCPSidecar:
		return 5
	case WriteTargetWorkspaceProfileConfig:
		return 6
	case WriteTargetWorkspaceProfileMCPSidecar:
		return 7
	default:
		return -1
	}
}

func cloneMCPServerItemPointer(value *MCPServerItem) *MCPServerItem {
	if value == nil {
		return nil
	}
	return new(cloneMCPServerItem(value))
}

func (value *MCPServerItem) ReadOnlyToolNames() []string {
	if value.readOnlyTools == nil {
		return nil
	}
	return *value.readOnlyTools
}
