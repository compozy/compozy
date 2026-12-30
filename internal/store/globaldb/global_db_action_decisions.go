package globaldb

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"math"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/tools"
)

var _ agentinstance.DecisionStore = (*InstanceRepo)(nil)

const decisionRetention = 30 * 24 * time.Hour

// The summary retains the stable subject separately from the display text.
type decisionSummary struct {
	Subject string `json:"subject,omitempty"`
	Text    string `json:"text"`
}

func (r *InstanceRepo) RecordActionDecision(
	ctx context.Context,
	d agentinstance.ActionDecision,
) (agentinstance.ActionDecision, error) {
	if err := r.checkReady(ctx, "record action decision"); err != nil {
		return d, err
	}
	d.CreatedAt = r.now().UTC().Truncate(time.Microsecond)
	err := r.executeWriteQuery(ctx, "record action decision", func(ctx context.Context, q *sqlcgen.Queries) error {
		return insertActionDecision(ctx, q, &d)
	})
	return d, err
}

func insertActionDecision(ctx context.Context, q *sqlcgen.Queries, d *agentinstance.ActionDecision) error {
	summary, err := json.Marshal(decisionSummary{Subject: d.Subject, Text: d.Summary})
	if err != nil {
		return err
	}
	d.ID, err = store.NewID("adec")
	if err != nil {
		return err
	}
	return q.InsertActionDecision(ctx, sqlcgen.InsertActionDecisionParams{
		ID: d.ID, InstanceID: d.InstanceID, SessionID: d.SessionID, ToolID: d.ToolID, InputDigest: d.InputDigest,
		Verdict: d.Verdict, DecidedBy: d.DecidedBy, Risk: d.Risk, Reason: d.Reason, Model: d.Model,
		Summary: string(summary), CreatedAt: d.CreatedAt.UnixMicro(),
	})
}

// Commit the answer with the pending row. A failed insert must not release the call.
func recordHeldAnswer(ctx context.Context, q *sqlcgen.Queries, row *sqlcgen.ToolApprovalPending) error {
	if !tools.ApprovalOrigin(row.Origin).Held() {
		return nil
	}
	var verdict, reason string
	switch tools.ApprovalOutcome(row.ApprovalStatus) {
	case tools.ApprovalApproved:
		verdict, reason = "run", "approved"
	case tools.ApprovalDenied:
		verdict, reason = "refuse", globalDBOutcomeRejected
	default:
		return nil
	}
	actor := "person"
	if strings.HasPrefix(row.DecidedBy, "session:") {
		actor = "policy"
	}
	var target struct {
		Subject string `json:"subject"`
	}
	if err := json.Unmarshal([]byte(row.TargetJson), &target); err != nil {
		return err
	}
	toolID := redact.String(cmp.Or(row.ToolID.String, row.ExecutorKey))
	subject := redact.String(target.Subject)
	return insertActionDecision(ctx, q, &agentinstance.ActionDecision{
		InstanceID: row.InstanceID.String, SessionID: row.SessionID.String, ToolID: toolID, Subject: subject,
		InputDigest: row.InputDigest, Verdict: verdict, DecidedBy: actor, Reason: actor + "_" + reason,
		Summary: cmp.Or(subject, toolID), CreatedAt: time.UnixMilli(row.ResolvedAt.Int64).UTC(),
	})
}

type decisionCursor struct {
	WithoutQuestion bool `json:",omitempty"`
	Instance        string
	Since           int64
	Before          int64
	ID              string
}

func (r *InstanceRepo) ActionDecisions(
	ctx context.Context,
	query agentinstance.DecisionQuery,
) ([]agentinstance.ActionDecision, string, error) {
	if err := r.checkReady(ctx, "read action decisions"); err != nil {
		return nil, "", err
	}
	if query.InstanceID == "" || query.Limit < 1 || query.Limit > 100 {
		return nil, "", agentinstance.ErrDecisionQuery
	}
	cursor := decisionCursor{
		WithoutQuestion: query.WithoutQuestion,
		Instance:        query.InstanceID,
		Since:           query.Since.UnixMicro(),
		Before:          math.MaxInt64,
	}
	if query.Cursor != "" {
		cursor = decisionCursor{}
		data, err := base64.RawURLEncoding.DecodeString(query.Cursor)
		if err != nil || json.Unmarshal(data, &cursor) != nil || cursor.Instance != query.InstanceID ||
			cursor.WithoutQuestion != query.WithoutQuestion || cursor.Since != query.Since.UnixMicro() ||
			cursor.ID == "" || cursor.Before <= 0 {
			return nil, "", agentinstance.ErrDecisionQuery
		}
	}
	var withoutQuestion int64
	if query.WithoutQuestion {
		withoutQuestion = 1
	}
	rows, err := r.readQueries.ListActionDecisions(ctx, sqlcgen.ListActionDecisionsParams{
		WithoutQuestion: withoutQuestion,
		InstanceID:      query.InstanceID, SinceTime: max(cursor.Since, r.now().Add(-decisionRetention).UnixMicro()),
		BeforeTime: cursor.Before, BeforeID: cursor.ID, PageLimit: int64(query.Limit + 1),
	})
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(rows) > query.Limit {
		rows = rows[:query.Limit]
		last := rows[len(rows)-1]
		cursor.Before, cursor.ID = last.CreatedAt, last.ID
		raw, err := json.Marshal(cursor)
		if err != nil {
			return nil, "", err
		}
		next = base64.RawURLEncoding.EncodeToString(raw)
	}
	out := make([]agentinstance.ActionDecision, 0, len(rows))
	for _, row := range rows {
		var summary decisionSummary
		if err := json.Unmarshal([]byte(row.Summary), &summary); err != nil {
			return nil, "", err
		}
		out = append(out, agentinstance.ActionDecision{
			ID: row.ID, SessionID: row.SessionID, InstanceID: row.InstanceID, ToolID: row.ToolID,
			Subject: summary.Subject, Summary: summary.Text, Verdict: row.Verdict, DecidedBy: row.DecidedBy,
			Risk: row.Risk, Reason: row.Reason, Model: row.Model, CreatedAt: time.UnixMicro(row.CreatedAt).UTC(),
		})
	}
	return out, next, nil
}

func (r *InstanceRepo) AlwaysAsk(ctx context.Context, id, subject string) (bool, error) {
	if err := r.checkReady(ctx, "read always ask rule"); err != nil {
		return false, err
	}
	count, err := r.readQueries.HasAlwaysAskSubject(
		ctx,
		sqlcgen.HasAlwaysAskSubjectParams{InstanceID: id, Subject: subject},
	)
	return count != 0, err
}

func (r *InstanceRepo) AlwaysAskSubjects(ctx context.Context, id string) ([]string, error) {
	if err := r.checkReady(ctx, "list always ask rules"); err != nil {
		return nil, err
	}
	return r.readQueries.ListAlwaysAskSubjects(ctx, id)
}

func (r *InstanceRepo) SetAlwaysAsk(ctx context.Context, id, subject string, enabled bool) error {
	if err := r.checkReady(ctx, "change always ask rule"); err != nil {
		return err
	}
	return r.executeWriteQuery(ctx, "change always ask rule", func(ctx context.Context, q *sqlcgen.Queries) error {
		if !enabled {
			return q.DeleteAlwaysAskSubject(ctx, sqlcgen.DeleteAlwaysAskSubjectParams{InstanceID: id, Subject: subject})
		}
		return q.AddAlwaysAskSubject(
			ctx,
			sqlcgen.AddAlwaysAskSubjectParams{InstanceID: id, Subject: subject, CreatedAt: r.now().UnixMicro()},
		)
	})
}
