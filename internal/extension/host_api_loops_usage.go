package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

const hostAPILoopUsageChildrenLimit = 500

func (h *HostAPIHandler) handleLoopsUsage(ctx context.Context, raw json.RawMessage) (any, error) {
	var params hostAPILoopsUsageParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	workspaceID := strings.TrimSpace(params.WorkspaceID)
	runID := strings.TrimSpace(params.RunID)
	if workspaceID == "" || runID == "" {
		return nil, invalidParamsRPCError(errors.New("workspace_id and run_id are required"))
	}
	if h.workspaces == nil {
		return nil, unavailableRPCError(errors.New("workspace resolver is not configured"))
	}
	workspace, err := h.workspaces.Resolve(ctx, workspaceID)
	if err != nil {
		if errors.Is(err, workspacepkg.ErrWorkspaceNotFound) {
			return nil, notFoundRPCError("workspace", workspaceID, err)
		}
		return nil, unavailableRPCError(fmt.Errorf("resolve workspace %q: %w", workspaceID, err))
	}
	if h.loopRuns == nil {
		return nil, unavailableRPCError(errors.New("loop run reader is not configured"))
	}

	parent, err := h.loopRuns.GetLoopRun(ctx, looppkg.WorkspaceID(workspace.ID), looppkg.RunID(runID))
	if err != nil {
		return nil, mapHostAPILoopUsageRPCError(runID, err)
	}
	result := extensioncontract.LoopsUsageResult{
		RunID:       string(parent.ID),
		LoopName:    parent.LoopName,
		TokensUsed:  parent.TokensUsed,
		Children:    []extensioncontract.LoopRunUsage{},
		TotalTokens: parent.TokensUsed,
		Scope:       "self",
		Complete:    true,
		Missing:     []string{},
	}
	if !params.IncludeChildren {
		return result, nil
	}

	children, err := h.loopRuns.ListLoopRuns(ctx, looppkg.RunListQuery{
		AllWorkspaces:   false,
		ReadScope:       store.ReadScope{AllProfiles: true},
		WorkspaceID:     looppkg.WorkspaceID(workspace.ID),
		ParentLoopRunID: looppkg.RunID(runID),
		Limit:           hostAPILoopUsageChildrenLimit,
	})
	if err != nil {
		return nil, unavailableRPCError(fmt.Errorf("list child loop runs: %w", err))
	}
	slices.SortFunc(children, func(left, right looppkg.Run) int {
		if result := left.CreatedAt.Compare(right.CreatedAt); result != 0 {
			return result
		}
		return strings.Compare(string(left.ID), string(right.ID))
	})
	for _, child := range children {
		childRun, readErr := h.loopRuns.GetLoopRun(ctx, looppkg.WorkspaceID(workspace.ID), child.ID)
		if readErr != nil {
			result.Complete = false
			result.Missing = append(result.Missing, string(child.ID))
			continue
		}
		result.Children = append(result.Children, loopRunUsageFromRun(childRun))
		result.TotalTokens += childRun.TokensUsed
	}
	if len(result.Children) > 0 || len(result.Missing) > 0 {
		result.Scope = "nested"
	}
	return result, nil
}

func loopRunUsageFromRun(run looppkg.Run) extensioncontract.LoopRunUsage {
	return extensioncontract.LoopRunUsage{
		RunID:      string(run.ID),
		LoopName:   run.LoopName,
		TokensUsed: run.TokensUsed,
	}
}

func mapHostAPILoopUsageRPCError(runID string, err error) error {
	if errors.Is(err, looppkg.ErrRunNotFound) {
		return notFoundRPCError("loop_run", runID, err)
	}
	return unavailableRPCError(err)
}
