package loop

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/actor"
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
	candidates, reason, err := s.listBulkQuarantineCandidates(
		ctx,
		input.WorkspaceID,
		input.AllWorkspaces,
		input.RunID,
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
		Items:  make([]BulkNodeItemResult, 0, len(candidates)),
	}
	for _, candidate := range candidates {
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
	return result, nil
}

// CancelQuarantinedByReason cancels quarantined nodes matching QuarantineReason in isolated
// revision-and-cause-fenced transactions.
func (s *service) CancelQuarantinedByReason(
	ctx context.Context,
	input BulkNodeReasonInput,
) (BulkNodeResult, error) {
	candidates, reason, err := s.listBulkQuarantineCandidates(
		ctx,
		input.WorkspaceID,
		input.AllWorkspaces,
		input.RunID,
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
		Items:  make([]BulkNodeItemResult, 0, len(candidates)),
	}
	cancelReason := strings.TrimSpace(input.Reason)
	if cancelReason == "" {
		cancelReason = "bulk quarantine cancel: " + reason
	}
	for _, candidate := range candidates {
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
	candidates, reason, err := s.listBulkQuarantineCandidates(
		ctx,
		input.WorkspaceID,
		input.AllWorkspaces,
		input.RunID,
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
		Items:  make([]BulkNodeItemResult, 0, len(candidates)),
	}
	for _, candidate := range candidates {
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
	return result, nil
}

func (s *service) listBulkQuarantineCandidates(
	ctx context.Context,
	ws WorkspaceID,
	allWorkspaces bool,
	runID RunID,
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
	candidates, err := collectBulkQuarantineCandidates(ctx, reader, baseQuery, limit)
	if err != nil {
		return nil, "", err
	}
	return candidates, baseQuery.Reason, nil
}

func collectBulkQuarantineCandidates(
	ctx context.Context,
	reader QuarantinedNodeReader,
	baseQuery QuarantinedNodeQuery,
	explicitLimit int,
) ([]QuarantinedNodeCandidate, error) {
	type candidateKey struct {
		ws     WorkspaceID
		runID  RunID
		nodeID NodeID
	}
	seen := make(map[candidateKey]struct{})
	var all []QuarantinedNodeCandidate
	query := baseQuery
	for {
		pageSize := defaultBulkQuarantineLimit
		if explicitLimit > 0 {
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
			all = append(all, candidate)
			added++
			if explicitLimit > 0 && len(all) >= explicitLimit {
				return all, nil
			}
		}
		if len(page) < pageSize || added == 0 {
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
	if candidate.ItemIndex > 0 {
		return candidate.ItemIndex
	}
	entry, err := DecodeQuarantineEntry(candidate.QuarantineEntry)
	if err != nil {
		return 0
	}
	for i := len(entry.Episodes) - 1; i >= 0; i-- {
		attempts := entry.Episodes[i].Attempts
		for j := len(attempts) - 1; j >= 0; j-- {
			if attempts[j].ItemIndex > 0 {
				return attempts[j].ItemIndex
			}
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
