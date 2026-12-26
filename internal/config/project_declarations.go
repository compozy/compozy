package config

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/hooks"
)

type ProjectDeclaration struct {
	ID, Kind, Source, Name string
	Details                []ProjectDeclarationDetail
	Digest, State          string
	Active                 bool
	ApprovedAt             time.Time
}

type ProjectDeclarationDetail struct{ Field, Value string }

type projectCandidate struct {
	declaration ProjectDeclaration
	path        string
	hook        *hooks.HookDecl
}

type projectState struct {
	mode      PermissionMode
	limits    map[string]PermissionMode
	items     []projectCandidate
	baseHooks []hooks.HookDecl
}

func detail(field, value string) ProjectDeclarationDetail {
	return ProjectDeclarationDetail{Field: field, Value: value}
}

func ProjectFileDigest(content []byte) string { return fmt.Sprintf("%x", sha256.Sum256(content)) }

func projectDigest(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		slog.Error("config: cannot encode a project declaration", "error", err)
		return ""
	}
	return ProjectFileDigest(data)
}

func ProjectDeclarationID(kind, source, name string) string {
	return projectDigest([3]string{kind, source, name})
}

func (c *Config) addProjectValue(path, kind, name string, value any, details ...ProjectDeclarationDetail) {
	if len(details) == 0 {
		details = []ProjectDeclarationDetail{detail("execution", "configured")}
	}
	c.project.items = append(c.project.items, projectCandidate{path: path, declaration: ProjectDeclaration{
		Kind: kind, Name: name, Details: details, Digest: projectDigest(value),
	}})
}

func ProjectHookDigest(h hooks.HookDecl) string {
	h.Metadata = nil
	h.Priority = 0
	h.PrioritySet = false
	h.HookPlacement = nil
	return projectDigest(h)
}

func (c *Config) AddProjectHook(path string, h hooks.HookDecl) {
	d := ProjectDeclaration{
		Kind:   "hook",
		Name:   h.Name,
		Digest: ProjectHookDigest(h),
		Details: []ProjectDeclarationDetail{
			detail("event", string(h.Event)), detail("command", CommandFingerprint(h.Command)),
		},
	}
	if len(h.Args) > 0 {
		d.Details = append(d.Details, detail("args", fmt.Sprint(len(h.Args))))
	}
	names := slices.Sorted(maps.Keys(h.Env))
	names = append(names, slices.Sorted(maps.Keys(h.SecretEnv))...)
	if len(names) > 0 {
		d.Details = append(d.Details, detail("env", strings.Join(names, ", ")))
	}
	c.project.items = append(c.project.items, projectCandidate{path: path, declaration: d, hook: &h})
}

// Remove this transition in v0.9.0. Only hooks require consent during the transition.
func waitingProjectActive(d ProjectDeclaration, warn bool) bool {
	if d.Kind == "hook" {
		return false
	}
	if warn {
		slog.Warn(
			"config: this project declaration requires approval in v0.9.0",
			"kind",
			d.Kind,
			"source",
			d.Source,
			"name",
			d.Name,
		)
	}
	return true
}

func (c *Config) ProjectDeclarations(root string) []ProjectDeclaration {
	result := make([]ProjectDeclaration, 0, len(c.project.items))
	for _, item := range c.project.items {
		d := item.declaration
		rel, err := filepath.Rel(root, item.path)
		if err != nil || d.Digest == "" {
			continue
		}
		d.Source = filepath.ToSlash(rel)
		d.ID = ProjectDeclarationID(d.Kind, d.Source, d.Name)
		d.Details = slices.Clone(d.Details)
		if d.State == "" {
			d.State = "waiting"
			d.Active = waitingProjectActive(d, false)
		}
		result = append(result, d)
	}
	slices.SortFunc(result, func(a, b ProjectDeclaration) int {
		return cmp.Or(
			strings.Compare(a.Source, b.Source),
			strings.Compare(a.Kind, b.Kind),
			strings.Compare(a.Name, b.Name),
		)
	})
	return result
}

