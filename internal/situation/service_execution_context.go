package situation

import (
	"context"
	"log/slog"
	"strings"

	"github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/loop/execution"
)

func (s *Service) loopExecutionContext(
	ctx context.Context,
	profileID string,
	sessionID string,
) (contract.AgentLoopExecutionContextPayload, []contract.ExecutionLeaseSummaryPayload, error) {
	store := s.executionStoreValue()
	trimmedSessionID := strings.TrimSpace(sessionID)
	if store == nil || trimmedSessionID == "" {
		return contract.AgentLoopExecutionContextPayload{}, nil, nil
	}
	readScope := actor.ReadScope{ProfileID: strings.TrimSpace(profileID)}
	if err := readScope.Validate(); err != nil {
		return contract.AgentLoopExecutionContextPayload{}, nil, err
	}

	executions, err := store.ListExecutionsBySession(ctx, trimmedSessionID)
	if err != nil {
		if isContextError(err) {
			return contract.AgentLoopExecutionContextPayload{}, nil, err
		}
		return contract.AgentLoopExecutionContextPayload{}, nil, nil
	}

	matched := make([]execution.Execution, 0, len(executions))
	for i := range executions {
		if readScope.Matches(executions[i].ProfileID) {
			matched = append(matched, executions[i])
		}
	}

	active := activeExecutionsSorted(matched)
	leases := activeExecutionLeasePayloads(active)
	selected, ok := selectActiveExecution(matched)
	if !ok {
		return contract.AgentLoopExecutionContextPayload{}, leases, nil
	}

	priorAttempts, err := s.priorExecutionSummaries(
		ctx, store, readScope, selected, DefaultExecutionContextPriorAttempts,
	)
	if err != nil {
		if isContextError(err) {
			return contract.AgentLoopExecutionContextPayload{}, nil, err
		}
		slog.Warn(
			"situation: skip loop execution prior attempts",
			"session_id", trimmedSessionID,
			"execution_id", strings.TrimSpace(selected.ID),
			"error", safeExecutionContextText(err.Error(), maxExecutionContextTextBytes),
		)
	}

	section := buildLoopExecutionContextPayload(selected, priorAttempts)
	bounded, err := enforceExecutionContextBudget(&section, DefaultExecutionContextBodyMaxBytes)
	if err != nil {
		slog.Warn(
			"situation: trim loop execution context to minimum fields",
			"session_id", trimmedSessionID,
			"execution_id", strings.TrimSpace(selected.ID),
			"error", safeExecutionContextText(err.Error(), maxExecutionContextTextBytes),
		)
		section.PriorAttempts = nil
		section.HandoffError = ""
		return section, leases, nil
	}
	return bounded, leases, nil
}

func activeExecutionLeasePayloads(active []*execution.Execution) []contract.ExecutionLeaseSummaryPayload {
	leases := make([]contract.ExecutionLeaseSummaryPayload, 0, len(active))
	for _, item := range active {
		if !item.Status.ActiveLease() {
			continue
		}
		leases = append(leases, executionLeaseSummary(item))
	}
	if len(leases) == 0 {
		return nil
	}
	return leases
}

func buildLoopExecutionContextPayload(
	selected *execution.Execution,
	priorAttempts []contract.ExecutionAttemptSummaryPayload,
) contract.AgentLoopExecutionContextPayload {
	lease := executionLeaseSummary(selected)
	return contract.AgentLoopExecutionContextPayload{
		Available:     true,
		ExecutionID:   strings.TrimSpace(selected.ID),
		LoopRunID:     strings.TrimSpace(selected.LoopRunID),
		LoopName:      safeExecutionContextText(selected.LoopName, maxExecutionContextTextBytes),
		Kind:          selected.Kind.Normalize(),
		Generation:    cloneInt64Ptr(selected.Generation),
		NodeID:        safeExecutionContextText(derefStringPtr(selected.NodeID), maxExecutionContextTextBytes),
		ItemIndex:     cloneInt64Ptr(selected.ItemIndex),
		Attempt:       selected.Attempt,
		MaxAttempts:   selected.MaxAttempts,
		Status:        selected.Status.Normalize(),
		WorktreeID:    strings.TrimSpace(selected.WorktreeID),
		Lease:         &lease,
		PriorAttempts: priorAttempts,
		HandoffError:  safeExecutionContextText(selected.Error, DefaultExecutionContextBodyMaxBytes/2),
		Limits:        executionContextRuntimeLimits(),
	}
}

