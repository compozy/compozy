package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type InstanceReportRepo struct {
	*repoBase
	sessions *SessionRepo
}

var _ agentinstance.ReportStore = (*InstanceReportRepo)(nil)

func (g *GlobalDB) InstanceReports() *InstanceReportRepo {
	return &InstanceReportRepo{sessions: g.SessionRepo, repoBase: newRepoBase(g.db, g.readDB, g.now, &g.closed)}
}

func (r *InstanceReportRepo) AppendReport(
	ctx context.Context,
	instanceID string,
	input agentinstance.ReportInput,
) (agentinstance.Report, error) {
	if err := r.checkReady(ctx, "append instance report"); err != nil {
		return agentinstance.Report{}, err
	}
	if err := input.Validate(); err != nil {
		return agentinstance.Report{}, err
	}
	payload, err := preparePickReport(input.Payload)
	if err != nil {
		return agentinstance.Report{}, err
	}
	input.Payload = payload
	id, err := store.NewID("arpt")
	if err != nil {
		return agentinstance.Report{}, err
	}
	at := r.now()
	n := noticeRequest{}
	if input.Kind == agentinstance.ReportKindProposal {
		loc, err := r.sessions.noticeLocation(ctx, instanceID)
		if err != nil {
			return agentinstance.Report{}, err
		}
		n.day, n.zone = at.In(loc).Format(time.DateOnly), loc.String()
	}
	err = r.executeWriteQuery(
		ctx,
		"globaldb.InsertAgentInstanceReport",
		func(ctx context.Context, queries *sqlcgen.Queries) error {
			request := n
			request.limit = r.sessions.noticeLimit()
			return insertReportWithNotice(ctx, queries,
				sqlcgen.InsertAgentInstanceReportParams{
					ID:          id,
					InstanceID:  instanceID,
					SourceKey:   input.SourceKey,
					Kind:        input.Kind,
					Payload:     string(input.Payload),
					Fingerprint: input.Fingerprint,
					CreatedAt:   store.FormatTimestamp(at),
				}, &request,
			)
		},
	)
	if err != nil {
		return agentinstance.Report{}, fmt.Errorf("append instance report: %w", err)
	}
	row, err := r.readQueries.GetAgentInstanceReportBySource(
		ctx,
		sqlcgen.GetAgentInstanceReportBySourceParams{SourceKey: input.SourceKey, InstanceID: instanceID},
	)
	if err != nil {
		return agentinstance.Report{}, fmt.Errorf("read appended instance report: %w", err)
	}
	return instanceReport(row)
}

func (r *InstanceReportRepo) ListReports(
	ctx context.Context,
	q agentinstance.ReportQuery,
) ([]agentinstance.Report, error) {
	if err := r.checkReady(ctx, "list instance reports"); err != nil {
		return nil, err
	}
	if q.InstanceID == "" || q.Limit < 1 || q.Limit > 100 {
		return nil, errors.New("instance report query requires instance and limit from 1 to 100")
	}
	after := ""
	if !q.AfterCreatedAt.IsZero() {
		after = store.FormatTimestamp(q.AfterCreatedAt)
	}
	rows, err := r.readQueries.ListAgentInstanceReports(
		ctx,
		sqlcgen.ListAgentInstanceReportsParams{
			InstanceID:     q.InstanceID,
			ReportState:    q.State,
			AfterCreatedAt: after,
			AfterID:        q.AfterID,
			PageLimit:      int64(q.Limit),
		},
	)
	if err != nil {
		return nil, err
	}
	return r.projectReportToolCalls(ctx, rows)
}

func (r *InstanceReportRepo) RecentReports(
	ctx context.Context,
	instanceID string,
	limit int,
) ([]agentinstance.Report, error) {
	if err := r.checkReady(ctx, "recent instance reports"); err != nil {
		return nil, err
	}
	if instanceID == "" || limit < 1 || limit > 100 {
		return nil, errors.New("recent reports require instance and limit from 1 to 100")
	}
	rows, err := r.readQueries.ListRecentAgentInstanceReports(ctx, sqlcgen.ListRecentAgentInstanceReportsParams{
		InstanceID: instanceID, PageLimit: int64(limit),
	})
	if err != nil {
		return nil, err
	}
	return instanceReports(rows)
}

func instanceReports(rows []sqlcgen.AgentInstanceReport) ([]agentinstance.Report, error) {
	result := make([]agentinstance.Report, 0, len(rows))
	for _, row := range rows {
		report, err := instanceReport(row)
		if err != nil {
			return nil, err
		}
		result = append(result, report)
	}
	return result, nil
}

