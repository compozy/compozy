package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var _ heartbeat.CheckPreviewStore = (*InstanceRepo)(nil)

func (r *InstanceRepo) BoundRequiredReads(
	ctx context.Context,
	id, occurrence string,
) ([]heartbeat.RequiredReadSpec, error) {
	raw, err := r.mcpProjectionQueries(ctx).
		GetBoundRequiredReads(ctx, sqlcgen.GetBoundRequiredReadsParams{InstanceID: id, Occurrence: occurrence})
	if err != nil {
		return nil, err
	}
	var rules []heartbeat.RequiredReadSpec
	if err := json.Unmarshal([]byte(raw), &rules); err != nil {
		return nil, err
	}
	return rules, nil
}

func previewGate(ctx context.Context, q *sqlcgen.Queries, id string, operator bool, limit int) (string, error) {
	gate, err := q.CheckPreviewGate(
		ctx,
		sqlcgen.CheckPreviewGateParams{InstanceID: id, Operator: boolInt64(operator), MaxConcurrent: int64(limit)},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return "", agentinstance.ErrNotFound
	}
	return gate, err
}

func (r *InstanceRepo) CheckPreviewGate(ctx context.Context, id string, operator bool, limit int) (string, error) {
	return previewGate(ctx, r.readQueries, id, operator, limit)
}

func (r *InstanceRepo) AdmitCheckPreview(
	ctx context.Context,
	p heartbeat.CheckPreviewRecord,
	limit int,
) (string, error) {
	reads, err := json.Marshal(p.RequiredReads)
	if err != nil {
		return "", err
	}
	var gate string
	err = r.executeWriteQuery(ctx, "admit check preview", func(ctx context.Context, q *sqlcgen.Queries) error {
		// Recheck the budget and both slot owners under the same write lock as the insert.
		var gateErr error
		gate, gateErr = previewGate(ctx, q, p.InstanceID, p.CallerIsOp, limit)
		if gateErr != nil || gate != "" {
			return gateErr
		}
		return q.InsertCheckPreview(
			ctx,
			sqlcgen.InsertCheckPreviewParams{
				InstanceID:    p.InstanceID,
				OccurrenceID:  p.OccurrenceID,
				RequiredReads: string(reads),
				CreatedAt:     store.FormatTimestamp(p.CreatedAt),
				ExpiresAt:     store.FormatTimestamp(p.ExpiresAt),
			},
		)
	})
	return gate, err
}

func (r *InstanceRepo) BindCheckPreviewSession(ctx context.Context, id, occurrence, sessionID string) (bool, error) {
	if sessionID == "" {
		return false, errors.New("heartbeat: a preview requires a session")
	}
	count, err := executeWriteQueryResult(
		ctx,
		r.repoBase,
		"bind preview session",
		func(ctx context.Context, q *sqlcgen.Queries) (int64, error) {
			return q.BindCheckPreviewSession(
				ctx,
				sqlcgen.BindCheckPreviewSessionParams{InstanceID: id, OccurrenceID: occurrence, SessionID: sessionID},
			)
		},
	)
	return count == 1, err
}

