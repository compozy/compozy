package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func recordCaseMessage(ctx context.Context, exec globalSQLExecutor, row sqlcgen.SessionPromptAdmission) {
	var origin struct {
		Kind         string `json:"kind"`
		SessionID    string `json:"session_id"`
		SenderTurnID string `json:"sender_turn_id"`
		AgentName    string `json:"agent_name"`
		Title        string `json:"title_at_send"`
	}
	if row.OriginJson.Valid {
		if err := json.Unmarshal([]byte(row.OriginJson.String), &origin); err != nil {
			slog.WarnContext(ctx, "case message origin invalid", "admission_id", row.ID, "error", err)
			return
		}
	}
	if (origin.Kind != "session" && origin.Kind != "operator" && row.HumanIngress == 0) ||
		origin.SessionID == row.SessionID {
		return
	}
	q := sqlcgen.New(exec)
	var callers []sqlcgen.CaseAttempt
	var err error
	if origin.SessionID != "" {
		callers, err = q.ListCaseCallerAttempts(
			ctx,
			sqlcgen.ListCaseCallerAttemptsParams{SessionID: origin.SessionID, TurnID: origin.SenderTurnID},
		)
		if err != nil {
			slog.WarnContext(ctx, "case message lookup failed", "error", err)
			return
		}
	}
	target, err := q.GetCaseSession(ctx, row.SessionID)
	if err != nil {
		slog.WarnContext(ctx, "case message target failed", "error", err)
		return
	}
	activity := caseActivity(target.ActivityJson)
	recipients, err := q.ListCaseCallerAttempts(
		ctx,
		sqlcgen.ListCaseCallerAttemptsParams{SessionID: row.SessionID, TurnID: activity.TurnID},
	)
	if err != nil {
		slog.WarnContext(ctx, "case message recipient failed", "error", err)
		return
	}
	for _, a := range recipients {
		if a.WholeSession != 0 || a.EndedAt == "" {
			callers = append(callers, a)
		}
	}
	at, err := time.Parse(time.RFC3339Nano, row.CreatedAt)
	if err != nil {
		slog.WarnContext(ctx, "case message time invalid", "error", err)
		return
	}
	seen := map[string]bool{}
	for _, caller := range callers {
		if seen[caller.CaseID] {
			continue
		}
		seen[caller.CaseID] = true
		caseID := caller.CaseID
		caseSavepoint(ctx, exec, "message", &caseID, row.ID, at, func() error {
			id := "prompted_" + row.ID + "_" + caseID
			if _, err := q.GetCaseAttempt(ctx, id); err == nil {
				return nil
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			attempts, err := q.ListCaseAttempts(ctx, caseID)
			if err != nil {
				return err
			}
			var prior sql.NullString
			whole := int64(0)
			role := ""
			subagentID := ""
			for _, a := range attempts {
				if a.SessionID != row.SessionID {
					continue
				}
				// The initial child prompt belongs to the delegation, not a second hand-off.
				if a.Kind == "delegated" && a.SubagentID != "" && row.IdempotencyKey == a.SubagentID {
					return nil
				}
				prior = sql.NullString{String: a.ID, Valid: true}
				whole = a.WholeSession
				role = a.Role
				subagentID = a.SubagentID
				if a.EndedAt == "" && a.LastStatus == "stalled" {
					stall, err := q.GetLatestCaseStall(ctx, sql.NullString{String: a.ID, Valid: true})
					if err != nil && !errors.Is(err, sql.ErrNoRows) {
						return err
					}
					if _, err := q.SetCaseAttemptStatus(
						ctx,
						sqlcgen.SetCaseAttemptStatusParams{ID: a.ID, LastStatus: "stalled", EndedAt: stall.At},
					); err != nil {
						return err
					}
				}
			}
			if err := q.InsertCaseAttempt(ctx, sqlcgen.InsertCaseAttemptParams{
				ID:              id,
				CaseID:          caseID,
				Kind:            "prompted",
				CallerAttemptID: sql.NullString{String: caller.ID, Valid: true},
				CallerSessionID: origin.SessionID,
				SessionID:       row.SessionID,
				ProfileID:       target.ProfileID,
				WorkspaceID:     target.WorkspaceID,
				WholeSession:    whole,
				AdmissionID:     row.ID,
				SubagentID:      subagentID,
				AgentName:       target.AgentName,
				Role:            role,
				Title:           target.Name.String,
				PriorAttemptID:  prior,
				LastStatus:      "queued",
				StartedAt:       row.CreatedAt,
			}); err != nil {
				return err
			}
			if err := q.SetCaseAttemptCaller(
				ctx,
				sqlcgen.SetCaseAttemptCallerParams{
					ID:              id,
					CallerTitle:     origin.Title,
					CallerAgentName: origin.AgentName,
				},
			); err != nil {
				return err
			}
			if row.TurnID != "" {
				rule := "message_turn"
				if whole != 0 {
					rule = "created_for_case"
				}
				if err := q.InsertCaseAttemptTurn(
					ctx,
					sqlcgen.InsertCaseAttemptTurnParams{
						SessionID: row.SessionID,
						TurnID:    row.TurnID,
						AttemptID: id,
						Rule:      rule,
						StartedAt: row.CreatedAt,
					},
				); err != nil {
					return err
				}
			}
			links, err := q.ListCaseAttemptSignals(ctx, caseID)
			if err != nil {
				return err
			}
			for _, link := range links {
				if link.AttemptID != caller.ID {
					continue
				}
				if err := q.InsertCaseAttemptSignal(
					ctx,
					sqlcgen.InsertCaseAttemptSignalParams{
						AttemptID: id,
						SignalID:  link.SignalID,
						Evidence:  "recorded",
						Rule:      "message",
					},
				); err != nil {
					return err
				}
			}
			return q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: caseID, UpdatedAt: row.CreatedAt})
		})
	}
}

