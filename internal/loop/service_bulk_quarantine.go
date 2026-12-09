package loop

import (
	"context"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/loop/dsl"
)

// AmendQuarantinedWatch validates replacement watch/wait event subscriptions and records them on
// a quarantined node's control entry without clearing quarantine.
func (s *service) AmendQuarantinedWatch(
	ctx context.Context,
	input WatchAmendInput,
) (WatchAmendResult, error) {
	run, err := s.requireMutableRun(ctx, input.WorkspaceID, input.RunID, input.Actor)
	if err != nil {
		return WatchAmendResult{}, err
	}
	amendStore, ok := s.store.(NodeWatchAmendStore)
	if !ok {
		return WatchAmendResult{}, fmt.Errorf("%w: node watch amend store is unavailable", ErrActionDependencyMissing)
	}
	controlReader, ok := s.store.(NodeControlReader)
	if !ok {
		return WatchAmendResult{}, fmt.Errorf("%w: node control reader is unavailable", ErrActionDependencyMissing)
	}
	nodeID := NodeID(strings.TrimSpace(string(input.NodeID)))
	if nodeID == "" {
		return WatchAmendResult{}, fmt.Errorf("%w: node_id is required", ErrValidation)
	}
	isWait, err := s.watchAmendNodeIsWait(ctx, run, nodeID)
	if err != nil {
		return WatchAmendResult{}, err
	}
	controls, err := controlReader.ListNodeControls(ctx, run.WorkspaceID, run.ID)
	if err != nil {
		return WatchAmendResult{}, err
	}
	control, found := nodeControlsByID(controls)[nodeID]
	if !found || !control.Quarantined {
		return WatchAmendResult{}, reasonError(
			ReasonCodeNodeNotQuarantined,
			ErrNodeNotQuarantined,
			map[string]string{metadataNodeIDKey: string(nodeID)},
		)
	}
	if input.ExpectedRevision != nil && control.Revision != *input.ExpectedRevision {
		return WatchAmendResult{}, reasonError(
			ReasonCodeNodeBusy,
			ErrNodeBusy,
			map[string]string{metadataNodeIDKey: string(nodeID)},
		)
	}
	now := s.now().UTC()
	encoded, err := ApplyQuarantineWatchAmendment(
		control.QuarantineEntry,
		nodeID,
		input.Events,
		isWait,
		input.Actor,
		input.Reason,
		now,
	)
	if err != nil {
		return WatchAmendResult{}, err
	}
	expectedRev := input.ExpectedRevision
	if expectedRev == nil {
		expectedRev = new(control.Revision)
	}
	return amendStore.AmendQuarantinedNodeWatch(ctx, WatchAmendMutation{
		WorkspaceID:      run.WorkspaceID,
		RunID:            run.ID,
		NodeID:           nodeID,
		Events:           input.Events,
		QuarantineEntry:  encoded,
		Reason:           strings.TrimSpace(input.Reason),
		ExpectedRevision: expectedRev,
		Actor:            input.Actor,
		RequestedAt:      now,
	})
}

func (s *service) watchAmendNodeIsWait(ctx context.Context, run Run, nodeID NodeID) (bool, error) {
	resolved, err := s.pinnedResolvedDefinition(ctx, run)
	if err != nil {
		return false, err
	}
	node, found := graphNode(resolved.Definition.Graph, nodeID)
	if !found {
		return false, fmt.Errorf("%w: node %q is not present in the executed definition", ErrValidation, nodeID)
	}
	if isWatchEventsNode(node) {
		return false, nil
	}
	if node.Class == dsl.NodeClassControl && dsl.ControlKind(node.Kind) == dsl.ControlWait {
		var params dsl.WaitParams
		if err := node.Params.Decode(&params); err != nil {
			return false, fmt.Errorf("%w: decode wait node %q: %w", ErrValidation, nodeID, err)
		}
		if params.Event != nil {
			return true, nil
		}
	}
	return false, fmt.Errorf(
		"%w: node %q is not a watch-events or event-backed wait node",
		ErrValidation,
		nodeID,
	)
}

// RequeueQuarantinedByReason requeues quarantined nodes matching QuarantineReason in isolated
// revision-fenced transactions. Unamended watch-retired nodes are skipped with node_amend_required.
func (s *service) RequeueQuarantinedByReason(
	ctx context.Context,
	input BulkNodeReasonInput,
) (BulkNodeResult, error) {
	targetNodeIDs, err := normalizeBulkTargetNodeIDs(input.HasNodeIDs, input.NodeIDs, input.Limit)
	if err != nil {
		return BulkNodeResult{}, err
	}
	candidates, reason, err := s.listBulkQuarantineCandidates(
		ctx,
		input.WorkspaceID,
		input.AllWorkspaces,
		input.RunID,
		targetNodeIDs,
		input.QuarantineReason,
		input.Limit,
		input.Actor,
	)
	if err != nil {
		return BulkNodeResult{}, err
	}
	result := BulkNodeResult{
		Action: "requeue",
		Reason: reason,
		Items:  make([]BulkNodeItemResult, 0, max(len(candidates), len(targetNodeIDs))),
	}
	matched := make(map[NodeID]bool, len(candidates))
	for _, candidate := range candidates {
		matched[candidate.NodeID] = true
		item := BulkNodeItemResult{
			WorkspaceID: candidate.WorkspaceID,
			RunID:       candidate.RunID,
			NodeID:      candidate.NodeID,
			ItemIndex:   resolveCandidateItemIndex(candidate),
		}
		entry, decodeErr := DecodeQuarantineEntry(candidate.QuarantineEntry)
		if decodeErr == nil && QuarantineEntryNeedsWatchAmend(entry) {
			item.Outcome = BulkNodeOutcomeSkipped
			item.Code = string(ReasonCodeNodeAmendRequired)
			item.Message = ErrNodeAmendRequired.Error()
			result.Skipped++
			result.Items = append(result.Items, item)
			continue
		}
		_, requeueErr := s.requeueNodeWithRevision(
			ctx,
			candidate.WorkspaceID,
			candidate.RunID,
			candidate.NodeID,
			input.Reason,
			new(candidate.Revision),
			input.Actor,
		)
		classifyBulkNodeError(&result, &item, BulkNodeOutcomeRequeued, requeueErr)
		result.Items = append(result.Items, item)
	}
	appendMissingTargetedBulkNodes(&result, input.WorkspaceID, input.RunID, targetNodeIDs, matched)
	return result, nil
}

