package globaldb

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// InstanceCatalog reads the authorized IDs in one query. Only the final page needs exact counts.
func (r *InstanceRepo) InstanceCatalog(
	ctx context.Context,
	ids []string,
	details bool,
) ([]store.SessionInstanceProjection, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if err := r.checkReady(ctx, "read instance catalog"); err != nil {
		return nil, err
	}
	raw, err := subagentIDsJSON(ids)
	if err != nil {
		return nil, err
	}
	limit := int64(1)
	if details {
		limit = -1
	}
	now := r.now()
	rows, err := r.readQueries.ReadInstanceCatalog(ctx, sqlcgen.ReadInstanceCatalogParams{
		InstanceIds: raw, SignalLimit: limit, PaceTime: now.UnixMicro(),
		Now: sql.NullString{String: store.FormatTimestamp(now), Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("store: read instance catalog: %w", err)
	}
	result := make([]store.SessionInstanceProjection, 0, len(rows))
	for _, row := range rows {
		report, err := store.ParseNullableTimestamp(row.ReportAt)
		if err != nil {
			return nil, err
		}
		item := store.SessionInstanceProjection{MainID: row.MainID, Signal: store.SessionInstanceSignal{
			InstanceID:      row.ID,
			ProfileID:       row.ProfileID,
			WorkspaceID:     row.WorkspaceID,
			AgentName:       row.AgentName,
			Column:          instanceCatalogColumn(row),
			ReportAt:        report,
			InteractionKind: row.InteractionKind,
			Acknowledgeable: row.InteractionKind != "" || row.Failures > 0,
		}}
		if details {
			item.Summary, err = instanceCatalogSummary(row)
			if err != nil {
				return nil, err
			}
		}
		result = append(result, item)
	}
	return result, nil
}

// AttentionDismissible reports whether MarkSeen clears a current Needs you cause.
func (r *InstanceRepo) AttentionDismissible(ctx context.Context, instanceID string) (bool, error) {
	rows, err := r.InstanceCatalog(ctx, []string{instanceID}, false)
	if err != nil || len(rows) == 0 || rows[0].Signal.Column != store.SessionBoardNeedsYou ||
		!rows[0].Signal.Acknowledgeable {
		return false, err
	}
	live, err := r.HasLiveInteractions(ctx, instanceID)
	return err == nil && !live, err
}

func instanceCatalogColumn(row sqlcgen.ReadInstanceCatalogRow) string {
	if row.State == "archived" {
		return store.SessionBoardDone
	}
	if row.InteractionKind != "" || (row.PendingUnseen != 0 && (row.Proposals > 0 || row.Reviews > 0)) ||
		row.Failures > 0 {
		return store.SessionBoardNeedsYou
	}
	if row.State == "paused" && row.PauseUnseen != 0 {
		switch row.PauseReason {
		case dailyBudgetPauseReason,
			dailyBudgetRecoveryPauseReason,
			instancePauseFatigue,
			"unattended",
			"definition_missing",
			"definition_not_always_on":
			return store.SessionBoardNeedsYou
		}
	}
	if row.Checking != 0 {
		return store.SessionBoardWorking
	}
	if row.State == globalDBSessionStateActive && (row.ChecksEnabled != 0 || row.Schedules > 0) {
		return store.SessionBoardWaiting
	}
	return store.SessionBoardDone
}

func instanceCatalogSummary(row sqlcgen.ReadInstanceCatalogRow) (store.SessionInstanceSummary, error) {
	next, err := store.ParseNullableTimestamp(row.NextWake)
	if err != nil {
		return store.SessionInstanceSummary{}, err
	}
	last, err := store.ParseNullableTimestamp(row.LastCheck)
	if err != nil {
		return store.SessionInstanceSummary{}, err
	}
	return store.SessionInstanceSummary{
		MovedToComputerID:        row.MovedToComputerID,
		MovedToComputerName:      row.MovedToComputerName,
		InstanceID:               row.ID,
		State:                    row.State,
		PauseReason:              row.PauseReason,
		ChecksEnabled:            row.ChecksEnabled != 0,
		NextWakeAt:               next,
		ActiveSchedulesCount:     row.Schedules,
		PendingProposalsCount:    row.Proposals,
		PendingSkillReviewsCount: row.Reviews,
		UnreadFailuresCount:      row.Failures,
		LastCheckAt:              last,
		LastCheckStatus:          row.LastStatus,
		DailyBudgetExceeded: row.State == "paused" &&
			(row.PauseReason == dailyBudgetPauseReason || row.PauseReason == dailyBudgetRecoveryPauseReason),
	}, nil
}
