package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

// resolveSpawnParentAuthority reuses a caller-computed parent ceiling when present.
func (m *Manager) resolveSpawnParentAuthority(
	ctx context.Context, parent *Info, opts *SpawnOpts,
) (store.SessionPermissionPolicy, error) {
	if opts != nil && opts.resolvedParentAuthority != nil {
		return *opts.resolvedParentAuthority, nil
	}
	return m.EffectiveMCPAuthority(WithMCPAuthoritySession(ctx, parent), parent.ID)
}

// resolveSpawnPermissionPolicy turns the public spawn permission inputs into the
// concrete child policy. Inheritance and toolsets only select atoms from the
// parent's ceiling; ValidatePermissionSubset still guards the result.
func (m *Manager) resolveSpawnPermissionPolicy(
	ctx context.Context, parent *Info, opts *SpawnOpts,
) (store.SessionPermissionPolicy, error) {
	ceiling, err := m.EffectiveMCPAuthority(WithMCPAuthoritySession(ctx, parent), parent.ID)
	if err != nil {
		return store.SessionPermissionPolicy{}, err
	}
	policy, _, _, err := m.resolveSpawnPermissionPolicyWithCeiling(ctx, parent, opts, ceiling)
	return policy, err
}

func (m *Manager) resolveSpawnPermissionPolicyWithCeiling(
	ctx context.Context, parent *Info, opts *SpawnOpts, ceiling store.SessionPermissionPolicy,
) (store.SessionPermissionPolicy, store.SessionPermissionPolicy, bool, error) {
	policy := opts.PermissionPolicy
	inheritTools := false
	if opts.InheritPermissions {
		policy = ceiling
		inheritTools = true
		if n := opts.PermissionNarrowing; n != nil {
			if n.Tools != nil {
				policy.Tools, inheritTools = n.Tools, false
				policy.MaterializedTools = false
			}
			if n.Skills != nil {
				policy.Skills = n.Skills
			}
			if n.MCPServers != nil {
				policy.MCPServers = n.MCPServers
			}
			if n.WorkspacePaths != nil {
				policy.WorkspacePaths = n.WorkspacePaths
			}
		}
	}
	if len(opts.Toolsets) > 0 {
		selected, err := m.expandSpawnToolsets(opts.Toolsets, ceiling.Tools)
		if err != nil {
			return store.SessionPermissionPolicy{}, store.SessionPermissionPolicy{}, false, err
		}
		// Toolsets name the wanted tools, so they replace an inherited full ceiling.
		base := policy.Tools
		if inheritTools {
			base = nil
		}
		policy.Tools = append(slices.Clone(base), selected...)
		policy.MaterializedTools = false
	}
	var err error
	policy, err = bindSpawnPermissionIntent(parent, opts, ceiling, policy)
	if err != nil {
		return store.SessionPermissionPolicy{}, store.SessionPermissionPolicy{}, false, err
	}
	_, _, toolsNamed := spawnPermissionSelections(parent, opts)
	if toolsNamed {
		return policy, store.SessionPermissionPolicy{}, false, nil
	}
	candidate := *opts
	candidate.PermissionPolicy = policy
	child, err := m.effectiveSpawnAuthority(ctx, parent, &candidate)
	if err != nil {
		return store.SessionPermissionPolicy{}, store.SessionPermissionPolicy{}, false, err
	}
	bounded := slices.DeleteFunc(slices.Clone(child.Tools), func(id string) bool {
		return !slices.Contains(ceiling.Tools, id)
	})
	if len(bounded) != len(child.Tools) {
		policy.Tools = bounded
		policy.ToolsMode = store.PermissionList
		policy.MaterializedTools = false
		return store.NormalizeSessionPermissionPolicy(policy), store.SessionPermissionPolicy{}, false, nil
	}
	return store.NormalizeSessionPermissionPolicy(policy), child, true, nil
}

