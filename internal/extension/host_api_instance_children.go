package extensionpkg

import (
	"context"
	"errors"
	"fmt"
	"slices"

	apicontract "github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/subprocess"
)

const childBudgetCode = "instance_budget_exhausted"

// authorizeChildParent runs after receipt replay and before checkout provisioning.
// Annotation admission uses the same rules without reserving a member slot.
func (h *HostAPIHandler) authorizeChildParent(
	ctx context.Context,
	parent *session.Info,
) (*session.InstanceCeiling, error) {
	lineage := store.NormalizeSessionLineage(parent.ID, parent.Lineage)
	if parent.Type == session.SessionTypeSpawned || parent.Type == session.SessionTypeCoordinator ||
		parent.Type == session.SessionTypeTriage {
		return nil, parentPolicyRestricted()
	}
	if lineage.Kind == store.LineageKindSide {
		return nil, invalidParamsRPCError(session.ErrSideFixedParent)
	}
	ceiling, err := h.children.manager.ChildCeiling(ctx, parent.ID)
	if err != nil {
		return nil, err
	}
	policy := lineage.PermissionPolicy.Thaw()
	if ceiling == nil {
		if parent.SpendInstanceID != "" {
			return nil, childDepthError()
		}
		if parent.InstanceID != "" || policy.ToolsMode == store.PermissionList ||
			lineage.SpawnBudget != (store.SessionSpawnBudget{}) {
			return nil, parentPolicyRestricted()
		}
		return nil, nil
	}
	return h.authorizeInstanceParent(ctx, parent.ID, ceiling)
}

func (h *HostAPIHandler) authorizeInstanceParent(
	ctx context.Context, id string, ceiling *session.InstanceCeiling,
) (*session.InstanceCeiling, error) {
	// A budget pause clears ActiveMainID, but the published main still owns the pause.
	pausedMain := ceiling.Main && budgetPause(ceiling.PauseReason)
	if (!ceiling.ActiveMain && !pausedMain) || ceiling.InstanceID == "" {
		return nil, childDepthError()
	}
	if !ceiling.Swarm.Enabled {
		return nil, childSessionRPCError(
			CapabilityDeniedCode,
			"instance_children_disabled",
			"The operator disabled child sessions for always-on agents.",
		)
	}
	if budgetPause(ceiling.PauseReason) {
		return nil, childBudgetError()
	}
	if err := h.children.manager.CheckInstanceBudget(ctx, id); err != nil {
		if errors.Is(err, store.ErrDailyBudgetTurnBlocked) || errors.Is(err, store.ErrDailyBudgetRecoveryPending) {
			return nil, childBudgetError()
		}
		return nil, err
	}
	return ceiling, nil
}

func budgetPause(reason string) bool {
	return reason == "daily_budget" || reason == "daily_budget_recovery"
}

func childDepthError() error {
	return childSessionRPCError(
		CapabilityDeniedCode,
		"instance_child_depth",
		"Only the active main session of the agent can create children.",
	)
}

func childBudgetError() error {
	return childSessionRPCError(CapabilityDeniedCode, childBudgetCode, "The agent reached its spending limit.")
}

func (h *HostAPIHandler) admitInstanceChild(
	ctx context.Context,
	parent *session.Info,
	ceiling *session.InstanceCeiling,
	checkout string,
) error {
	if checkout != "" && checkout != parent.WorktreeID {
		occupied, err := h.children.store.ChildWorktreeOccupied(ctx, parent.WorkspaceID, checkout)
		if err != nil {
			return err
		}
		if !occupied {
			return h.checkChildCapacity(ctx, ceiling)
		}
	}
	return childSessionRPCError(
		CapabilityDeniedCode,
		"instance_child_needs_worktree",
		"Each child of an always-on agent needs its own worktree.",
	)
}

func (h *HostAPIHandler) checkChildCapacity(ctx context.Context, ceiling *session.InstanceCeiling) error {
	live, err := h.children.store.CountLiveInstanceChildren(ctx, ceiling.InstanceID)
	if err != nil {
		return err
	}
	limit := ceiling.Swarm.MaxLiveMembers
	if live >= int64(limit) {
		return subprocess.NewRPCError(
			CapabilityDeniedCode,
			fmt.Sprintf("The agent has %d live members. The limit is %d.", live, limit),
			map[string]any{hostAPIErrorCodeKey: "instance_child_limit", "live": live, hostAPILimitKey: limit},
		)
	}
	return nil
}

func requireChildTools(ctx context.Context, c *session.InstanceCeiling, names []string) error {
	if c.Policy.ToolsMode == store.PermissionInherit {
		return nil
	}
	prefix := "ext__" + hostAPIExtensionNameFromContext(ctx) + "__"
	for _, name := range names {
		if !slices.Contains(c.Policy.Tools, prefix+name) {
			return childSessionRPCError(
				CapabilityDeniedCode,
				"instance_child_tools_denied",
				"The agent does not permit the extension tools that its children need.",
			)
		}
	}
	return nil
}

func (h *HostAPIHandler) instanceTeam(
	ctx context.Context,
	info *session.Info,
) (*apicontract.AgentInstanceTeam, error) {
	if info.InstanceID == "" || h.children.manager == nil || h.children.store == nil {
		return nil, nil
	}
	ceiling, err := h.children.manager.ChildCeiling(ctx, info.ID)
	if err != nil || ceiling == nil || !ceiling.Main {
		return nil, err
	}
	live, err := h.children.store.CountLiveInstanceChildren(ctx, ceiling.InstanceID)
	if err != nil {
		return nil, err
	}
	return apicontract.AgentInstanceTeamFromSession(info, ceiling, live), nil
}
