package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

const (
	hostAPILoopUsageChildrenPageLimit = 500
	hostAPILoopUsageChildrenMax       = 10_000
	hostAPILoopUsageChildrenTruncated = "children_truncated"
)

// handleLoopsUsage reads at most 10,000 direct children; larger results are marked incomplete.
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
	readScope := hostAPILoopUsageReadScope(ctx)
	if !readScope.Matches(parent.ProfileID) {
		return nil, notFoundRPCError("loop_run", runID, looppkg.ErrRunNotFound)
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

	children, truncated, err := h.listLoopUsageChildren(
		ctx,
		looppkg.WorkspaceID(workspace.ID),
		looppkg.RunID(runID),
		readScope,
	)
	if err != nil {
		return nil, unavailableRPCError(fmt.Errorf("list child loop runs: %w", err))
	}
	if truncated {
		result.Complete = false
		result.Missing = append(result.Missing, hostAPILoopUsageChildrenTruncated)
	}
	slices.SortFunc(children, func(left, right looppkg.Run) int {
		if result := left.CreatedAt.Compare(right.CreatedAt); result != 0 {
			return result
		}
		return strings.Compare(string(left.ID), string(right.ID))
	})
	h.appendLoopUsageChildren(ctx, looppkg.WorkspaceID(workspace.ID), children, readScope, &result)
	if len(result.Children) > 0 || len(result.Missing) > 0 {
		result.Scope = "nested"
	}
	return result, nil
}

func (h *HostAPIHandler) listLoopUsageChildren(
	ctx context.Context,
	workspaceID looppkg.WorkspaceID,
	parentRunID looppkg.RunID,
	readScope store.ReadScope,
) ([]looppkg.Run, bool, error) {
	children := make([]looppkg.Run, 0, hostAPILoopUsageChildrenPageLimit)
	var after *looppkg.RunListPosition
	for {
		limit := hostAPILoopUsageChildrenPageLimit
		if remaining := hostAPILoopUsageChildrenMax - len(children); remaining < limit {
			limit = remaining
		}
		if limit == 0 {
			limit = 1
		}
		page, err := h.loopRuns.ListLoopRuns(ctx, looppkg.RunListQuery{
			ReadScope:       readScope,
			WorkspaceID:     workspaceID,
			ParentLoopRunID: parentRunID,
			Limit:           limit,
			After:           after,
		})
		if err != nil {
			return nil, false, err
		}
		if len(children) == hostAPILoopUsageChildrenMax {
			return children, len(page) > 0, nil
		}
		children = append(children, page...)
		if len(page) < limit {
			return children, false, nil
		}
		last := page[len(page)-1]
		after = &looppkg.RunListPosition{CreatedAt: last.CreatedAt, ID: last.ID}
	}
}

func int64AdditionOverflows(left, right int64) bool {
	return (right > 0 && left > math.MaxInt64-right) || (right < 0 && left < math.MinInt64-right)
}

func (h *HostAPIHandler) appendLoopUsageChildren(
	ctx context.Context,
	workspaceID looppkg.WorkspaceID,
	children []looppkg.Run,
	readScope store.ReadScope,
	result *extensioncontract.LoopsUsageResult,
) {
	for index := range children {
		child := &children[index]
		childRun, err := h.loopRuns.GetLoopRun(ctx, workspaceID, child.ID)
		if err != nil || !readScope.Matches(childRun.ProfileID) {
			result.Complete = false
			result.Missing = append(result.Missing, string(child.ID))
			continue
		}
		if int64AdditionOverflows(result.TotalTokens, childRun.TokensUsed) {
			result.Complete = false
			remaining := children[index:]
			for remainingIndex := range remaining {
				result.Missing = append(result.Missing, string(remaining[remainingIndex].ID))
			}
			return
		}
		result.Children = append(result.Children, loopRunUsageFromRun(&childRun))
		result.TotalTokens += childRun.TokensUsed
	}
}

func hostAPILoopUsageReadScope(ctx context.Context) store.ReadScope {
	key, ok := hostAPIInstanceKeyFromContext(ctx)
	if ok && key.IsProfileScoped() {
		return store.ReadScope{ProfileID: key.ProfileID}
	}
	return store.ReadScope{AllProfiles: true}
}

func loopRunUsageFromRun(run *looppkg.Run) extensioncontract.LoopRunUsage {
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