// bindSpawnPermissionIntent records the immutable inherited bounds, separately from live authority.
func bindSpawnPermissionIntent(
	parent *Info, opts *SpawnOpts, ceiling, policy store.SessionPermissionPolicy,
) (store.SessionPermissionPolicy, error) {
	lineage := store.NormalizeSessionLineage(parent.ID, parent.Lineage)
	stored := store.DecodeIntent(lineage.PermissionPolicy, lineage.Kind, string(parent.Type))
	sameScope, mcpNamed, toolsNamed := spawnPermissionSelections(parent, opts)
	if toolsNamed {
		if err := validatePermissionAtoms("tools", ceiling.Tools, policy.Tools); err != nil {
			return store.SessionPermissionPolicy{}, err
		}
	}
	if mcpNamed {
		if err := validatePermissionAtoms("mcp_servers", ceiling.MCPServers, policy.MCPServers); err != nil {
			return store.SessionPermissionPolicy{}, err
		}
	}
	policy.AncestorMCPCeiling = stored.AncestorMCPCeiling
	if stored.MCPServersMode == store.PermissionList {
		policy.AncestorMCPCeiling = store.IntersectMCPCeiling(policy.AncestorMCPCeiling, stored.MCPServers)
	}
	if !sameScope {
		policy.AncestorMCPCeiling = store.IntersectMCPCeiling(policy.AncestorMCPCeiling, ceiling.MCPServers)
	}
	policy.MCPServersMode = store.PermissionInherit
	if mcpNamed {
		policy.MCPServersMode = store.PermissionList
	}
	policy.ToolsMode = store.PermissionList
	if !toolsNamed {
		policy.Tools = ceiling.Tools
		if sameScope && stored.ToolsMode == store.PermissionInherit {
			policy.ToolsMode = store.PermissionInherit
			policy.Tools = inheritedNativeTools(ceiling.Tools)
			// Distinguish a resolved empty ceiling from a missing snapshot on resume.
			policy.MaterializedTools = policy.MaterializedTools || len(policy.Tools) == 0
		}
	}
	if policy.MCPServersMode == store.PermissionInherit {
		policy.MCPServers = nil
	}
	policy.MaterializedMCPServers = false
	return store.NormalizeSessionPermissionPolicy(policy), nil
}

// Only native tools need a snapshot. The child resolves MCP and extension tools in its own scope.
func inheritedNativeTools(tools []string) []string {
	var native []string
	for _, id := range tools {
		if strings.HasPrefix(id, "compozy__") {
			native = append(native, id)
		}
	}
	return native
}

// Older workers could inherit an empty snapshot from a parent created with a provenance link.
func (m *Manager) recoverInheritedSpawnTools(ctx context.Context, spec *sessionStartSpec) error {
	if spec.startAction != sessionStartActionResume || spec.sessionType != SessionTypeSpawned ||
		spec.instancePermissionCeiling != nil || !restartResumeOwns(spec.sessionType, spec.lineage) ||
		spec.lineage.Kind != store.LineageKindSpawn || spec.lineage.ParentSessionID == "" {
		return nil
	}
	policy := &spec.lineage.PermissionPolicy
	if policy.ToolsMode != store.PermissionInherit || policy.MaterializedTools || len(policy.Tools) != 0 {
		return nil
	}
	meta, err := m.readSessionMetaReadOnly(ctx, spec.lineage.ParentSessionID)
	if errors.Is(err, ErrSessionNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("session: read parent for tool inheritance: %w", err)
	}
	parent := sessionInfoFromMeta(&meta)
	if parent.Type != SessionTypeUser || parent.ProfileID != spec.profileID || parent.WorkspaceID != spec.workspace.ID {
		return nil
	}
	stored := parent.Lineage.PermissionPolicy
	if meta.CreationProfile == nil || parent.VerdictOnly || stored.ToolsMode != store.PermissionInherit ||
		(stored.MaterializedTools && len(stored.Tools) == 0) {
		return nil
	}
	return m.restoreParentNativeTools(ctx, spec, parent, meta.CreationProfile)
}