func executionLeaseSummary(exec *execution.Execution) contract.ExecutionLeaseSummaryPayload {
	return contract.ExecutionLeaseSummaryPayload{
		ExecutionID:    strings.TrimSpace(exec.ID),
		LoopRunID:      strings.TrimSpace(exec.LoopRunID),
		LoopName:       safeExecutionContextText(exec.LoopName, maxExecutionContextTextBytes),
		Kind:           exec.Kind.Normalize(),
		Generation:     cloneInt64Ptr(exec.Generation),
		NodeID:         safeExecutionContextText(derefStringPtr(exec.NodeID), maxExecutionContextTextBytes),
		ItemIndex:      cloneInt64Ptr(exec.ItemIndex),
		Attempt:        exec.Attempt,
		MaxAttempts:    exec.MaxAttempts,
		Status:         exec.Status.Normalize(),
		SessionID:      strings.TrimSpace(exec.SessionID),
		WorktreeID:     strings.TrimSpace(exec.WorktreeID),
		ClaimedBy:      actorIdentityFromRef(exec.ClaimedBy),
		ClaimTokenHash: strings.TrimSpace(exec.ClaimTokenHash),
		LeaseUntil:     optionalTimePtr(exec.LeaseUntil),
		HeartbeatAt:    optionalTimePtr(exec.HeartbeatAt),
	}
}

func (s *Service) priorExecutionSummaries(
	ctx context.Context,
	store ExecutionStore,
	readScope actor.ReadScope,
	current *execution.Execution,
	limit int,
) ([]contract.ExecutionAttemptSummaryPayload, error) {
	if limit <= 0 || current == nil || strings.TrimSpace(current.LoopRunID) == "" {
		return nil, nil
	}
	executions, err := store.ListLoopRunExecutions(ctx, strings.TrimSpace(current.LoopRunID))
	if err != nil {
		return nil, err
	}
	prior := make([]*execution.Execution, 0, len(executions))
	for i := range executions {
		candidate := &executions[i]
		if !isPriorAttemptOf(readScope, current, candidate) {
			continue
		}
		prior = append(prior, candidate)
	}
	if len(prior) == 0 {
		return nil, nil
	}
	sortExecutionPointersByAttempt(prior)
	summaries := make([]contract.ExecutionAttemptSummaryPayload, 0, min(len(prior), limit))
	for _, item := range prior {
		if len(summaries) == limit {
			break
		}
		summaries = append(summaries, executionAttemptSummary(item))
	}
	return summaries, nil
}

func isPriorAttemptOf(readScope actor.ReadScope, current, candidate *execution.Execution) bool {
	if !readScope.Matches(candidate.ProfileID) {
		return false
	}
	if strings.TrimSpace(candidate.ID) == strings.TrimSpace(current.ID) {
		return false
	}
	if candidate.Kind.Normalize() != current.Kind.Normalize() {
		return false
	}
	if !sameExecutionCell(current, candidate) {
		return false
	}
	if candidate.Attempt > 0 && current.Attempt > 0 && candidate.Attempt >= current.Attempt {
		return false
	}
	return true
}

func sameExecutionCell(left, right *execution.Execution) bool {
	return equalInt64Ptr(left.Generation, right.Generation) &&
		strings.TrimSpace(derefStringPtr(left.NodeID)) == strings.TrimSpace(derefStringPtr(right.NodeID)) &&
		equalInt64Ptr(left.ItemIndex, right.ItemIndex)
}

func executionAttemptSummary(exec *execution.Execution) contract.ExecutionAttemptSummaryPayload {
	return contract.ExecutionAttemptSummaryPayload{
		ID:            strings.TrimSpace(exec.ID),
		Kind:          exec.Kind.Normalize(),
		Status:        exec.Status.Normalize(),
		Attempt:       exec.Attempt,
		RecoveryCount: exec.RecoveryCount,
		MaxAttempts:   exec.MaxAttempts,
		SessionID:     strings.TrimSpace(exec.SessionID),
		WorktreeID:    strings.TrimSpace(exec.WorktreeID),
		QueuedAt:      exec.QueuedAt.UTC(),
		StartedAt:     optionalTimePtr(exec.StartedAt),
		EndedAt:       optionalTimePtr(exec.EndedAt),
		Error:         safeExecutionContextText(exec.Error, maxExecutionContextTextBytes),
	}
}

func cloneInt64Ptr(value *int64) *int64 {
	if value == nil {
		return nil
	}
	return new(*value)
}

func equalInt64Ptr(left, right *int64) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func derefStringPtr(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
