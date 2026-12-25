package config

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
)

const (
	// DefaultMCPToolCallTimeout bounds one MCP tool call after the request goes to the server.
	DefaultMCPToolCallTimeout = 5 * time.Minute
	// MaxMCPToolCallTimeout caps every configurable MCP tool call limit.
	MaxMCPToolCallTimeout = 24 * time.Hour
)

// MCPHomePolicy selects the home folder that a stdio MCP server process gets.
type MCPHomePolicy string

const (
	// MCPHomePolicyIsolated gives the server its own persistent home folder.
	MCPHomePolicyIsolated MCPHomePolicy = "isolated"
	// MCPHomePolicyOperator gives the server the home folder of the operator.
	MCPHomePolicyOperator MCPHomePolicy = "operator"
)

// mcpDigestCustomHome marks a definition whose environment names its own home folder.
const mcpDigestCustomHome = "custom"

// mcpHomeEnvNames are the variables that CompozyOS sets to isolate the home of a stdio MCP server.
var mcpHomeEnvNames = []string{"HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME"}

// EffectiveHomePolicy returns the configured home policy, which is isolated by default.
func (s MCPServer) EffectiveHomePolicy() MCPHomePolicy {
	return cmp.Or(MCPHomePolicy(strings.TrimSpace(string(s.HomePolicy))), MCPHomePolicyIsolated)
}

// ToolTimeoutDuration returns the tool call limit of this server. Zero selects [mcp].tool_call_timeout.
func (s MCPServer) ToolTimeoutDuration() time.Duration {
	limit, err := time.ParseDuration(strings.TrimSpace(s.ToolTimeout))
	if err != nil {
		return 0
	}
	return limit
}

// DeclaredHome reports the home folder that the environment of the server names. The folder of a
// secret_env entry stays empty, because its value is private.
func (s MCPServer) DeclaredHome() (folder string, declared bool) {
	if _, secret := s.SecretEnv[mcpHomeEnvNames[0]]; secret {
		return "", true
	}
	folder, declared = s.Env[mcpHomeEnvNames[0]]
	return strings.TrimSpace(folder), declared
}

// digestHome identifies the home of a definition for its approval. The isolated default adds nothing,
// so approvals that the operator already gave stay valid.
func (s MCPServer) digestHome() string {
	if s.EffectiveTransport() != MCPServerTransportStdio {
		return ""
	}
	for _, name := range mcpHomeEnvNames {
		_, plain := s.Env[name]
		_, secret := s.SecretEnv[name]
		if plain || secret {
			return mcpDigestCustomHome
		}
	}
	if s.EffectiveHomePolicy() == MCPHomePolicyIsolated {
		return ""
	}
	return string(s.EffectiveHomePolicy())
}

func (s MCPServer) validateLaunchFields(path string, transport MCPServerTransport) error {
	if err := validateMCPToolTimeoutText(path+".tool_timeout", s.ToolTimeout); err != nil {
		return err
	}
	if transport != MCPServerTransportStdio {
		if s.HomePolicy != "" {
			return fmt.Errorf("%s.home_policy is only valid for stdio transport", path)
		}
		return nil
	}
	switch s.EffectiveHomePolicy() {
	case MCPHomePolicyIsolated, MCPHomePolicyOperator:
	default:
		return fmt.Errorf(
			"%s.home_policy must be one of %q or %q", path, MCPHomePolicyIsolated, MCPHomePolicyOperator,
		)
	}
	return ValidateMCPServerCWD(path+".cwd", s.CWD)
}

// ValidateMCPServerCWD accepts an absolute folder or a folder inside the project.
func ValidateMCPServerCWD(path, cwd string) error {
	cwd = strings.TrimSpace(cwd)
	switch {
	case cwd == "", filepath.IsAbs(cwd):
		return nil
	case strings.HasPrefix(cwd, "~"):
		return fmt.Errorf("%s must be an absolute path; \"~\" is not expanded", path)
	case !filepath.IsLocal(cwd):
		return fmt.Errorf("%s must be an absolute path or a path inside the project", path)
	default:
		return nil
	}
}

func validateMCPToolTimeoutText(path, value string) error {
	if value = strings.TrimSpace(value); value == "" {
		return nil
	}
	limit, err := time.ParseDuration(value)
	if err != nil {
		return fmt.Errorf("%s must be a duration such as \"10m\"", path)
	}
	return validateMCPToolTimeout(path, limit)
}

func validateMCPToolTimeout(path string, limit time.Duration) error {
	if limit <= 0 || limit > MaxMCPToolCallTimeout {
		return fmt.Errorf("%s must be a positive duration of at most %s", path, MaxMCPToolCallTimeout)
	}
	return nil
}

// ErrMCPServerFolder reports a folder that a stdio MCP server cannot start in.
var ErrMCPServerFolder = errors.New("mcp server folder is not usable")

// ResolveMCPServerDir returns the folder in which a stdio MCP server starts. A relative cwd belongs to
// the project. An empty result means that the server starts in its home folder.
func ResolveMCPServerDir(server MCPServer, projectDir string) (string, error) {
	cwd, projectDir := strings.TrimSpace(server.CWD), strings.TrimSpace(projectDir)
	switch {
	case cwd == "":
		return projectDir, nil
	case filepath.IsAbs(cwd):
		return cwd, nil
	case projectDir == "":
		return "", fmt.Errorf(
			"%w: cwd %q is relative, and this server does not belong to a project; use an absolute path",
			ErrMCPServerFolder, cwd,
		)
	case !filepath.IsLocal(cwd):
		return "", fmt.Errorf("%w: cwd %q leaves the project folder", ErrMCPServerFolder, cwd)
	}
	_, dir, err := fileutil.ResolveExistingPathWithinRoot(projectDir, filepath.Join(projectDir, cwd))
	switch {
	case errors.Is(err, fileutil.ErrPathOutsideRoot):
		return "", fmt.Errorf("%w: cwd %q leaves the project folder", ErrMCPServerFolder, cwd)
	case errors.Is(err, fs.ErrNotExist):
		return "", fmt.Errorf("%w: cwd %q does not exist in the project", ErrMCPServerFolder, cwd)
	case err != nil:
		return "", fmt.Errorf("%w: cwd %q: %w", ErrMCPServerFolder, cwd, err)
	}
	return dir, nil
}
