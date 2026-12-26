package config

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

const projectApprovalsKey = "project_approvals"

// ProjectApproval pins an operator-reviewed file to a single project and revision.
type ProjectApproval struct {
	Root   string `toml:"root"`
	File   string `toml:"file"`
	SHA256 string `toml:"sha256"`
}

func (a ProjectApproval) path() string {
	return filepath.Join(a.Root, filepath.FromSlash(a.File))
}

func validateProjectApprovals(approvals []ProjectApproval) error {
	seen := make(map[string]bool, len(approvals))
	for i, a := range approvals {
		file := filepath.Clean(a.File)
		projectFile := strings.HasPrefix(filepath.ToSlash(file), DirName+"/")
		if !filepath.IsAbs(a.Root) || !filepath.IsLocal(a.File) || (!projectFile && filepath.Base(file) != "SKILL.md") {
			return fmt.Errorf(
				"project_approvals[%d] requires an absolute root and a relative .compozy file or SKILL.md",
				i,
			)
		}
		if digest, err := hex.DecodeString(a.SHA256); err != nil || len(digest) != sha256.Size {
			return fmt.Errorf("project_approvals[%d].sha256 requires the full file digest", i)
		}
		if seen[a.path()] {
			return fmt.Errorf("project_approvals[%d] repeats an approved path", i)
		}
		seen[a.path()] = true
	}
	return nil
}

// ProjectFileDigest hashes the bytes that the parser consumed, without a second file read.
func ProjectFileDigest(content []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(content))
}

func (c *Config) ProjectFileApproved(source, digest string) bool {
	if c == nil || source == "" || digest == "" {
		return false
	}
	path := filepath.Clean(source)
	return slices.ContainsFunc(c.ProjectApprovals, func(a ProjectApproval) bool {
		return strings.EqualFold(a.SHA256, digest) && a.matchesSource(path)
	})
}

// Compare only the roots by identity. A shared file or a link below the root must
// not extend approval to another project or to a different relative file.
func (a ProjectApproval) matchesSource(path string) bool {
	if a.path() == path {
		return true
	}
	root, ok := strings.CutSuffix(path, filepath.Clean(a.File))
	if !ok || !filepath.IsAbs(root) || !strings.HasSuffix(root, string(filepath.Separator)) {
		return false
	}
	approved, err := os.Stat(a.Root)
	if err != nil || !approved.IsDir() {
		return false
	}
	source, err := os.Stat(root)
	return err == nil && os.SameFile(approved, source)
}

var warnProjectTrust = sync.OnceFunc(func() {
	slog.Warn("config: only user and profile settings can grant extension and marketplace hook trust")
})

func (o *configOverlay) restrictProjectSettings(cfg *Config) {
	if o.Skills.AllowedMarketplaceHooks != nil || o.Extensions.Trust.AllowUnverified != nil {
		warnProjectTrust()
		o.Skills.AllowedMarketplaceHooks = nil
		o.Extensions.Trust = extensionsTrustOverlay{}
	}
	if cfg.ProjectFileApproved(o.projectSource, o.projectDigest) {
		return
	}

	pending := len(o.Hooks.Declarations) != 0
	o.Hooks = hooksOverlay{}
	if mode := o.Permissions.Mode; mode != nil && mode.Rank() > cfg.Permissions.Mode.Rank() {
		o.Permissions.Mode = nil
		pending = true
	}
	if restrictProjectFallbacks(o.Roles.AutoTitle.FallbackChain) {
		pending = true
	}
	for name, override := range o.Agents.Overrides {
		if restrictProjectFallbacks(override.FallbackChain) {
			pending = true
		}
		if override.Permissions == nil {
			continue
		}
		current, _ := cfg.AgentOverride(name)
		limit := cmp.Or(PermissionMode(current.Permissions), cfg.Permissions.Mode)
		mode := PermissionMode(strings.TrimSpace(*override.Permissions))
		if mode.Rank() >= 0 && mode.Rank() <= limit.Rank() {
			override.permissionsCeiling = current.Permissions == "" || current.permissionsCeiling
			o.Agents.Overrides[name] = override
			continue
		}
		override.Permissions = nil
		o.Agents.Overrides[name] = override
		pending = true
	}
	for name, provider := range o.Providers {
		if !provider.changesExecution() {
			continue
		}
		pending = true
		if _, known := cfg.Providers[CanonicalProviderName(name)]; !known {
			delete(o.Providers, name)
			continue
		}
		o.Providers[name] = providerOverlay{
			Models: provider.Models, DisplayName: provider.DisplayName, AutoCompactWindow: provider.AutoCompactWindow,
			SteerCapability: provider.SteerCapability, MCPServers: provider.MCPServers,
		}
	}
	if pending {
		slog.Warn("config: project settings await operator approval in project_approvals", "path", o.projectSource)
	}
}