// CancelQuarantinedByReason cancels quarantined nodes matching QuarantineReason in isolated
// revision-and-cause-fenced transactions.
func (s *service) CancelQuarantinedByReason(
	ctx context.Context,
	input BulkNodeReasonInput,
) (BulkNodeResult, error) {
	targetNodeIDs, err := normalizeBulkTargetNodeIDs(input.HasNodeIDs, input.NodeIDs, input.Limit)
	if err != nil {
		return BulkNodeResult{}, err
	}
	candidates, reason, err := s.listBulkQuarantineCandidates(
		ctx,
		input.WorkspaceID,
		input.AllWorkspaces,
		input.RunID,
		targetNodeIDs,
		input.QuarantineReason,
		input.Limit,
		input.Actor,
	)
	if err != nil {
		return BulkNodeResult{}, err
	}
	result := BulkNodeResult{
		Action: "cancel",
		Reason: reason,
		Items:  make([]BulkNodeItemResult, 0, max(len(candidates), len(targetNodeIDs))),
	}
	cancelReason := strings.TrimSpace(input.Reason)
	if cancelReason == "" {
		cancelReason = "bulk quarantine cancel: " + reason
	}
	matched := make(map[NodeID]bool, len(candidates))
	for _, candidate := range candidates {
		matched[candidate.NodeID] = true
		item := BulkNodeItemResult{
			WorkspaceID: candidate.WorkspaceID,
			RunID:       candidate.RunID,
			NodeID:      candidate.NodeID,
			ItemIndex:   resolveCandidateItemIndex(candidate),
		}
		cancelErr := s.cancelNodeWithGuard(
			ctx,
			candidate.WorkspaceID,
			candidate.RunID,
			candidate.NodeID,
			nil,
			cancelReason,
			new(candidate.Revision),
			reason,
			input.Actor,
		)
		classifyBulkNodeError(&result, &item, BulkNodeOutcomeCanceled, cancelErr)
		result.Items = append(result.Items, item)
	}
	appendMissingTargetedBulkNodes(&result, input.WorkspaceID, input.RunID, targetNodeIDs, matched)
	return result, nil
}

// AmendQuarantinedByReason amends watch/wait subscriptions on quarantined nodes matching
// QuarantineReason in isolated revision-fenced transactions.
func (s *service) AmendQuarantinedByReason(
	ctx context.Context,
	input BulkWatchAmendInput,
) (BulkNodeResult, error) {
	if len(input.Events) == 0 {
		return BulkNodeResult{}, fmt.Errorf("%w: bulk watch amendment requires events", ErrValidation)
	}
	targetNodeIDs, err := normalizeBulkTargetNodeIDs(input.HasNodeIDs, input.NodeIDs, input.Limit)
	if err != nil {
		return BulkNodeResult{}, err
	}
	candidates, reason, err := s.listBulkQuarantineCandidates(
		ctx,
		input.WorkspaceID,
		input.AllWorkspaces,
		input.RunID,
		targetNodeIDs,
		input.QuarantineReason,
		input.Limit,
		input.Actor,
	)
	if err != nil {
		return BulkNodeResult{}, err
	}
	result := BulkNodeResult{
		Action: "amend",
		Reason: reason,
		Items:  make([]BulkNodeItemResult, 0, max(len(candidates), len(targetNodeIDs))),
	}
	matched := make(map[NodeID]bool, len(candidates))
	for _, candidate := range candidates {
		matched[candidate.NodeID] = true
		item := BulkNodeItemResult{
			WorkspaceID: candidate.WorkspaceID,
			RunID:       candidate.RunID,
			NodeID:      candidate.NodeID,
			ItemIndex:   resolveCandidateItemIndex(candidate),
		}
		_, amendErr := s.AmendQuarantinedWatch(ctx, WatchAmendInput{
			WorkspaceID:      candidate.WorkspaceID,
			RunID:            candidate.RunID,
			NodeID:           candidate.NodeID,
			Events:           input.Events,
			Reason:           input.Reason,
			ExpectedRevision: new(candidate.Revision),
			Actor:            input.Actor,
		})
		classifyBulkNodeError(&result, &item, BulkNodeOutcomeAmended, amendErr)
		result.Items = append(result.Items, item)
	}
	appendMissingTargetedBulkNodes(&result, input.WorkspaceID, input.RunID, targetNodeIDs, matched)
	return result, nil
}
