package session

import (
	"context"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/agentinstance"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const sessionCreatorKind = "session"

// Creator separates display attribution from the trusted creation authority.
type Creator struct {
	StartedBy store.SessionStartedBy
	Limits    *store.CreatorLimits
	Origin    workspaceaccess.Origin
}

func RemoteCreator(c *toolspkg.RemoteCaller) Creator {
	kind := remoteDeviceSenderKind
	if c.ComputerID != "" {
		kind = remoteComputerSenderKind
	}
	return Creator{
		StartedBy: store.SessionStartedBy{Kind: kind, ComputerID: c.ComputerID, ComputerName: c.DisplayName,
			SessionID: c.SessionID, WorkspaceID: c.WorkspaceID, ProfileID: c.ProfileID, Title: c.Title},
		Origin: workspaceaccess.Origin{Kind: workspaceaccess.ActorRemoteAgent, Ceiling: c.Ceiling.WorkspaceAccess},
		Limits: &store.CreatorLimits{Level: c.Ceiling.Level, WorkspaceAccess: c.Ceiling.WorkspaceAccess,
			Tools: c.Ceiling.Tools, PathsMode: store.PermissionInherit},
	}
}

type creatorPolicyReader interface {
	CreatorPolicy(context.Context, string) (store.SessionPermissionPolicy, error)
}

func (m *Manager) CreatorPolicy(ctx context.Context, id string) (store.SessionPermissionPolicy, error) {
	if reader, ok := m.mcpAuthorityResolver().(creatorPolicyReader); ok {
		return reader.CreatorPolicy(ctx, id)
	}
	return m.EffectiveMCPAuthority(ctx, id)
}

// LocalCreator reads the live policy before the destination allocates a worktree.
func LocalCreator(ctx context.Context, reader interface {
	Status(context.Context, string) (*Info, error)
}, id string) (Creator, error) {
	info, err := reader.Status(ctx, id)
	if err != nil {
		return Creator{}, err
	}
	if info == nil || info.ID != id {
		return Creator{}, ErrSessionNotFound
	}
	policy, err := creatorPolicy(ctx, reader, info)
	if err != nil {
		return Creator{}, err
	}
	return Creator{
		StartedBy: store.SessionStartedBy{
			Kind:        sessionCreatorKind,
			SessionID:   id,
			WorkspaceID: info.WorkspaceID,
			ProfileID:   info.ProfileID,
			Title:       info.Name,
		},
		Origin: workspaceaccess.Origin{
			Kind:    workspaceaccess.ActorAgentSession,
			ID:      id,
			Ceiling: info.EffectiveWorkspaceAccess,
		},
		Limits: limitsFromPolicy(info.EffectivePermissions, info.EffectiveWorkspaceAccess, policy),
	}, nil
}

func creatorPolicy(ctx context.Context, reader any, info *Info) (store.SessionPermissionPolicy, error) {
	if live, ok := reader.(creatorPolicyReader); ok {
		return live.CreatorPolicy(WithMCPAuthoritySession(ctx, info), info.ID)
	}
	lineage := store.NormalizeSessionLineage(info.ID, info.Lineage)
	return store.DecodeIntent(lineage.PermissionPolicy.Thaw(), lineage.Kind, string(info.Type)), nil
}

func limitsFromPolicy(level, grant string, policy store.SessionPermissionPolicy) *store.CreatorLimits {
	limits := &store.CreatorLimits{Level: level, WorkspaceAccess: grant, PathsMode: policy.WorkspacePathsMode}
	if policy.ConfinedToPaths() {
		limits.Paths = slices.Clone(policy.WorkspacePaths)
	}
	if policy.ToolsMode == store.PermissionList {
		tools := append([]string{}, policy.Tools...)
		limits.Tools = &tools
	}
	return limits
}

func lowerLevel(a, b compozyconfig.PermissionMode) compozyconfig.PermissionMode {
	if a.Rank() < 0 || b.Rank() < 0 {
		return compozyconfig.PermissionModeDenyAll
	}
	if b.Rank() < a.Rank() {
		return b
	}
	return a
}

func derivedCreatorLimits(
	limits *store.CreatorLimits,
	meta *store.SessionMeta,
	source store.SessionPermissionPolicy,
) *store.CreatorLimits {
	level := lowerLevel(
		compozyconfig.PermissionMode(limits.Level),
		compozyconfig.PermissionMode(
			reportedPermissionMode(meta.EffectivePermissionsValue(), meta.PermissionModeDegraded),
		),
	)
	grant := workspaceaccess.NarrowGrant(meta.EffectiveWorkspaceAccess, limits.WorkspaceAccess)
	return limitsFromPolicy(string(level), grant, intersectCreatorPolicy(source, limits))
}

// A generated tool budget does not restrict another definition. An explicit empty list does.
func intersectCreatorPolicy(
	policy store.SessionPermissionPolicy,
	limits *store.CreatorLimits,
) store.SessionPermissionPolicy {
	if limits.Tools != nil {
		if policy.ToolsMode == store.PermissionList {
			policy.Tools = slices.DeleteFunc(
				slices.Clone(policy.Tools),
				func(id string) bool { return !slices.Contains(*limits.Tools, id) },
			)
		} else {
			policy.Tools = slices.Clone(*limits.Tools)
		}
		policy.ToolsMode = store.PermissionList
		policy.MaterializedTools = false
	}
	if limits.PathsMode == store.PermissionList {
		paths := agentinstance.IntersectPermissions(
			policy,
			store.SessionPermissionPolicy{WorkspacePathsMode: limits.PathsMode, WorkspacePaths: limits.Paths},
		)
		policy.WorkspacePathsMode, policy.WorkspacePaths = paths.WorkspacePathsMode, paths.WorkspacePaths
	}
	return policy
}

func (m *Manager) applyCreatorLimits(spec *sessionStartSpec, resolved *compozyconfig.ResolvedAgent) error {
	limits := spec.creator.Limits
	if limits == nil {
		return nil
	}
	level := lowerLevel(m.startPermissions(resolved.Permissions), compozyconfig.PermissionMode(limits.Level))
	if spec.permissions != "" {
		level = lowerLevel(level, spec.permissions)
	}
	spec.permissions = level
	policy := intersectCreatorPolicy(spec.lineage.PermissionPolicy.Thaw(), limits)
	if policy.ToolsMode == store.PermissionList {
		tools, err := concreteDelegationTools(*resolved, m.toolsetCatalog, m.toolUniverse)
		if err != nil {
			return err
		}
		definition := store.SessionPermissionPolicy{Tools: tools, ToolsMode: store.PermissionInherit}
		if resolved.ToolPolicyEnforced || len(resolved.Tools) > 0 || len(resolved.Toolsets) > 0 {
			definition.ToolsMode = store.PermissionList
		}
		policy.Tools = agentinstance.IntersectPermissions(policy, definition).Tools
		resolved.ToolPolicyEnforced = true
		resolved.Tools = slices.Clone(policy.Tools)
		resolved.Toolsets = nil
	}
	spec.lineage.PermissionPolicy = store.FreezePermissionPolicy(policy)
	return nil
}

func validateCreatorLaunch(
	spec *sessionStartSpec,
	level compozyconfig.PermissionMode,
	cwd string,
	dirs []string,
) error {
	if spec.creator.Limits == nil {
		return nil
	}
	if level.Rank() < 0 || level.Rank() > spec.permissions.Rank() {
		return fmt.Errorf("%w: the session exceeds the creator permission level", ErrValidation)
	}
	return validateInstancePaths(spec.lineage.PermissionPolicy.Thaw(), cwd, dirs)
}