// ApplyProjectApprovals runs once on a fresh workspace snapshot before publication.
func (c *Config) ApplyProjectApprovals(root string, agents []AgentDef, approved []ProjectDeclaration) {
	c.project.baseHooks = slices.Clone(c.Hooks.Declarations)
	grants := make(map[string]ProjectDeclaration, len(approved))
	for _, d := range approved {
		grants[ProjectDeclarationID(d.Kind, d.Source, d.Name)] = d
	}
	for i := range c.project.items {
		item := &c.project.items[i]
		d := &item.declaration
		rel, err := filepath.Rel(root, item.path)
		if err != nil || d.Digest == "" {
			continue
		}
		d.Source = filepath.ToSlash(rel)
		d.ID = ProjectDeclarationID(d.Kind, d.Source, d.Name)
		grant, ok := grants[d.ID]
		if !ok || grant.Digest != d.Digest {
			d.State = "waiting"
			d.Active = waitingProjectActive(*d, true)
			continue
		}
		d.State = "approved"
		d.Active = true
		d.ApprovedAt = grant.ApprovedAt
		if item.hook == nil {
			continue
		}
		switch item.hook.Source {
		case hooks.HookSourceConfig:
			h := item.hook.Clone()
			idx := slices.IndexFunc(
				c.Hooks.Declarations,
				func(existing hooks.HookDecl) bool { return existing.Name != "" && existing.Name == h.Name },
			)
			if idx < 0 {
				c.Hooks.Declarations = append(c.Hooks.Declarations, h)
			} else {
				c.Hooks.Declarations[idx] = h
			}
		case hooks.HookSourceAgentDefinition:
			for j := range agents {
				if agents[j].SourcePath == item.path {
					agents[j].Hooks = append(agents[j].Hooks, item.hook.Clone())
				}
			}
		}
	}
}

func (c *Config) ApprovedProjectHooks(path string, decls []hooks.HookDecl) []hooks.HookDecl {
	var allowed []hooks.HookDecl
	if c == nil {
		return nil
	}
	for _, h := range decls {
		digest := ProjectHookDigest(h)
		if slices.ContainsFunc(c.project.items, func(item projectCandidate) bool {
			d := item.declaration
			return item.path == path && item.hook != nil && d.State == "approved" && d.Name == h.Name &&
				d.Digest == digest
		}) {
			allowed = append(allowed, h)
		}
	}
	return allowed
}

func (c *Config) WaitingProjectHooks() []hooks.HookDecl {
	var result []hooks.HookDecl
	for _, item := range c.project.items {
		if item.hook != nil && item.declaration.State == "waiting" {
			result = append(result, item.hook.Clone())
		}
	}
	return result
}

// MatchesConfigPath limits implicit CLI consent to the sensitive field of one workspace declaration.
// Hook arrays require the named hook writer because a TOML array key cannot identify a hook.
func (d ProjectDeclaration) MatchesConfigPath(path []string) bool {
	if d.Source != DirName+"/"+ConfigName {
		return false
	}
	switch d.Kind {
	case "permissions":
		if d.Name == "mode" {
			return slices.Equal(path, []string{"permissions", "mode"})
		}
		return len(path) == 4 && path[0] == "agents" && path[1] == AgentOverridesConfigKey &&
			d.Name == "agents."+path[2] && path[3] == "permissions"
	case "role":
		return slices.Equal(path, []string{"roles", d.Name, "fallback_chain"}) ||
			len(path) == 4 && path[0] == "agents" && path[1] == AgentOverridesConfigKey &&
				d.Name == "agents."+path[2] && path[3] == "fallback_chain"
	case "provider":
		if len(path) < 3 || path[0] != "providers" || CanonicalProviderName(path[1]) != d.Name {
			return false
		}
		switch path[2] {
		case "session_env":
			return len(path) == 3 || len(path) == 4
		case "command", "base_url", "env_policy", "auth_mode", "auth_status_command", "auth_login_command",
			"auth_acp_method", "harness", "runtime_provider", "transport", "runtime_mcp", "home_policy",
			"none_security", "credential_slots", "session_mcp", "session_mcp_transport":
			return len(path) == 3
		}
	}
	return false
}

// WithoutProjectConsent removes the default profile grants before a fallback to project settings.
// The caller owns the agent slice and the returned config.
func (c *Config) WithoutProjectConsent(agents []AgentDef) Config {
	result := CloneConfig(c)
	if len(c.project.items) == 0 {
		return result
	}
	result.Hooks.Declarations = cloneHookDecls(c.project.baseHooks)
	for i := range agents {
		if slices.ContainsFunc(c.project.items, func(item projectCandidate) bool {
			return item.hook != nil && item.path == agents[i].SourcePath
		}) {
			agents[i].Hooks = nil
		}
	}
	result.project = projectState{}
	return result
}
