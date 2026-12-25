package config

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/mcppolicy"
	"github.com/compozy/compozy/internal/vault"
)

// Validate ensures the MCP server entry is usable.
func (s MCPServer) Validate(path string) error {
	transport := s.EffectiveTransport()
	var err error
	s, err = s.validateInputValues(path)
	if err != nil {
		return err
	}

	if err := ValidateMCPServerName(s.Name); err != nil {
		return fmt.Errorf("%s.name: %w", path, err)
	}
	if s.Reference {
		return s.validateReference(path)
	}
	if err := vault.ValidateMCPOwner(s.Owner); err != nil {
		return fmt.Errorf("%s.owner: %w", path, err)
	}
	if s.RuntimeName != "" {
		if err := ValidateMCPServerName(s.RuntimeName); err != nil {
			return fmt.Errorf("%s.runtime_name: %w", path, err)
		}
	}
	if err := transport.Validate(path + ".transport"); err != nil {
		return err
	}
	if err := s.Auth.Validate(path + ".auth"); err != nil {
		return err
	}
	if err := validateMCPServerTransportFields(path, transport, s); err != nil {
		return err
	}
	if err := s.validateLaunchFields(path, transport); err != nil {
		return err
	}
	if err := s.validateInputEnvironment(path, transport); err != nil {
		return err
	}

	if transport == MCPServerTransportStdio {
		return nil
	}
	return validateRemoteMCPServer(path, s)
}

func (s MCPServer) validateReference(path string) error {
	if s.Command != "" || s.URL != "" || s.Transport != "" || s.CatalogEntry != "" || s.CatalogVersion != "" ||
		len(s.Args)+len(s.Env)+len(s.SecretEnv)+len(s.Headers)+len(s.SecretHeaders)+len(s.InputValues) > 0 ||
		s.CWD != "" || s.HomePolicy != "" || s.ToolTimeout != "" || !s.Auth.IsZero() {
		return fmt.Errorf("%s: a reference must contain only name and reference", path)
	}
	return nil
}

func validateMCPServerTransportFields(path string, transport MCPServerTransport, server MCPServer) error {
	if transport == MCPServerTransportStdio {
		return validateStdioMCPServerFields(path, server)
	}
	return validateRemoteMCPServerFields(path, transport, server)
}

func validateStdioMCPServerFields(path string, server MCPServer) error {
	switch {
	case strings.TrimSpace(server.Command) == "":
		return fmt.Errorf("%s.command is required", path)
	case strings.TrimSpace(server.URL) != "":
		return fmt.Errorf("%s.url requires remote transport", path)
	case !server.Auth.IsZero():
		return fmt.Errorf("%s.auth is only valid for remote MCP servers", path)
	case len(server.Headers) > 0:
		return fmt.Errorf("%s.headers is only valid for remote MCP servers", path)
	case len(server.SecretHeaders) > 0:
		return fmt.Errorf("%s.secret_headers is only valid for remote MCP servers", path)
	}
	return nil
}

func validateRemoteMCPServerFields(path string, transport MCPServerTransport, server MCPServer) error {
	switch {
	case strings.TrimSpace(server.URL) == "":
		return fmt.Errorf("%s.url is required for %s transport", path, transport)
	case strings.TrimSpace(server.Command) != "":
		return fmt.Errorf("%s.command is only valid for stdio transport", path)
	case len(server.Args) > 0:
		return fmt.Errorf("%s.args is only valid for stdio transport", path)
	case len(server.Env) > 0:
		return fmt.Errorf("%s.env is only valid for stdio transport", path)
	case strings.TrimSpace(server.CWD) != "":
		return fmt.Errorf("%s.cwd is only valid for stdio transport", path)
	case len(server.SecretEnv) > 0:
		return fmt.Errorf("%s.secret_env is only valid for stdio transport", path)
	}
	return nil
}

func validateRemoteMCPServer(path string, server MCPServer) error {
	if err := mcppolicy.ValidateRemoteURL(server.URL); err != nil {
		return fmt.Errorf("%s.url: %w", path, err)
	}
	fixed, bound := mcppolicy.InputHeaders(
		server.Headers,
		func(name string) bool {
			_, declared := server.InputValues[name]
			return declared && mcppolicy.SecretInputName(name)
		},
	)
	maps.Copy(bound, server.SecretHeaders)
	if err := mcppolicy.ValidateHeaders(
		fixed,
		bound,
		mcppolicy.SourceOperatorSecret,
		server.Auth.Enabled(),
	); err != nil {
		return fmt.Errorf("%s.headers: %w", path, err)
	}
	return nil
}

