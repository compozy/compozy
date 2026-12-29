package globaldb

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (r *InstanceRepo) Metrics(ctx context.Context, profileID, workspaceID string) (agentinstance.Metrics, error) {
	result := agentinstance.Metrics{PauseCounts: map[string]int64{}}
	if err := r.checkReady(ctx, "read instance metrics"); err != nil {
		return result, err
	}
	counts, err := r.readQueries.CountScopedOperations(
		ctx,
		sqlcgen.CountScopedOperationsParams{ProfileID: profileID, WorkspaceID: workspaceID},
	)
	if err != nil {
		return result, err
	}
	result.Operations = map[string]int64{}
	for _, row := range counts {
		result.Operations[row.State] = row.Count
	}
	holds, err := r.readQueries.CountScopedHeldActions(ctx, sqlcgen.CountScopedHeldActionsParams{
		ProfileID: profileID, WorkspaceID: workspaceID,
	})
	if err != nil {
		return result, err
	}
	result.HeldActions = make(map[string]int64, len(holds))
	for _, hold := range holds {
		state := hold.ExecutionState
		if state == "" {
			state = hold.ApprovalStatus
		}
		result.HeldActions[state] += hold.Count
		if state == globalDBStatusPending {
			result.HeldActionAgeSeconds = max(0, r.now().Sub(time.UnixMilli(hold.FirstAt)).Seconds())
		}
	}
	rows, err := r.readQueries.CountInstancePausesByReason(ctx, sqlcgen.CountInstancePausesByReasonParams{
		ProfileID: profileID, WorkspaceID: workspaceID,
	})
	if err != nil {
		return result, err
	}
	for _, row := range rows {
		result.PauseCounts[row.PauseReason] = row.Count
	}
	result.HeldInputCount, err = r.readQueries.CountHeldInstanceInputs(
		ctx,
		sqlcgen.CountHeldInstanceInputsParams{
			ProfileID: profileID, WorkspaceID: workspaceID,
		},
	)
	if err != nil {
		return result, err
	}
	if err := r.collectActionMetrics(ctx, profileID, workspaceID, &result); err != nil {
		return result, err
	}
	if err := r.collectProposalMetrics(ctx, profileID, workspaceID, &result); err != nil {
		return result, err
	}
	if err := r.collectReadMetrics(ctx, profileID, workspaceID, &result); err != nil {
		return result, err
	}
	followUpCounts, err := r.readQueries.CountFollowUps(
		ctx,
		sqlcgen.CountFollowUpsParams{ProfileID: profileID, WorkspaceID: workspaceID},
	)
	if err != nil {
		return result, err
	}
	result.FollowUps = map[string]int64{}
	for _, count := range followUpCounts {
		result.FollowUps[count.State] = count.Count
	}
	return result, nil
}

func (r *InstanceRepo) collectActionMetrics(
	ctx context.Context, profileID, workspaceID string, result *agentinstance.Metrics,
) error {
	decisions, err := r.readQueries.CountScopedActionDecisions(ctx, sqlcgen.CountScopedActionDecisionsParams{
		ProfileID: profileID, WorkspaceID: workspaceID,
	})
	if err != nil {
		return err
	}
	result.ActionDecisions = map[string]map[string]int64{}
	for _, row := range decisions {
		if result.ActionDecisions[row.Verdict] == nil {
			result.ActionDecisions[row.Verdict] = map[string]int64{}
		}
		result.ActionDecisions[row.Verdict][row.DecidedBy] = row.Count
	}
	result.CheckInToolCalls = map[string]map[string]int64{}
	calls, err := r.readQueries.CountScopedCheckInCalls(
		ctx,
		sqlcgen.CountScopedCheckInCallsParams{ProfileID: profileID, WorkspaceID: workspaceID},
	)
	if err != nil {
		return err
	}
	for _, row := range calls {
		if result.CheckInToolCalls[row.Access] == nil {
			result.CheckInToolCalls[row.Access] = map[string]int64{}
		}
		result.CheckInToolCalls[row.Access][row.Decision] = row.Count
	}
	return nil
}

func (r *InstanceRepo) collectProposalMetrics(
	ctx context.Context, profileID, workspaceID string, result *agentinstance.Metrics,
) error {
	result.Picks = map[string]int64{}
	picks, err := r.readQueries.CountScopedInstancePicks(
		ctx,
		sqlcgen.CountScopedInstancePicksParams{ProfileID: profileID, WorkspaceID: workspaceID},
	)
	if err != nil {
		return err
	}
	for _, row := range picks {
		result.Picks[row.Actor] = row.Count
	}
	dispositions, err := r.readQueries.CountScopedProposalDispositions(
		ctx,
		sqlcgen.CountScopedProposalDispositionsParams{ProfileID: profileID, WorkspaceID: workspaceID},
	)
	if err != nil {
		return err
	}
	result.Dispositions = map[string]int64{}
	for _, row := range dispositions {
		result.Dispositions[row.State] = row.Count
	}
	return nil
}

func (r *InstanceRepo) collectReadMetrics(
	ctx context.Context, profileID, workspaceID string, result *agentinstance.Metrics,
) error {
	previews, err := r.readQueries.CountScopedReadPreviews(ctx, sqlcgen.CountScopedReadPreviewsParams{
		ProfileID: profileID, WorkspaceID: workspaceID,
	})
	if err != nil {
		return err
	}
	result.ReadPreviews = map[string]int64{}
	for _, row := range previews {
		result.ReadPreviews[row.ReadStatus] = row.Count
	}
	incomplete, err := r.readQueries.CountScopedIncompleteReads(ctx, sqlcgen.CountScopedIncompleteReadsParams{
		ProfileID: profileID, WorkspaceID: workspaceID,
	})
	if err != nil {
		return err
	}
	result.RepeatStops, err = r.readQueries.CountScopedRepeatStops(ctx, sqlcgen.CountScopedRepeatStopsParams{
		ProfileID: profileID, WorkspaceID: workspaceID,
	})
	if err != nil {
		return err
	}
	result.IncompleteReads = incomplete + result.ReadPreviews[heartbeat.ReasonIncompleteRead]
	return nil
}