func recordCaseQueueTurn(
	ctx context.Context,
	exec globalSQLExecutor,
	entry store.SessionInputQueueEntry,
	turnID string,
	now time.Time,
) {
	if turnID == "" {
		return
	}
	q := sqlcgen.New(exec)
	attempts, err := q.ListCaseAdmissionAttempts(ctx, entry.ID)
	if err != nil {
		slog.WarnContext(ctx, "case queue lookup failed", "error", err)
		return
	}
	if entry.PromptAdmissionID != "" {
		admitted, err := q.ListCaseAdmissionAttempts(ctx, entry.PromptAdmissionID)
		if err != nil {
			slog.WarnContext(ctx, "case admission lookup failed", "error", err)
			return
		}
		attempts = append(attempts, admitted...)
	}
	woken, err := q.ListCaseWakeAttempts(ctx, sql.NullString{String: entry.MessageID, Valid: true})
	if err != nil {
		slog.WarnContext(ctx, "case wake lookup failed", "error", err)
		return
	}
	for _, a := range attempts {
		rule := "picked_turn"
		if a.Kind == "prompted" {
			rule = "message_turn"
		}
		if a.WholeSession != 0 {
			rule = "created_for_case"
		}
		recordCaseTurnStart(ctx, exec, a, turnID, rule, now)
	}
	for _, a := range woken {
		recordCaseTurnStart(ctx, exec, a, turnID, "wake_turn", now)
	}
}

func recordCaseTurnStart(
	ctx context.Context,
	exec globalSQLExecutor,
	a sqlcgen.CaseAttempt,
	turnID, rule string,
	now time.Time,
) {
	caseSavepoint(ctx, exec, "turn_start", &a.CaseID, a.ID+"/"+turnID, now, func() error {
		q := sqlcgen.New(exec)
		exists, err := q.CaseAttemptTurnExists(
			ctx,
			sqlcgen.CaseAttemptTurnExistsParams{SessionID: a.SessionID, TurnID: turnID, AttemptID: a.ID},
		)
		if err != nil || exists {
			return err
		}
		at := store.FormatTimestamp(now)
		if err := q.InsertCaseAttemptTurn(
			ctx,
			sqlcgen.InsertCaseAttemptTurnParams{
				SessionID: a.SessionID,
				TurnID:    turnID,
				AttemptID: a.ID,
				Rule:      rule,
				StartedAt: at,
			},
		); err != nil {
			return err
		}
		if a.Kind != "delegated" {
			if _, err := q.SetCaseAttemptStatus(
				ctx,
				sqlcgen.SetCaseAttemptStatusParams{ID: a.ID, LastStatus: "running"},
			); err != nil {
				return err
			}
		}
		return q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: a.CaseID, UpdatedAt: at})
	})
}
