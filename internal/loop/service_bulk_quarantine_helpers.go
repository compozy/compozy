package loop

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/actor"
)

func normalizeBulkTargetNodeIDs(hasNodeIDs bool, nodeIDs []NodeID, limit int) ([]NodeID, error) {
	if limit < 0 {
		return nil, fmt.Errorf("%w: bulk quarantine limit must be non-negative", ErrValidation)
	}
	explicit := hasNodeIDs || len(nodeIDs) > 0
	if !explicit {
		return nil, nil
	}
	seen := make(map[NodeID]bool, len(nodeIDs))
	out := make([]NodeID, 0, len(nodeIDs))
	for _, raw := range nodeIDs {
		trimmed := NodeID(strings.TrimSpace(string(raw)))
		if trimmed == "" {
			return nil, fmt.Errorf("%w: node_ids must not contain empty values", ErrValidation)
		}
		if seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: explicit node_ids must not be empty", ErrValidation)
	}
	if limit > 0 && limit < len(out) {
		return nil, fmt.Errorf(
			"%w: limit (%d) cannot be smaller than distinct node_ids (%d)",
			ErrValidation, limit, len(out),
		)
	}
	return out, nil
}

func appendMissingTargetedBulkNodes(
	result *BulkNodeResult,
	ws WorkspaceID,
	runID RunID,
	targetNodeIDs []NodeID,
	matched map[NodeID]bool,
) {
	trimmedRunID := RunID(strings.TrimSpace(string(runID)))
	if len(targetNodeIDs) == 0 || trimmedRunID == "" {
		return
	}
	for _, nodeID := range targetNodeIDs {
		if matched[nodeID] {
			continue
		}
		result.Items = append(result.Items, BulkNodeItemResult{
			WorkspaceID: ws,
			RunID:       trimmedRunID,
			NodeID:      nodeID,
			Outcome:     BulkNodeOutcomeSkipped,
			Code:        string(ReasonCodeNodeNotQuarantined),
			Message:     ErrNodeNotQuarantined.Error(),
		})
		result.Skipped++
	}
}

func (s *service) listBulkQuarantineCandidates(
	ctx context.Context,
	ws WorkspaceID,
	allWorkspaces bool,
	runID RunID,
	targetNodeIDs []NodeID,
	quarantineReason string,
	limit int,
	principal actor.Context,
) ([]QuarantinedNodeCandidate, string, error) {
	if err := principal.Validate(); err != nil {
		return nil, "", fmt.Errorf("%w: actor context: %w", ErrValidation, err)
	}
	profileID, err := resolveMutationProfileID(principal)
	if err != nil {
		return nil, "", err
	}
	readScope := actor.ReadScope{ProfileID: profileID}
	if profileID == "" && principal.Actor.Kind.Normalize() == actor.KindDaemon {
		readScope = actor.ReadScope{AllProfiles: true}
	}
	reader, ok := s.store.(QuarantinedNodeReader)
	if !ok {
		return nil, "", fmt.Errorf("%w: quarantined node reader is unavailable", ErrActionDependencyMissing)
	}
	baseQuery, err := (QuarantinedNodeQuery{
		ReadScope:     readScope,
		WorkspaceID:   ws,
		AllWorkspaces: allWorkspaces,
		RunID:         runID,
		Reason:        quarantineReason,
		Limit:         defaultBulkQuarantineLimit,
	}).Normalize()
	if err != nil {
		return nil, "", err
	}
	candidates, err := collectBulkQuarantineCandidates(ctx, reader, baseQuery, targetNodeIDs, limit)
	if err != nil {
		return nil, "", err
	}
	return candidates, baseQuery.Reason, nil
}

