package globaldb

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var _ agentinstance.CheckInReader = (*InstanceRepo)(nil)

func (r *InstanceRepo) ListCheckIns(
	ctx context.Context,
	id, cursor string,
	limit int,
) ([]agentinstance.CheckIn, error) {
	rows, err := r.readQueries.ListInstanceCheckIns(
		ctx,
		sqlcgen.ListInstanceCheckInsParams{InstanceID: id, Cursor: cursor, PageLimit: int64(limit)},
	)
	if err != nil {
		return nil, err
	}
	return r.checkInsFromRows(ctx, id, rows)
}

func (r *InstanceRepo) ListFilteredCheckIns(
	ctx context.Context,
	id, cursor string,
	limit int,
	filter agentinstance.CheckInFilter,
) ([]agentinstance.CheckIn, error) {
	if err := filter.Normalize(); err != nil {
		return nil, err
	}
	filtered, err := r.readQueries.ListFilteredInstanceCheckIns(ctx, sqlcgen.ListFilteredInstanceCheckInsParams{
		InstanceID:   id,
		Cursor:       cursor,
		PageLimit:    int64(limit),
		QuietReason:  filter.QuietReason,
		RawReason:    filter.RawReason,
		Evidence:     filter.Evidence,
		FailedSource: filter.FailedSource,
		Since:        filter.Since,
		Until:        filter.Until,
	})
	if err != nil {
		return nil, err
	}
	rows := make([]sqlcgen.ListInstanceCheckInsRow, 0, len(filtered))
	for _, row := range filtered {
		rows = append(rows, sqlcgen.ListInstanceCheckInsRow(row))
	}
	return r.checkInsFromRows(ctx, id, rows)
}

func (r *InstanceRepo) checkInsFromRows(
	ctx context.Context,
	id string,
	rows []sqlcgen.ListInstanceCheckInsRow,
) ([]agentinstance.CheckIn, error) {
	result := make([]agentinstance.CheckIn, 0, len(rows))
	for _, row := range rows {
		audit, err := decodeReadAudit(row.ReadStatus, row.UnsatisfiedReads, row.ReadEvidence)
		if err != nil {
			return nil, err
		}
		at, err := store.ParseTimestamp(row.CreatedAt)
		if err != nil {
			return nil, err
		}
		calls, err := r.CheckInToolCalls(ctx, id, row.OccurrenceID)
		if err != nil {
			return nil, err
		}
		proposals, err := r.checkInProposals(ctx, id, row.OccurrenceID)
		if err != nil {
			return nil, err
		}
		result = append(
			result,
			agentinstance.CheckIn{
				ReadAudit: audit, ID: row.ID,
				Proposals:    proposals,
				OccurrenceID: row.OccurrenceID,
				ToolsStatus:  row.ToolsStatus,
				ToolCalls:    calls,
				Result:       row.Result,
				Reason:       row.Reason,
				Detail:       row.Detail,
				CreatedAt:    at,
			},
		)
	}
	if err := r.enrichCheckInSources(ctx, id, result); err != nil {
		return nil, err
	}
	return result, nil
}

func (r *InstanceRepo) CountQuietCheckIns(ctx context.Context, id string, after *time.Time) (int64, error) {
	timestamp := ""
	if after != nil {
		timestamp = store.FormatTimestamp(*after)
	}
	return r.readQueries.CountInstanceQuietCheckIns(
		ctx,
		sqlcgen.CountInstanceQuietCheckInsParams{InstanceID: id, AfterTime: timestamp},
	)
}

func (r *InstanceRepo) checkInProposals(
	ctx context.Context,
	instance, occurrence string,
) (agentinstance.CheckInProposalSummary, error) {
	proposals, err := r.readQueries.CountCheckInProposalStates(
		ctx,
		sqlcgen.CountCheckInProposalStatesParams{InstanceID: instance, SourceKey: "occ:" + occurrence},
	)
	if err != nil {
		return agentinstance.CheckInProposalSummary{}, err
	}
	var dispositions []agentinstance.ProposalDisposition
	var worked []agentinstance.CheckInCase
	if proposals.ReportID != "" {
		worked, err = r.checkInCases(ctx, proposals.ReportID)
		if err != nil {
			return agentinstance.CheckInProposalSummary{}, err
		}
		dispositions, err = r.ListProposalDispositions(ctx, proposals.ReportID)
		if err != nil {
			return agentinstance.CheckInProposalSummary{}, err
		}
	}
	return agentinstance.CheckInProposalSummary{
		Cases:        worked,
		Dispositions: dispositions,
		AutoAccepted: proposals.AutoAccepted,
		Waiting:      proposals.Waiting - int64(len(dispositions)),
	}, nil
}

// checkInCases lists the cases that the picked proposals of a report work on.
func (r *InstanceRepo) checkInCases(ctx context.Context, reportID string) ([]agentinstance.CheckInCase, error) {
	rows, err := r.readQueries.ListCheckInCases(ctx, reportID)
	if err != nil {
		return nil, err
	}
	var worked []agentinstance.CheckInCase
	for _, row := range rows {
		worked = append(worked, agentinstance.CheckInCase{
			ID:            row.CaseID,
			AttemptID:     row.AttemptID,
			ProposalIndex: int(row.ProposalIndex),
			ProposalTitle: row.ProposalTitle,
		})
	}
	return worked, nil
}