func (r *InstanceReportRepo) UnpublishedReports(
	ctx context.Context,
	after string,
	limit int,
) ([]agentinstance.ReportPublication, error) {
	if err := r.checkReady(ctx, "list unpublished instance reports"); err != nil {
		return nil, err
	}
	if limit < 1 {
		return nil, errors.New("publication limit must be positive")
	}
	rows, err := r.readQueries.ListUnpublishedAgentInstanceReports(
		ctx,
		sqlcgen.ListUnpublishedAgentInstanceReportsParams{AfterID: after, PageLimit: int64(limit)},
	)
	if err != nil {
		return nil, err
	}
	result := make([]agentinstance.ReportPublication, 0, len(rows))
	for _, row := range rows {
		report, err := instanceReport(
			sqlcgen.AgentInstanceReport{
				PicksTracked:      row.PicksTracked,
				ID:                row.ID,
				InstanceID:        row.InstanceID,
				SourceKey:         row.SourceKey,
				Kind:              row.Kind,
				Payload:           row.Payload,
				Fingerprint:       row.Fingerprint,
				State:             row.State,
				PromptAdmissionID: row.PromptAdmissionID,
				EventSessionID:    row.EventSessionID,
				EventSeq:          row.EventSeq,
				CreatedAt:         row.CreatedAt,
				DeliveredAt:       row.DeliveredAt,
			},
		)
		if err != nil {
			return nil, err
		}
		report.NoticeDecision = row.NoticeDecision
		if occurrence, ok := strings.CutPrefix(report.SourceKey, "occ:"); ok {
			summary, err := r.readQueries.CheckInToolCallSummary(ctx, occurrence)
			if err != nil {
				return nil, err
			}
			report.ToolCalls = agentinstance.CheckInToolSummary{
				Total:       summary.Total,
				WritesDone:  summary.WritesDone,
				WritesMaybe: summary.WritesMaybe,
				Denied:      summary.Denied, Errors: summary.Errors,
			}
		}
		result = append(
			result,
			agentinstance.ReportPublication{Report: report, MainSessionID: row.MainSessionID.String},
		)
	}
	return result, nil
}

func (r *InstanceReportRepo) MarkReportPublished(ctx context.Context, id, sessionID string, seq int64) error {
	if err := r.checkReady(ctx, "mark instance report published"); err != nil {
		return err
	}
	if sessionID == "" || seq <= 0 {
		return errors.New("report publication requires session and positive event sequence")
	}
	return r.executeWriteQuery(
		ctx,
		"globaldb.MarkAgentInstanceReportPublished",
		func(ctx context.Context, queries *sqlcgen.Queries) error {
			return queries.MarkAgentInstanceReportPublished(
				ctx,
				sqlcgen.MarkAgentInstanceReportPublishedParams{ID: id, SessionID: sessionID, EventSeq: seq},
			)
		},
	)
}

func instanceReport(row sqlcgen.AgentInstanceReport) (agentinstance.Report, error) {
	created, err := store.ParseTimestamp(row.CreatedAt)
	if err != nil {
		return agentinstance.Report{}, err
	}
	var delivered *time.Time
	if row.DeliveredAt.Valid {
		value, err := store.ParseTimestamp(row.DeliveredAt.String)
		if err != nil {
			return agentinstance.Report{}, err
		}
		delivered = &value
	}
	return agentinstance.Report{
		PicksTracked:      row.PicksTracked == 1,
		ID:                row.ID,
		InstanceID:        row.InstanceID,
		SourceKey:         row.SourceKey,
		Kind:              row.Kind,
		Payload:           []byte(row.Payload),
		Fingerprint:       row.Fingerprint,
		State:             row.State,
		PromptAdmissionID: row.PromptAdmissionID,
		EventSessionID:    row.EventSessionID,
		EventSeq:          row.EventSeq,
		CreatedAt:         created,
		DeliveredAt:       delivered,
	}, nil
}

