package session

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	workspacepkg "github.com/compozy/compozy/internal/workspace"

	"github.com/compozy/compozy/internal/agentinstance"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

// InstanceCeiling is the authority an instance lineage imposes on one session.
type InstanceCeiling struct {
	InstanceID   string
	PauseReason  string
	Swarm        compozyconfig.AlwaysOnSwarmConfig
	CreatorLevel compozyconfig.PermissionMode
	Policy       store.SessionPermissionPolicy
	Grant        string
	// Main resolves its configured level before the creator limit applies.
	Main bool
	// ActiveMain requires a published binding to a running, unarchived instance.
	ActiveMain bool
	// ActiveMainID identifies the published main whose budget governs child restarts.
	ActiveMainID string
}

// InstanceCeilingReader resolves the ceiling for a session, or nil outside an instance lineage.
type InstanceCeilingReader func(ctx context.Context, sessionID, instanceID string) (*InstanceCeiling, error)

func (m *Manager) SetInstanceCeilingReader(reader InstanceCeilingReader) { m.instanceCeiling = reader }

// ApplyOriginLimits applies the live instance ceiling and the original creator limits to a borrowed
// session. The loop supplies the current agent policy. The origin supplies its own lineage, even
// when the original parent is no longer the main session.
func (m *Manager) ApplyOriginLimits(
	ctx context.Context,
	id string,
	opts *CreateOpts,
	workspace *workspacepkg.ResolvedWorkspace,
	agent *compozyconfig.ResolvedAgent,
	pinnedOptions []acp.SessionConfigOptionSelection,
) error {
	meta, err := m.readSessionMetaReadOnly(ctx, id)
	if err != nil {
		return err
	}
	spec, err := sessionStartSpecFromMeta(&meta, workspace, opts.CWD)
	if err != nil {
		return err
	}
	// Recompute the level from the live definition. The stored effective level is an output.
	spec.permissions = opts.Permissions
	if err := m.applyStartLimits(ctx, &spec, agent); err != nil {
		return err
	}
	// The loop merged provider defaults before the ceiling could lower the permission level.
	// Keep the pinned selections and filter inherited options as at session creation.
	spec.acpOptions = opts.ACPOptions
	spec.excludeInheritedUnrestrictedOptions(opts.Provider, spec.permissions, nil, pinnedOptions, true)
	opts.ACPOptions = spec.acpOptions
	opts.Permissions = spec.permissions
	return nil
}

func (m *Manager) applyStartLimits(
	ctx context.Context,
	spec *sessionStartSpec,
	agent *compozyconfig.ResolvedAgent,
) error {
	if err := m.applyInstanceCeiling(ctx, spec, agent); err != nil {
		return err
	}
	return m.applyCreatorLimits(spec, agent)
}

func (m *Manager) applyInstanceCeiling(
	ctx context.Context,
	spec *sessionStartSpec,
	resolved *compozyconfig.ResolvedAgent,
) error {
	if m.instanceCeiling == nil {
		return nil
	}
	ceiling, err := m.startInstanceCeiling(ctx, spec)
	if err != nil || ceiling == nil {
		return err
	}
	policy, err := m.instanceToolPolicy(spec, resolved, ceiling.Policy)
	if err != nil {
		return err
	}
	effective, err := m.EffectiveMCPAuthority(WithMCPAuthoritySession(ctx, &Info{
		ID: spec.sessionID, ProfileID: spec.profileID, WorkspaceID: spec.workspace.ID,
		AgentName: spec.agentName, Type: spec.sessionType,
		Lineage: &store.SessionLineage{PermissionPolicy: store.FreezePermissionPolicy(policy)},
	}), spec.sessionID)
	if err != nil {
		return err
	}
	policy.WorkspacePaths = withManagedWorktree(policy, spec)
	resolved.ToolPolicyEnforced = true
	resolved.Tools = slices.Clone(policy.Tools)
	resolved.Toolsets = nil
	resolved.MCPServers = slices.DeleteFunc(
		slices.Clone(resolved.MCPServers),
		func(server compozyconfig.MCPServer) bool {
			return !slices.Contains(effective.MCPServers, server.Name)
		},
	)
	spec.instancePermissionCeiling = &policy
	spec.permissions = m.instanceLevel(spec, *resolved, ceiling.Main)
	if ceiling.CreatorLevel != "" {
		spec.permissions = lowerLevel(spec.permissions, ceiling.CreatorLevel)
		spec.instanceCreatorBound = true
	}
	spec.workspace.Skills = slices.DeleteFunc(
		slices.Clone(spec.workspace.Skills),
		func(skill workspacepkg.SkillPath) bool {
			name := strings.TrimSpace(skill.Name)
			if name == "" && skill.Dir != "" {
				name = filepath.Base(skill.Dir)
			}
			return !slices.Contains(policy.Skills, name)
		},
	)
	spec.lineage = store.NormalizeSessionLineage(spec.sessionID, spec.lineage)
	spec.lineage.PermissionPolicy = store.FreezePermissionPolicy(policy)
	spec.origin = workspaceaccess.Origin{Kind: workspaceaccess.ActorDaemon, Ceiling: ceiling.Grant}
	spec.effectiveWorkspaceAccess = workspaceaccess.NarrowGrant(spec.effectiveWorkspaceAccess, ceiling.Grant)
	return nil
}