// Validate ensures remote MCP OAuth configuration has enough metadata to run
// the authorization-code flow without placing token material in config files.
func (a MCPAuthConfig) Validate(path string) error {
	if a.IsZero() {
		return nil
	}
	registration := cmp.Or(a.Registration, MCPAuthRegistrationAuto)
	switch registration {
	case MCPAuthRegistrationAuto:
		if strings.TrimSpace(a.ClientID) != "" ||
			strings.TrimSpace(a.ClientSecretRef) != "" {
			return fmt.Errorf(
				"%s client_id and client_secret_ref require registration = %q",
				path,
				MCPAuthRegistrationPreRegistered,
			)
		}
		if strings.TrimSpace(a.IssuerURL) != "" {
			if err := ValidateMCPOAuthURL(path+".issuer_url", a.IssuerURL); err != nil {
				return err
			}
		}
	case MCPAuthRegistrationPreRegistered:
		if strings.TrimSpace(a.ClientID) == "" {
			return fmt.Errorf(
				"%s.client_id is required for registration = %q",
				path,
				MCPAuthRegistrationPreRegistered,
			)
		}
		if strings.TrimSpace(a.IssuerURL) != "" {
			if err := ValidateMCPOAuthURL(path+".issuer_url", a.IssuerURL); err != nil {
				return err
			}
		}
		if strings.TrimSpace(a.ClientSecretRef) != "" {
			if err := validateOAuthClientSecretRef(a.ClientSecretRef); err != nil {
				return fmt.Errorf("%s.client_secret_ref is invalid: %w", path, err)
			}
		}
	default:
		return fmt.Errorf(
			"%s.registration must be one of %q or %q",
			path,
			MCPAuthRegistrationAuto,
			MCPAuthRegistrationPreRegistered,
		)
	}
	seenScopes := make(map[string]struct{}, len(a.Scopes))
	for idx, scope := range a.Scopes {
		trimmed := strings.TrimSpace(scope)
		if trimmed == "" {
			return fmt.Errorf("%s.scopes[%d] is required", path, idx)
		}
		if _, exists := seenScopes[trimmed]; exists {
			return fmt.Errorf("%s.scopes[%d] duplicates %q", path, idx, trimmed)
		}
		seenScopes[trimmed] = struct{}{}
	}
	return nil
}

// Validate ensures global MCP OAuth client configuration is safe to use.
func (c MCPOAuthConfig) Validate(path string) error {
	if value := strings.TrimSpace(c.ClientMetadataURL); value != "" {
		if err := ValidateMCPClientMetadataURL(path+".client_metadata_url", value); err != nil {
			return err
		}
	}
	if value := strings.TrimSpace(c.RedirectURI); value != "" {
		if err := ValidateMCPOAuthURL(path+".redirect_uri", value); err != nil {
			return err
		}
	}
	return nil
}

// ValidateMCPClientMetadataURL enforces the public CIMD URL contract used by MCP OAuth.
func ValidateMCPClientMetadataURL(path string, raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(parsed.Scheme, "https") || parsed.Host == "" ||
		parsed.Path == "" || parsed.Path == "/" || parsed.User != nil {
		return fmt.Errorf("%s must be a non-root HTTPS URL without credentials", path)
	}
	return nil
}

// Validate ensures global MCP configuration is safe to use.
func (c MCPConfig) Validate() error {
	if err := c.OAuth.Validate("mcp.oauth"); err != nil {
		return err
	}
	if c.StatusProbeTimeout <= 0 {
		return errors.New("mcp.status_probe_timeout must be a positive duration")
	}
	if err := c.Stdio.Validate("mcp.stdio"); err != nil {
		return err
	}
	return validateMCPToolTimeout("mcp.tool_call_timeout", c.ToolCallTimeout)
}

// Validate ensures stdio MCP process reuse bounds are usable.
func (c MCPStdioConfig) Validate(path string) error {
	for _, field := range []struct {
		name  string
		value time.Duration
	}{
		{name: "idle_timeout", value: c.IdleTimeout},
		{name: "connect_timeout", value: c.ConnectTimeout},
	} {
		if field.value <= 0 {
			return fmt.Errorf("%s.%s must be a positive duration", path, field.name)
		}
	}
	if c.MaxConcurrentCalls < 1 || c.MaxConcurrentCalls > MaxMCPStdioMaxConcurrentCalls {
		return fmt.Errorf(
			"%s.max_concurrent_calls must be between 1 and %d", path, MaxMCPStdioMaxConcurrentCalls,
		)
	}
	return nil
}

func validateStdioMCPEnv(
	path string,
	transport MCPServerTransport,
	env map[string]string,
	secretEnv map[string]string,
	owner string,
) error {
	if transport != MCPServerTransportStdio {
		return nil
	}
	for key := range env {
		if err := ValidateMCPStdioEnvName(path+".env", key, false); err != nil {
			return err
		}
	}
	for key := range secretEnv {
		if err := ValidateMCPStdioEnvName(path+".secret_env", key, true); err != nil {
			return err
		}
	}
	for key, ref := range secretEnv {
		if err := validateMCPServerSecretRef(ref, owner); err != nil {
			return fmt.Errorf("%s.secret_env.%s is invalid: %w", path, key, err)
		}
	}
	return nil
}