func (r *InstanceReportRepo) SweepTerminalReports(
	ctx context.Context,
	now time.Time,
	retention time.Duration,
	limit int,
) (int64, error) {
	if err := r.checkReady(ctx, "sweep terminal instance reports"); err != nil {
		return 0, err
	}
	if now.IsZero() || limit <= 0 {
		return 0, errors.New("report retention requires time and positive batch limit")
	}
	retention = max(retention, 48*time.Hour)
	return executeWriteQueryResult(
		ctx,
		r.repoBase,
		"globaldb.SweepTerminalInstanceReports",
		func(ctx context.Context, queries *sqlcgen.Queries) (int64, error) {
			local := now.In(time.Local)
			first := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, time.Local)
			if err := queries.PruneMonthlyBudgetHistory(
				ctx,
				agentinstance.BudgetMonth(first.AddDate(0, -12, 0)),
			); err != nil {
				return 0, err
			}
			if err := queries.PruneSuspiciousContent(ctx, now.Add(-30*24*time.Hour).UnixMicro()); err != nil {
				return 0, err
			}
			if err := queries.PruneActionDecisions(ctx, now.Add(-decisionRetention).UnixMicro()); err != nil {
				return 0, err
			}
			if err := sweepAutonomyHistory(ctx, queries, now); err != nil {
				return 0, err
			}
			return queries.SweepTerminalInstanceReports(
				ctx,
				sqlcgen.SweepTerminalInstanceReportsParams{
					DismissalCutoff: store.FormatTimestamp(now.Add(-agentinstance.ProposalDismissalWindow)),
					Now:             sql.NullString{String: store.FormatTimestamp(now), Valid: true},
					Cutoff:          sql.NullString{String: store.FormatTimestamp(now.Add(-retention)), Valid: true},
					BatchLimit:      int64(limit),
				},
			)
		},
	)
}

// Closed history must also expire for agents with paused or disabled checks.
// Extraction keys are durable deduplication records for the lifetime of the instance.
func sweepAutonomyHistory(ctx context.Context, q *sqlcgen.Queries, now time.Time) error {
	if err := q.PruneNoticePushes(ctx, sqlcgen.PruneNoticePushesParams{
		ProfileID: store.DefaultProfileID, Cutoff: now.AddDate(0, 0, -30).UnixMicro(),
	}); err != nil {
		return err
	}
	if err := q.PruneAgentNotices(ctx, now.AddDate(0, 0, -90).UnixMicro()); err != nil {
		return err
	}
	if err := q.PruneDayCards(
		ctx,
		now.In(time.Local).AddDate(0, 0, 1-agentinstance.MaxDayCardLimit).Format(time.DateOnly),
	); err != nil {
		return err
	}
	cutoff := now.Add(-30 * 24 * time.Hour).UnixMicro()
	if err := q.PruneExternalOperations(ctx, cutoff); err != nil {
		return err
	}
	if err := q.SweepProposalOutcomes(ctx, cutoff); err != nil {
		return err
	}
	if err := q.ExpireDeliveryChecks(ctx, now.AddDate(0, 0, -30).UnixMilli()); err != nil {
		return err
	}
	closed := now.AddDate(0, 0, -90)
	return q.SweepClosedFollowUps(ctx, followTime(&closed))
}

func (r *SessionRepo) ReportContextExhaustion(ctx context.Context, sessionID, turnID string) error {
	if err := r.checkReady(ctx, "report exhausted context"); err != nil {
		return err
	}
	id, err := r.readQueries.GetOriginatingInstanceID(ctx, sessionID)
	if err != nil {
		return err
	}
	if id == "" {
		return nil
	}
	instance, err := r.readQueries.GetAgentInstance(ctx, id)
	if err != nil {
		return err
	}
	if instance.ArchivedAt.Valid {
		return nil
	}

	reportID, err := store.NewID("arpt")
	if err != nil {
		return err
	}
	return store.ExecuteWriteOperation(
		ctx,
		r.db,
		"report exhausted context",
		func(ctx context.Context, tx *store.WriteTx) error {
			q := sqlcgen.New(tx)
			if err := insertReportWithNotice(ctx, q, sqlcgen.InsertAgentInstanceReportParams{
				ID:         reportID,
				InstanceID: id,
				SourceKey:  "turn:" + turnID,
				Kind:       instanceReportKindFailure,
				Payload:    `{"reason":"context_exhausted","detail":"The provider refused the prompt because its context limit was reached."}`,
				CreatedAt:  store.FormatTimestamp(r.now()),
			}, &noticeRequest{}); err != nil {
				return err
			}
			return q.MarkInstanceRotationDue(
				ctx,
				sqlcgen.MarkInstanceRotationDueParams{InstanceID: id, SessionID: sessionID},
			)
		},
	)
}