func (m *Manager) startInstanceCeiling(ctx context.Context, spec *sessionStartSpec) (*InstanceCeiling, error) {
	ceiling, err := m.instanceCeiling(ctx, spec.sessionID, spec.instanceID)
	if err == nil && ceiling == nil && spec.lineage != nil && spec.lineage.ParentSessionID != "" {
		ceiling, err = m.instanceCeiling(ctx, spec.lineage.ParentSessionID, "")
		if ceiling != nil {
			ceiling.Main = false
		}
	}
	if err != nil {
		return nil, err
	}
	if spec.spendInstanceID != "" && spec.annotation != nil && spec.startAction == sessionStartActionCreate &&
		(ceiling == nil || !ceiling.ActiveMain || ceiling.InstanceID != spec.spendInstanceID) {
		return nil, fmt.Errorf("%w: the parent is no longer the active main session", ErrValidation)
	}
	return ceiling, nil
}

func (m *Manager) instanceToolPolicy(
	spec *sessionStartSpec,
	resolved *compozyconfig.ResolvedAgent,
	policy store.SessionPermissionPolicy,
) (store.SessionPermissionPolicy, error) {
	tools, err := m.DelegationTools(*resolved, policy.Tools)
	if err != nil {
		return store.SessionPermissionPolicy{}, err
	}
	if spec.lineage != nil && (spec.sessionType == SessionTypeSpawned || spec.startAction == sessionStartActionResume) {
		stored := spec.lineage.PermissionPolicy.Thaw()
		policy = agentinstance.IntersectPermissions(policy, stored)
		policy.MaterializedTools = stored.MaterializedTools && slices.Equal(policy.Tools, stored.Tools)
		policy.MaterializedMCPServers = stored.MaterializedMCPServers &&
			slices.Equal(policy.MCPServers, stored.MCPServers)
	} else if spec.lineage != nil {
		if stored := spec.lineage.PermissionPolicy.Thaw(); stored.WorkspacePathsMode == store.PermissionList {
			bounded := agentinstance.IntersectPermissions(policy, stored)
			policy.WorkspacePathsMode, policy.WorkspacePaths = bounded.WorkspacePathsMode, bounded.WorkspacePaths
		}
	}
	definitionPolicy := store.SessionPermissionPolicy{Tools: tools, ToolsMode: store.PermissionInherit}
	if resolved.ToolPolicyEnforced || len(resolved.Tools) > 0 || len(resolved.Toolsets) > 0 {
		definitionPolicy.ToolsMode = store.PermissionList
	}
	boundedTools := agentinstance.IntersectPermissions(policy, definitionPolicy).Tools
	policy.MaterializedTools = policy.MaterializedTools && slices.Equal(policy.Tools, boundedTools)
	policy.Tools = boundedTools
	return policy, nil
}

// withManagedWorktree admits a worktree of a workspace inside the ceiling. Managed worktrees belong
// to their workspace, yet their default root sits outside it.
func withManagedWorktree(ceiling store.SessionPermissionPolicy, spec *sessionStartSpec) []string {
	if spec.worktreeRoot == "" || (ceiling.ConfinedToPaths() && !withinCeiling(ceiling, spec.workspace.RootDir)) {
		return ceiling.WorkspacePaths
	}
	return append(slices.Clone(ceiling.WorkspacePaths), spec.worktreeRoot)
}

func withinCeiling(ceiling store.SessionPermissionPolicy, path string) bool {
	return slices.ContainsFunc(ceiling.WorkspacePaths, func(root string) bool {
		_, err := resolveContainedDirectory(root, path)
		return err == nil
	})
}

// instanceLevel resolves the main definition independently from descendant settings.
func (m *Manager) instanceLevel(
	spec *sessionStartSpec,
	resolved compozyconfig.ResolvedAgent,
	main bool,
) compozyconfig.PermissionMode {
	configured := m.startPermissions(resolved.Permissions)
	requested := m.startPermissions(startSpecPermissions(spec, resolved.Permissions))
	if main {
		if !resolved.PermissionsConfigured {
			return compozyconfig.AlwaysOnDefaultPermissionMode
		}
		return configured
	}
	if requested.Rank() > configured.Rank() {
		return configured
	}
	return requested
}

func validateInstanceLaunch(spec *sessionStartSpec, before, after acp.StartOpts) error {
	if spec.instancePermissionCeiling == nil {
		return nil
	}
	if before.Permissions != after.Permissions {
		return fmt.Errorf("%w: instance hook changed permission mode", ErrValidation)
	}
	for _, server := range after.MCPServers {
		if !slices.ContainsFunc(
			before.MCPServers,
			func(allowed compozyconfig.MCPServer) bool { return allowed.Name == server.Name },
		) {
			return fmt.Errorf("%w: instance hook added MCP server", ErrValidation)
		}
	}
	return validateInstancePaths(*spec.instancePermissionCeiling, after.Cwd, after.AdditionalDirs)
}

// validateInstancePaths names the refused path and the allowed folders, so the calling agent can
// correct the call instead of repeating it.
func validateInstancePaths(ceiling store.SessionPermissionPolicy, cwd string, additionalDirs []string) error {
	if !ceiling.ConfinedToPaths() {
		return nil
	}
	for _, path := range append([]string{cwd}, additionalDirs...) {
		if withinCeiling(ceiling, path) {
			continue
		}
		allowed := "none"
		if len(ceiling.WorkspacePaths) > 0 {
			allowed = strings.Join(ceiling.WorkspacePaths, ", ")
		}
		return fmt.Errorf(
			"%w: the path %q is outside the folders that this agent instance can use (%s); "+
				"use one of these folders or ask the operator to extend the permission ceiling",
			ErrValidation, path, allowed,
		)
	}
	return nil
}

func (m *Manager) SetInstancePauseHandler(handler func(context.Context, store.InstancePauseTrip) error) {
	m.instancePaused = handler
}
