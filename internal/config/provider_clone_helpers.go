package config

import (
	"maps"
	"slices"
)

func cloneProviders(src map[string]ProviderConfig) map[string]ProviderConfig {
	if src == nil {
		return nil
	}

	cloned := make(map[string]ProviderConfig, len(src))
	for name, provider := range src {
		cloned[name] = cloneProvider(provider)
	}

	return cloned
}

func cloneProvider(src ProviderConfig) ProviderConfig {
	cloned := src
	cloned.SessionEnv = maps.Clone(src.SessionEnv)
	cloned.AutoCompactWindow = cloneAutoCompactWindow(src.AutoCompactWindow)
	cloned.Models = cloneProviderModelsConfig(src.Models)
	cloned.SessionMCP = cloneBoolRef(src.SessionMCP)
	cloned.Enabled = cloneBoolRef(src.Enabled)
	cloned.CredentialSlots = slices.Clone(src.CredentialSlots)
	cloned.MCPServers = cloneMCPServers(src.MCPServers)
	cloned.Vertex = src.Vertex.Clone()
	return cloned
}

func cloneBoolRef(src *bool) *bool {
	if src == nil {
		return nil
	}
	return new(*src)
}

func cloneProviderCredentialSlots(src []ProviderCredentialSlot) []ProviderCredentialSlot {
	return slices.Clone(src)
}

func cloneMCPServers(src []MCPServer) []MCPServer {
	return cloneMCPServersWithCapacity(src, len(src))
}

func cloneMCPServersWithCapacity(src []MCPServer, capacity int) []MCPServer {
	if src == nil && capacity == 0 {
		return nil
	}

	if capacity < len(src) {
		capacity = len(src)
	}

	cloned := make([]MCPServer, len(src), capacity)
	for i, server := range src {
		cloned[i] = cloneMCPServer(server)
	}

	return cloned
}

func cloneMCPServer(src MCPServer) MCPServer {
	cloned := src
	cloned.Disabled = cloneBoolRef(src.Disabled)
	cloned.ReadOnlyTools = slices.Clone(src.ReadOnlyTools)
	cloned.InputValues = maps.Clone(src.InputValues)
	cloned.Args = slices.Clone(src.Args)
	cloned.Env = maps.Clone(src.Env)
	cloned.SecretEnv = maps.Clone(src.SecretEnv)
	cloned.Headers = maps.Clone(src.Headers)
	cloned.SecretHeaders = maps.Clone(src.SecretHeaders)
	cloned.Auth = cloneMCPAuthConfig(src.Auth)
	return cloned
}

func cloneMCPAuthConfig(src MCPAuthConfig) MCPAuthConfig {
	src.Scopes = slices.Clone(src.Scopes)
	return src
}

func mergeStringMaps(base map[string]string, overlay map[string]string) map[string]string {
	if len(base) == 0 && len(overlay) == 0 {
		return nil
	}

	merged := make(map[string]string, len(base)+len(overlay))
	maps.Copy(merged, base)
	maps.Copy(merged, overlay)

	return merged
}

func cloneStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}

	return append([]string(nil), values...)
}