func validateMCPServerSecretRef(ref, owner string) error {
	normalized := vault.NormalizeRef(ref)
	if !strings.HasPrefix(normalized, "vault:extensions/") {
		return vault.ValidateRefNamespace(normalized, "mcp")
	}
	extension, ok := strings.CutPrefix(vault.NormalizeMCPOwner(owner), "extension:")
	if !ok {
		return fmt.Errorf("extension secret references require an extension owner")
	}
	return vault.ValidateExtensionSecretRefOwner(normalized, extension)
}

// ValidateMCPServerName enforces the identity grammar shared by settings and auth targets.
func ValidateMCPServerName(name string) error {
	trimmed := strings.TrimSpace(name)
	switch {
	case trimmed == "":
		return fmt.Errorf("server name is required")
	case strings.ContainsRune(trimmed, '\x00'):
		return fmt.Errorf("server name cannot contain NUL")
	case strings.Contains(trimmed, "/"):
		return fmt.Errorf("server name cannot contain a slash")
	default:
		return nil
	}
}

// ValidateMCPStdioEnvName enforces the runtime policy for one catalog or config env declaration.
func ValidateMCPStdioEnvName(path string, name string, secret bool) error {
	trimmed := strings.TrimSpace(name)
	if !vault.EnvNamePattern.MatchString(trimmed) {
		return fmt.Errorf("%s.%s must be an environment variable name", path, trimmed)
	}
	if forbiddenStdioMCPEnvKey(trimmed) {
		return fmt.Errorf("%s.%s is forbidden for stdio MCP servers", path, trimmed)
	}
	if !secret && vault.SecretLikeEnvName(trimmed) {
		return fmt.Errorf("%s.%s must move secret-like values to secret_env", path, trimmed)
	}
	return nil
}

// ValidateMCPOAuthURL enforces HTTPS for OAuth endpoints except on loopback hosts.
func ValidateMCPOAuthURL(path string, raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.User != nil {
		return fmt.Errorf("%s must be an absolute HTTP(S) URL without credentials", path)
	}
	switch parsed.Scheme {
	case urlSchemeHTTPS:
		return nil
	case marketplaceSchemeHTTP:
		if mcpLoopbackHost(parsed.Hostname()) {
			return nil
		}
		return fmt.Errorf("%s must use https unless host is loopback", path)
	default:
		return fmt.Errorf("%s must use https", path)
	}
}

func mcpLoopbackHost(host string) bool {
	normalized := strings.Trim(strings.TrimSpace(host), "[]")
	if strings.EqualFold(normalized, "localhost") {
		return true
	}
	ip := net.ParseIP(normalized)
	return ip != nil && ip.IsLoopback()
}

func forbiddenStdioMCPEnvKey(key string) bool {
	normalized := strings.ToUpper(strings.TrimSpace(key))
	switch normalized {
	case providerNodeOptionsValue, "PYTHONPATH", "PYTHONHOME", "LD_PRELOAD":
		return true
	default:
		return strings.HasPrefix(normalized, "DYLD_")
	}
}

func validateOAuthClientSecretRef(ref string) error {
	if strings.HasPrefix(ref, "vault:extensions/") {
		return vault.ValidateRefNamespace(ref, "extensions")
	}
	return vault.ValidateRefNamespace(ref, "mcp")
}

func (s MCPServer) validateInputValues(path string) (MCPServer, error) {
	for name, input := range s.InputValues {
		if !mcppolicy.ValidInputName(name) {
			return MCPServer{}, fmt.Errorf("%s: invalid input name", path)
		}
		if mcppolicy.SecretInputName(name) && input.Value != "" {
			return MCPServer{}, fmt.Errorf("%s: secret input requires a reference", path)
		}
		if input.SecretRef != "" {
			if err := validateMCPServerSecretRef(input.SecretRef, s.Owner); err != nil {
				return MCPServer{}, fmt.Errorf("%s: invalid input reference", path)
			}
		}
	}
	if len(s.InputValues) > 0 {
		rendered, _, err := s.RenderInputs(func(string) (string, error) { return "input.example", nil })
		if err != nil {
			return MCPServer{}, err
		}
		s.URL = rendered.URL
		s.Auth.IssuerURL = rendered.Auth.IssuerURL
	}
	if strings.HasPrefix(s.Auth.ClientSecretRef, "vault:extensions/") {
		if err := validateMCPServerSecretRef(s.Auth.ClientSecretRef, s.Owner); err != nil {
			return MCPServer{}, err
		}
	}
	return s, nil
}

func (s MCPServer) validateInputEnvironment(path string, transport MCPServerTransport) error {
	fixedEnv, boundEnv := mcppolicy.InputHeaders(
		s.Env,
		func(name string) bool {
			_, declared := s.InputValues[name]
			return declared && mcppolicy.SecretInputName(name)
		},
	)
	for key := range boundEnv {
		if err := ValidateMCPStdioEnvName(path+".env", key, true); err != nil {
			return err
		}
	}
	if err := validateStdioMCPEnv(path, transport, fixedEnv, s.SecretEnv, s.Owner); err != nil {
		return err
	}
	return nil
}