func (m *Manager) restoreParentNativeTools(
	ctx context.Context, spec *sessionStartSpec, parent *Info, profile *store.SessionCreationProfile,
) error {
	// The worker can resume without new grants if the parent runtime no longer exists.
	agent, err := resolveWorkspaceSessionAgentForType(
		parent.AgentName, parent.Provider, parent.Type, &spec.workspace, m.agentResolver,
	)
	if errors.Is(err, workspacepkg.ErrAgentNotAvailable) || errors.Is(err, compozyconfig.ErrProviderUnavailable) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("session: resolve parent agent for tool inheritance: %w", err)
	}
	// The old worker has no spawn-time snapshot. Require the same tool rules recorded at parent creation.
	current := store.NormalizeSessionCreationProfile(store.SessionCreationProfile{
		AgentTools: agent.Tools, AgentToolsets: agent.Toolsets, DeniedTools: agent.DenyTools,
	})
	if !agent.SessionMCP || profile.AgentName != agent.Name || len(profile.AllowedTools) != 0 ||
		!slices.Equal(profile.AgentTools, current.AgentTools) ||
		!slices.Equal(profile.AgentToolsets, current.AgentToolsets) ||
		!slices.Equal(profile.DeniedTools, current.DeniedTools) {
		return nil
	}
	ceiling, err := m.resolveSpawnParentAuthority(ctx, parent, nil)
	if err != nil {
		return fmt.Errorf("session: resolve inherited native tools: %w", err)
	}
	if ceiling.ToolsMode == store.PermissionInherit {
		policy := &spec.lineage.PermissionPolicy
		policy.Tools = inheritedNativeTools(ceiling.Tools)
		policy.MaterializedTools = true
	}
	return nil
}

// expandSpawnToolsets returns the parent-granted members of the named toolsets.
func (m *Manager) expandSpawnToolsets(names []string, ceiling []string) ([]string, error) {
	granted := make(map[string]struct{}, len(ceiling))
	for _, atom := range ceiling {
		granted[strings.TrimSpace(atom)] = struct{}{}
	}
	selected := make([]string, 0)
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		id := toolspkg.ToolsetID(name)
		if err := id.Validate(); err != nil {
			return nil, &SpawnPermissionError{Field: "toolsets", Value: name, Rule: SpawnPermissionRuleUnknownToolset}
		}
		expanded, err := m.toolsetCatalog.Expand(id, m.toolUniverse)
		if err != nil {
			return nil, fmt.Errorf(
				"%w: %w",
				&SpawnPermissionError{Field: "toolsets", Value: name, Rule: SpawnPermissionRuleUnknownToolset},
				err,
			)
		}
		for _, tool := range expanded {
			if _, ok := granted[tool.String()]; ok {
				selected = append(selected, tool.String())
			}
		}
	}
	return selected, nil
}

func spawnPermissionSelections(parent *Info, opts *SpawnOpts) (sameScope, mcpNamed, toolsNamed bool) {
	sameScope = opts.Workspace == "" || opts.Workspace == parent.WorkspaceID ||
		(opts.Workspace == workspaceaccess.UserSelector && parent.WorkspaceID == "")
	mcpNamed = opts.PermissionPolicy.MCPServersMode == store.PermissionList ||
		(len(opts.PermissionPolicy.MCPServers) > 0 && opts.PermissionPolicy.MCPServersMode != store.PermissionInherit) ||
		(opts.PermissionNarrowing != nil && opts.PermissionNarrowing.MCPServers != nil)
	toolsNamed = len(opts.Toolsets) > 0 || opts.PermissionPolicy.ToolsMode == store.PermissionList ||
		(len(opts.PermissionPolicy.Tools) > 0 && opts.PermissionPolicy.ToolsMode != store.PermissionInherit) ||
		(opts.PermissionNarrowing != nil && opts.PermissionNarrowing.Tools != nil)

	return sameScope, mcpNamed, toolsNamed
}