func collectBulkQuarantineCandidates(
	ctx context.Context,
	reader QuarantinedNodeReader,
	baseQuery QuarantinedNodeQuery,
	targetNodeIDs []NodeID,
	explicitLimit int,
) ([]QuarantinedNodeCandidate, error) {
	type candidateKey struct {
		ws     WorkspaceID
		runID  RunID
		nodeID NodeID
	}
	var targetSet map[NodeID]bool
	if len(targetNodeIDs) > 0 {
		targetSet = make(map[NodeID]bool, len(targetNodeIDs))
		for _, id := range targetNodeIDs {
			targetSet[id] = true
		}
	}
	seen := make(map[candidateKey]struct{})
	var all []QuarantinedNodeCandidate
	query := baseQuery
	for {
		pageSize := defaultBulkQuarantineLimit
		if len(targetSet) == 0 && explicitLimit > 0 {
			remaining := explicitLimit - len(all)
			if remaining <= 0 {
				break
			}
			pageSize = min(pageSize, remaining)
		}
		query.Limit = pageSize
		page, err := reader.ListQuarantinedNodesByReason(ctx, query)
		if err != nil {
			return nil, err
		}
		added := 0
		for _, candidate := range page {
			key := candidateKey{ws: candidate.WorkspaceID, runID: candidate.RunID, nodeID: candidate.NodeID}
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			added++
			if len(targetSet) > 0 && !targetSet[candidate.NodeID] {
				continue
			}
			all = append(all, candidate)
			if explicitLimit > 0 && len(all) >= explicitLimit {
				return all, nil
			}
		}
		if len(page) < pageSize || added == 0 {
			break
		}
		if len(targetSet) > 0 && baseQuery.RunID != "" && len(all) >= len(targetSet) {
			break
		}
		last := page[len(page)-1]
		query.HasCursor = true
		query.AfterWorkspaceID = last.WorkspaceID
		query.AfterRunID = last.RunID
		query.AfterNodeID = last.NodeID
	}
	return all, nil
}

func resolveCandidateItemIndex(candidate QuarantinedNodeCandidate) int {
	if candidate.HasItemIndex || candidate.ItemIndex > 0 {
		return candidate.ItemIndex
	}
	entry, err := DecodeQuarantineEntry(candidate.QuarantineEntry)
	if err != nil {
		return 0
	}
	for _, episode := range slices.Backward(entry.Episodes) {
		attempts := episode.Attempts
		if len(attempts) > 0 {
			return max(0, attempts[len(attempts)-1].ItemIndex)
		}
	}
	return 0
}

func classifyBulkNodeError(
	result *BulkNodeResult,
	item *BulkNodeItemResult,
	successOutcome BulkNodeOutcome,
	err error,
) {
	if err == nil {
		item.Outcome = successOutcome
		result.Succeeded++
		return
	}
	if reasonErr, ok := errors.AsType[*ReasonError](err); ok && reasonErr.Code == ReasonCodeRunTerminal {
		item.Outcome = BulkNodeOutcomeSkipped
		item.Code = string(ReasonCodeRunTerminal)
		item.Message = err.Error()
		result.Skipped++
		return
	}
	switch {
	case errors.Is(err, ErrNodeAmendRequired):
		item.Outcome = BulkNodeOutcomeSkipped
		item.Code = string(ReasonCodeNodeAmendRequired)
		item.Message = err.Error()
		result.Skipped++
	case errors.Is(err, ErrNodeNotQuarantined):
		item.Outcome = BulkNodeOutcomeSkipped
		item.Code = string(ReasonCodeNodeNotQuarantined)
		item.Message = err.Error()
		result.Skipped++
	case errors.Is(err, ErrNodeBusy), errors.Is(err, ErrTransitionConflict):
		item.Outcome = BulkNodeOutcomeFailed
		item.Code = string(ReasonCodeNodeBusy)
		item.Message = err.Error()
		result.Failed++
	default:
		item.Outcome = BulkNodeOutcomeFailed
		if reasonErr, ok := errors.AsType[*ReasonError](err); ok && reasonErr.Code != "" {
			item.Code = string(reasonErr.Code)
		}
		item.Message = err.Error()
		result.Failed++
	}
}
