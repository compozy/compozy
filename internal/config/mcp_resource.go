package config

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/resources"
)

const (
	// MCPServerResourceKind is the canonical desired-state resource kind for MCP server records.
	MCPServerResourceKind     resources.ResourceKind = "mcp_server"
	mcpServerResourceMaxBytes                        = 256 << 10
)

// NewMCPServerResourceCodec builds the canonical MCP server resource codec.
func NewMCPServerResourceCodec() (resources.KindCodec[MCPServer], error) {
	return resources.NewJSONCodec(MCPServerResourceKind, mcpServerResourceMaxBytes, validateMCPServerSpec)
}

func validateMCPServerSpec(
	_ context.Context,
	scope resources.ResourceScope,
	spec MCPServer,
) (MCPServer, error) {
	normalizedScope := scope.Normalize()
	if err := normalizedScope.Validate("scope"); err != nil {
		return MCPServer{}, fmt.Errorf("config: validate mcp resource scope: %w", err)
	}

	if spec.Reference {
		return MCPServer{}, fmt.Errorf("MCP references are attachments, not server resources")
	}
	normalized := normalizeMCPServerResourceSpec(spec)
	if err := normalized.Validate("mcp_server"); err != nil {
		return MCPServer{}, fmt.Errorf("config: validate mcp resource spec: %w", err)
	}
	return normalized, nil
}

func normalizeMCPServerResourceSpec(spec MCPServer) MCPServer {
	normalized := cloneMCPServer(spec)
	normalized.Name = strings.TrimSpace(normalized.Name)
	normalized.Owner = strings.TrimSpace(normalized.Owner)
	normalized.RuntimeName = strings.TrimSpace(normalized.RuntimeName)
	normalized.Transport = MCPServerTransport(strings.TrimSpace(string(normalized.Transport)))
	normalized.Command = strings.TrimSpace(normalized.Command)
	normalized.CWD = strings.TrimSpace(normalized.CWD)
	normalized.HomePolicy = MCPHomePolicy(strings.TrimSpace(string(normalized.HomePolicy)))
	normalized.ToolTimeout = strings.TrimSpace(normalized.ToolTimeout)
	normalized.URL = strings.TrimSpace(normalized.URL)
	for idx, arg := range normalized.Args {
		normalized.Args[idx] = strings.TrimSpace(arg)
	}
	normalized.Auth = normalizeMCPAuthConfig(normalized.Auth)
	if len(normalized.Env) > 0 {
		keys := slices.Sorted(maps.Keys(normalized.Env))
		canonicalEnv := make(map[string]string, len(keys))
		for _, key := range keys {
			trimmedKey := strings.TrimSpace(key)
			if trimmedKey == "" {
				continue
			}
			canonicalEnv[trimmedKey] = strings.TrimSpace(normalized.Env[key])
		}
		if len(canonicalEnv) == 0 {
			normalized.Env = nil
		} else {
			normalized.Env = canonicalEnv
		}
	}
	if len(normalized.SecretEnv) > 0 {
		keys := slices.Sorted(maps.Keys(normalized.SecretEnv))
		canonicalSecretEnv := make(map[string]string, len(keys))
		for _, key := range keys {
			trimmedKey := strings.TrimSpace(key)
			if trimmedKey == "" {
				continue
			}
			canonicalSecretEnv[trimmedKey] = strings.TrimSpace(normalized.SecretEnv[key])
		}
		if len(canonicalSecretEnv) == 0 {
			normalized.SecretEnv = nil
		} else {
			normalized.SecretEnv = canonicalSecretEnv
		}
	}

	return normalized
}

func normalizeMCPAuthConfig(auth MCPAuthConfig) MCPAuthConfig {
	auth.Registration = MCPAuthRegistration(strings.TrimSpace(string(auth.Registration)))
	auth.IssuerURL = strings.TrimSpace(auth.IssuerURL)
	auth.ClientID = strings.TrimSpace(auth.ClientID)
	auth.ClientSecretRef = strings.TrimSpace(auth.ClientSecretRef)
	for idx, scope := range auth.Scopes {
		auth.Scopes[idx] = strings.TrimSpace(scope)
	}
	return auth
}
