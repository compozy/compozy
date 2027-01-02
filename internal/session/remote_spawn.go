package session

import (
	"context"
	"errors"
	"slices"

	"github.com/compozy/compozy/internal/store"
)

// Until reservation, the active turn owns the decision. After reservation the roster owns replay.
type remoteSpawnDecision struct {
	fingerprint string
	narrowing   *SubagentPermissionNarrowing
	err         error
}

func (s *subagentService) checkRemoteSpawn(
	ctx context.Context,
	req *SubagentRequest,
	row *store.SessionSubagent,
	r *subagentResolution,
) error {
	if s.starts == nil || s.starts.manager.hooks.Spawn == nil {
		return nil
	}
	m := s.starts.manager
	active, ok := m.Get(row.ParentSessionID)
	if !ok {
		return ErrSubagentParentNotActive
	}
	parent := active.Info()
	active.mu.RLock()
	decision, found := active.remoteSpawnDecisions[row.ID]
	active.mu.RUnlock()
	if found && decision.fingerprint != row.RequestFingerprint {
		return invalidSubagent("idempotency_key reused with a different request.")
	}
	if !found {
		ceiling := store.NormalizeSessionLineage(parent.ID, parent.Lineage).PermissionPolicy.Thaw()
		if r.authority != nil {
			ceiling = *r.authority
		}
		child := r.policy
		if child.ToolsMode == store.PermissionInherit {
			child.Tools = ceiling.Tools
		}
		if child.MCPServersMode == store.PermissionInherit {
			child.MCPServers = ceiling.MCPServers
		}
		decision.fingerprint = row.RequestFingerprint
		decision.narrowing, decision.err = m.RemoteSpawnPolicy(ctx, parent, row, "", ceiling, child)
		active.mu.Lock()
		if active.currentTurnID == row.ParentTurnID && (ctx.Err() == nil || !errors.Is(decision.err, ctx.Err())) {
			if active.remoteSpawnDecisions == nil {
				active.remoteSpawnDecisions = make(map[string]remoteSpawnDecision)
			}
			active.remoteSpawnDecisions[row.ID] = decision
		}
		active.mu.Unlock()
	}
	if decision.err != nil {
		return decision.err
	}
	if n := decision.narrowing; n != nil {
		req.Narrowing = mergeNarrowing(req.Narrowing, n)
		_, policy, authority, err := s.delegationPermissions(ctx, parent, *req, SubagentPermissionLimit{Mode: r.limit})
		if err != nil {
			return err
		}
		r.policy, r.authority = policy, authority
		if n.WorkspacePaths != nil {
			return errSpawnRequiresLocal
		}
	}
	return nil
}

// Each list of the hook replaces the requested list. A nil list keeps the request.
func mergeNarrowing(requested, hook *SubagentPermissionNarrowing) *SubagentPermissionNarrowing {
	var limits SubagentPermissionNarrowing
	if requested != nil {
		limits = *requested
	}
	if hook.Tools != nil {
		limits.Tools = hook.Tools
	}
	if hook.MCPServers != nil {
		limits.MCPServers = hook.MCPServers
	}
	if hook.Skills != nil {
		limits.Skills = hook.Skills
	}
	if hook.WorkspacePaths != nil {
		limits.WorkspacePaths = hook.WorkspacePaths
	}
	return &limits
}

var errSpawnRequiresLocal = errors.New("session: a spawn hook requires a local subagent")

// RemoteSpawnPolicy runs the same policy on each computer. Only changed categories become explicit lists.
func (m *Manager) RemoteSpawnPolicy(ctx context.Context, parent *Info, row *store.SessionSubagent, worktreeID string,
	ceiling, child store.SessionPermissionPolicy) (*SubagentPermissionNarrowing, error) {
	child = store.NormalizeSessionPermissionPolicy(child)
	if child.WorkspacePathsMode == store.PermissionInherit && len(child.WorkspacePaths) == 0 {
		// A hook cannot limit the inherited folders when the request names none.
		if len(ceiling.WorkspacePaths) == 0 && parent.Workspace != "" {
			ceiling.WorkspacePaths = []string{parent.Workspace}
		}
		child.WorkspacePaths = ceiling.WorkspacePaths
	}
	opts := subagentSpawnOptions(row, SubagentTarget{Agent: row.RuntimeAgent}, "", child)
	opts.Subagent.WorktreeID = worktreeID
	lineage, err := m.spawnLineage(ctx, parent, &opts)
	if err != nil {
		return nil, err
	}
	result, _, changed, err := m.dispatchSpawnPreCreateWithPolicies(ctx, parent, &opts, lineage, ceiling, child)
	if err != nil || !changed {
		return nil, err
	}
	if result.AgentName != opts.AgentName {
		return nil, errSpawnRequiresLocal
	}
	policy := result.PermissionPolicy
	if child.WorkspacePathsMode == store.PermissionInherit {
		// The inherited folders belong to this computer. A hook that omits them sets no folder limit.
		policy.WorkspacePaths = child.WorkspacePaths
		if result.hookFolders != nil {
			policy.WorkspacePaths = result.hookFolders
			policy = store.NormalizeSessionPermissionPolicy(policy)
		}
	}
	changedNames := func(before, after []string) []string {
		if slices.Equal(before, after) {
			return nil
		}
		return append([]string{}, after...)
	}
	return &SubagentPermissionNarrowing{
		Tools:          changedNames(child.Tools, policy.Tools),
		Skills:         changedNames(child.Skills, policy.Skills),
		MCPServers:     changedNames(child.MCPServers, policy.MCPServers),
		WorkspacePaths: changedNames(child.WorkspacePaths, policy.WorkspacePaths),
	}, nil
}