func (r *InstanceRepo) CompleteCheckPreview(ctx context.Context, req *heartbeat.FinishRequest) error {
	missing, evidence, err := encodeReadAudit(req.ReadAudit)
	if err != nil {
		return err
	}
	params := sqlcgen.CompleteCheckPreviewParams{
		InstanceID:       req.InstanceID,
		OccurrenceID:     req.OccurrenceID,
		Result:           req.Result,
		Reason:           req.Reason,
		ReadStatus:       req.ReadStatus,
		UnsatisfiedReads: missing,
		ReadEvidence:     evidence,
		PreviewProposals: "[]",
	}
	if req.Report != nil && req.Result != string(heartbeat.WakeResultFailed) {
		var draft struct {
			Proposals []agentinstance.PreviewProposal `json:"proposals"`
			Summary   *agentinstance.CheckSummary     `json:"summary"`
		}
		if err := json.Unmarshal(req.Report.Payload, &draft); err != nil {
			return err
		}
		params.Result = req.Report.Kind
		proposals, err := json.Marshal(draft.Proposals)
		if err != nil {
			return err
		}
		params.PreviewProposals = string(proposals)
		if draft.Summary != nil {
			summary, err := json.Marshal(draft.Summary)
			if err != nil {
				return err
			}
			params.PreviewSummary = sourceText(string(summary))
		}
	}
	return r.executeWriteQuery(ctx, "finish check preview", func(ctx context.Context, q *sqlcgen.Queries) error {
		if err := q.OrphanCheckInToolCalls(ctx, sqlcgen.OrphanCheckInToolCallsParams{
			OccurrenceID: req.OccurrenceID, UpdatedAt: store.FormatTimestamp(req.Now),
		}); err != nil {
			return err
		}
		return q.CompleteCheckPreview(ctx, params)
	})
}

func (r *InstanceRepo) ListRunningCheckPreviews(ctx context.Context) ([]heartbeat.CheckPreviewRecord, error) {
	rows, err := r.readQueries.ListRunningCheckPreviews(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]heartbeat.CheckPreviewRecord, 0, len(rows))
	for _, row := range rows {
		out = append(
			out,
			heartbeat.CheckPreviewRecord{
				InstanceID:      row.InstanceID,
				OccurrenceID:    row.OccurrenceID,
				TriageSessionID: row.TriageSessionID,
			},
		)
	}
	return out, nil
}

func (r *InstanceRepo) SweepExpiredCheckPreviews(ctx context.Context, now time.Time, limit int) error {
	return r.executeWriteQuery(ctx, "expire check previews", func(ctx context.Context, q *sqlcgen.Queries) error {
		return q.SweepExpiredCheckPreviews(
			ctx,
			sqlcgen.SweepExpiredCheckPreviewsParams{Now: store.FormatTimestamp(now), PageLimit: int64(limit)},
		)
	})
}

func (r *InstanceRepo) GetCheckPreview(ctx context.Context, id, occurrence string) (agentinstance.Occurrence, error) {
	row, err := r.readQueries.GetCheckPreview(
		ctx,
		sqlcgen.GetCheckPreviewParams{InstanceID: id, OccurrenceID: occurrence},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return agentinstance.Occurrence{}, agentinstance.ErrNotFound
	}
	if err != nil {
		return agentinstance.Occurrence{}, err
	}
	out := agentinstance.Occurrence{Preview: true, State: row.State, Result: row.Result, Reason: row.Reason}
	out.ReadAudit, err = decodeReadAudit(row.ReadStatus, row.UnsatisfiedReads, row.ReadEvidence)
	if err != nil {
		return agentinstance.Occurrence{}, err
	}
	if err := json.Unmarshal([]byte(row.PreviewProposals), &out.PreviewProposals); err != nil {
		return agentinstance.Occurrence{}, err
	}
	if row.PreviewSummary.Valid {
		if err := json.Unmarshal([]byte(row.PreviewSummary.String), &out.PreviewSummary); err != nil {
			return agentinstance.Occurrence{}, err
		}
	}
	out.ToolCalls, err = r.CheckInToolCalls(ctx, id, occurrence)
	return out, err
}

func encodeReadAudit(a agentinstance.ReadAudit) (string, string, error) {
	missing, err := json.Marshal(a.UnsatisfiedReads)
	if err != nil {
		return "", "", err
	}
	evidence, err := json.Marshal(a.ReadEvidence)
	return string(missing), string(evidence), err
}

func decodeReadAudit(status, missing, evidence string) (agentinstance.ReadAudit, error) {
	a := agentinstance.ReadAudit{ReadStatus: status}
	if err := json.Unmarshal([]byte(missing), &a.UnsatisfiedReads); err != nil {
		return a, err
	}
	err := json.Unmarshal([]byte(evidence), &a.ReadEvidence)
	return a, err
}
