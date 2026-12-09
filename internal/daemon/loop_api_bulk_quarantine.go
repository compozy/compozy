package daemon

import (
	"context"
	"fmt"
	"strings"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	looppkg "github.com/compozy/compozy/internal/loop"
)

var _ core.LoopBulkQuarantineService = (*daemonLoopAPIService)(nil)

func (s *daemonLoopAPIService) BulkRequeueLoopNodes(
	ctx context.Context,
	workspaceID string,
	runID string,
	req contract.LoopBulkNodeReasonRequest,
	actor actorpkg.Context,
) (contract.LoopBulkNodeResponse, error) {
	if err := s.requireLoopRunMutationScope(ctx, workspaceID, runID, actor); err != nil {
		return contract.LoopBulkNodeResponse{}, err
	}
	ws, err := normalizeLoopWorkspaceID(workspaceID)
	if err != nil {
		return contract.LoopBulkNodeResponse{}, err
	}
	nodeIDs, hasNodeIDs, err := loopBulkNodeIDsDomain(req.NodeIDs)
	if err != nil {
		return contract.LoopBulkNodeResponse{}, err
	}
	lifecycle, err := s.nodeLifecycleService()
	if err != nil {
		return contract.LoopBulkNodeResponse{}, err
	}
	result, err := lifecycle.RequeueQuarantinedByReason(ctx, looppkg.BulkNodeReasonInput{
		WorkspaceID:      ws,
		RunID:            looppkg.RunID(strings.TrimSpace(runID)),
		QuarantineReason: strings.TrimSpace(req.Reason),
		HasNodeIDs:       hasNodeIDs,
		NodeIDs:          nodeIDs,
		Reason:           strings.TrimSpace(req.Note),
		Limit:            req.Limit,
		Actor:            actor,
	})
	if err != nil {
		return contract.LoopBulkNodeResponse{}, err
	}
	return loopBulkNodeResponse(result), nil
}

func (s *daemonLoopAPIService) BulkCancelLoopNodes(
	ctx context.Context,
	workspaceID string,
	runID string,
	req contract.LoopBulkNodeReasonRequest,
	actor actorpkg.Context,
) (contract.LoopBulkNodeResponse, error) {
	if err := s.requireLoopRunMutationScope(ctx, workspaceID, runID, actor); err != nil {
		return contract.LoopBulkNodeResponse{}, err
	}
	ws, err := normalizeLoopWorkspaceID(workspaceID)
	if err != nil {
		return contract.LoopBulkNodeResponse{}, err
	}
	nodeIDs, hasNodeIDs, err := loopBulkNodeIDsDomain(req.NodeIDs)
	if err != nil {
		return contract.LoopBulkNodeResponse{}, err
	}
	lifecycle, err := s.nodeLifecycleService()
	if err != nil {
		return contract.LoopBulkNodeResponse{}, err
	}
	result, err := lifecycle.CancelQuarantinedByReason(ctx, looppkg.BulkNodeReasonInput{
		WorkspaceID:      ws,
		RunID:            looppkg.RunID(strings.TrimSpace(runID)),
		QuarantineReason: strings.TrimSpace(req.Reason),
		HasNodeIDs:       hasNodeIDs,
		NodeIDs:          nodeIDs,
		Reason:           strings.TrimSpace(req.Note),
		Limit:            req.Limit,
		Actor:            actor,
	})
	if err != nil {
		return contract.LoopBulkNodeResponse{}, err
	}
	return loopBulkNodeResponse(result), nil
}

func (s *daemonLoopAPIService) BulkAmendLoopNodes(
	ctx context.Context,
	workspaceID string,
	runID string,
	req contract.LoopBulkNodeAmendRequest,
	actor actorpkg.Context,
) (contract.LoopBulkNodeResponse, error) {
	if err := s.requireLoopRunMutationScope(ctx, workspaceID, runID, actor); err != nil {
		return contract.LoopBulkNodeResponse{}, err
	}
	ws, err := normalizeLoopWorkspaceID(workspaceID)
	if err != nil {
		return contract.LoopBulkNodeResponse{}, err
	}
	nodeIDs, hasNodeIDs, err := loopBulkNodeIDsDomain(req.NodeIDs)
	if err != nil {
		return contract.LoopBulkNodeResponse{}, err
	}
	lifecycle, err := s.nodeLifecycleService()
	if err != nil {
		return contract.LoopBulkNodeResponse{}, err
	}
	result, err := lifecycle.AmendQuarantinedByReason(ctx, looppkg.BulkWatchAmendInput{
		WorkspaceID:      ws,
		RunID:            looppkg.RunID(strings.TrimSpace(runID)),
		QuarantineReason: strings.TrimSpace(req.Reason),
		HasNodeIDs:       hasNodeIDs,
		NodeIDs:          nodeIDs,
		Events:           loopWatchEventOverridesDomain(req.Events),
		Reason:           strings.TrimSpace(req.Note),
		Limit:            req.Limit,
		Actor:            actor,
	})
	if err != nil {
		return contract.LoopBulkNodeResponse{}, err
	}
	return loopBulkNodeResponse(result), nil
}

func loopBulkNodeIDsDomain(input []string) ([]looppkg.NodeID, bool, error) {
	if input == nil {
		return nil, false, nil
	}
	if len(input) == 0 {
		return nil, true, fmt.Errorf("%w: node_ids must not be empty when specified", looppkg.ErrValidation)
	}
	seen := make(map[looppkg.NodeID]struct{}, len(input))
	ids := make([]looppkg.NodeID, 0, len(input))
	for _, raw := range input {
		id := looppkg.NodeID(strings.TrimSpace(raw))
		if id == "" {
			return nil, true, fmt.Errorf("%w: node_ids entries must be non-empty", looppkg.ErrValidation)
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids, true, nil
}

func loopWatchEventOverridesDomain(input []contract.LoopWatchEventOverride) []looppkg.WatchEventOverride {
	overrides := make([]looppkg.WatchEventOverride, 0, len(input))
	for _, entry := range input {
		overrides = append(overrides, looppkg.WatchEventOverride{
			Kind:   strings.TrimSpace(entry.Kind),
			Filter: strings.TrimSpace(entry.Filter),
		})
	}
	return overrides
}

func loopBulkNodeResponse(result looppkg.BulkNodeResult) contract.LoopBulkNodeResponse {
	items := make([]contract.LoopBulkNodeResultItem, 0, len(result.Items))
	for _, item := range result.Items {
		items = append(items, contract.LoopBulkNodeResultItem{
			WorkspaceID: string(item.WorkspaceID),
			RunID:       string(item.RunID),
			NodeID:      string(item.NodeID),
			ItemIndex:   item.ItemIndex,
			Outcome:     string(item.Outcome),
			Code:        item.Code,
			Message:     item.Message,
		})
	}
	return contract.LoopBulkNodeResponse{
		Action:    result.Action,
		Reason:    result.Reason,
		Results:   items,
		Succeeded: result.Succeeded,
		Skipped:   result.Skipped,
		Failed:    result.Failed,
	}
}