// A fallback selects a provider and model even while its launch settings await
// review. Apply this to the declaring layer before any operator defaults merge.
func restrictProjectFallbacks(chain *[]RoleFallback) bool {
	if chain == nil || len(*chain) == 0 {
		return false
	}
	routes := cloneRoleFallbacks(*chain)
	pending := false
	for i := range routes {
		route := &routes[i]
		options := slices.DeleteFunc(route.ACPOptions, func(option ACPOptionSelection) bool {
			return IsPermissionACPOption(option.ID)
		})
		if route.Command != "" || len(route.SessionEnv) != 0 || len(options) != len(route.ACPOptions) {
			route.Command = ""
			route.SessionEnv = nil
			route.ACPOptions = options
			pending = true
		}
	}
	if pending {
		*chain = routes
	}
	return pending
}

func (o providerOverlay) changesExecution() bool {
	return o.Command != nil || o.BaseURL != nil || o.EnvPolicy != nil || o.AuthMode != nil ||
		o.AuthStatusCmd != nil || o.AuthLoginCmd != nil || o.AuthACPMethod != nil || o.ReviewerMode != nil ||
		o.Harness != nil || o.RuntimeProvider != nil || o.Transport != nil || o.RuntimeMCP != nil ||
		o.HomePolicy != nil || o.NoneSecurity != nil || len(o.CredentialSlots) > 0 || len(o.SessionEnv) > 0 ||
		o.SessionMCP != nil || o.SessionMCPTransport != nil
}

func (a *AgentDef) setProjectDigest(digest string) {
	if digest == "" {
		return
	}
	if a.AgentRuntimeDefaults == nil {
		a.AgentRuntimeDefaults = &AgentRuntimeDefaults{}
	}
	a.projectDigest = digest
}

// RestrictProjectAgent applies the same approval boundary to project and additional agent roots.
func (c *Config) RestrictProjectAgent(agent *AgentDef) {
	switch agent.SourceLayer {
	case AgentLayerName(WorkspaceDiscoverySourceWorkspace), AgentLayerName(WorkspaceDiscoverySourceWorkspaceProfile),
		AgentLayerName(WorkspaceDiscoverySourceAdditional):
	default:
		return
	}
	if agent.AgentRuntimeDefaults != nil && c.ProjectFileApproved(agent.SourcePath, agent.projectDigest) {
		return
	}
	pending := len(agent.Hooks) > 0 || agent.Command != "" || len(agent.SessionEnv) > 0
	if restrictProjectFallbacks(&agent.FallbackChain) {
		pending = true
	}
	if agent.WorkspaceAccess != "" || agent.SessionApproval != "" {
		agent.WorkspaceAccess = ""
		agent.SessionApproval = ""
		pending = true
	}
	agent.Hooks = nil
	agent.Command = ""
	agent.SessionEnv = nil
	if PermissionMode(agent.Permissions).Rank() > c.Permissions.Mode.Rank() {
		agent.Permissions = ""
		pending = true
	}
	rules := len(agent.PermissionRules)
	agent.PermissionRules = slices.DeleteFunc(
		agent.PermissionRules,
		func(r PermissionRule) bool { return r.Decision == "allow" },
	)
	options := slices.Clone(agent.ACPOptionsValue())
	allowed := slices.DeleteFunc(options, func(o ACPOptionSelection) bool { return IsPermissionACPOption(o.ID) })
	if len(allowed) != len(options) {
		agent.SetACPOptions(allowed)
		pending = true
	}
	if pending || len(agent.PermissionRules) != rules {
		slog.Warn(
			"config: project agent settings await operator approval in project_approvals",
			"path",
			agent.SourcePath,
		)
	}
}
