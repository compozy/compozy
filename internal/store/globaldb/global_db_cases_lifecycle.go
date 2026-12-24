package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// CaseTurnOpen reports, on the read pool, whether a turn belongs to an attempt without a confirmed end.
func (g *SessionRepo) CaseTurnOpen(ctx context.Context, sessionID, turnID string) (bool, error) {
	open, err := g.readQueries.CaseTurnOpen(ctx, sqlcgen.CaseTurnOpenParams{SessionID: sessionID, TurnID: turnID})
	if err != nil {
		return false, fmt.Errorf("read open case turn: %w", err)
	}
	return open, nil
}

func (g *SessionRepo) RecordCaseTurnEnd(
	ctx context.Context,
	sessionID, turnID, status, detail string,
	now time.Time,
) error {
	open, err := g.CaseTurnOpen(ctx, sessionID, turnID)
	if err != nil || !open {
		return err
	}
	return g.withImmediateTransaction(ctx, "record case turn end", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		rows, err := q.ListCaseTurnAttempts(
			ctx,
			sqlcgen.ListCaseTurnAttemptsParams{SessionID: sessionID, TurnID: turnID},
		)
		if err != nil {
			return err
		}
		for _, a := range rows {
			caseSavepoint(ctx, exec, "turn_end", &a.CaseID, a.ID+"/"+turnID, now, func() error {
				at := store.FormatTimestamp(now)
				if err := q.EndCaseAttemptTurn(
					ctx,
					sqlcgen.EndCaseAttemptTurnParams{AttemptID: a.ID, TurnID: turnID, EndedAt: at, Outcome: status},
				); err != nil {
					return err
				}
				if a.Kind == caseKindDelegated || a.LastStatus == caseStatusStalled {
					return nil
				}
				// A message with an unconfirmed delivery can still run. Its turn then gives the result.
				if a.EndedAt != "" && a.LastStatus != goalContextStateUnknown {
					return nil
				}
				changed, err := q.SetCaseAttemptStatus(
					ctx,
					sqlcgen.SetCaseAttemptStatusParams{
						ID:         a.ID,
						LastStatus: status,
						EndedAt:    at,
						Error:      diagnostics.RedactAndBound(detail, 2000),
					},
				)
				if err != nil || changed == 0 {
					return err
				}
				return q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: a.CaseID, UpdatedAt: at})
			})
		}
		return nil
	})
}

func (g *SessionRepo) RecordCaseActivity(
	ctx context.Context,
	sessionID string,
	liveness *store.SessionLivenessMeta,
	now time.Time,
) error {
	// Activity runs on every tool event and text chunk, so only a change takes the write lock.
	if liveness == nil || liveness.Activity == nil || liveness.Activity.TurnID == "" {
		return nil
	}
	pending, err := g.readQueries.CaseActivityPending(ctx, sqlcgen.CaseActivityPendingParams{
		SessionID: sessionID,
		TurnID:    liveness.Activity.TurnID,
		Stalled:   boolInt64(liveness.StallState == store.SessionStallStateDetected),
	})
	if err != nil {
		return fmt.Errorf("read pending case activity: %w", err)
	}
	if !pending {
		return nil
	}
	return g.withImmediateTransaction(ctx, "record case activity", func(exec globalSQLExecutor) error {
		recordCaseSessionActivity(ctx, exec, store.SessionStateUpdate{ID: sessionID, Liveness: liveness}, now)
		return nil
	})
}

func recordCaseSessionActivity(
	ctx context.Context,
	exec globalSQLExecutor,
	update store.SessionStateUpdate,
	now time.Time,
) {
	if update.Liveness == nil {
		return
	}
	activity := update.Liveness.Activity
	if activity == nil || activity.TurnID == "" {
		return
	}
	q := sqlcgen.New(exec)
	rows, err := q.ListCaseCallerAttempts(
		ctx,
		sqlcgen.ListCaseCallerAttemptsParams{SessionID: update.ID, TurnID: activity.TurnID},
	)
	if err != nil {
		slog.WarnContext(ctx, "case activity lookup failed", "error", err)
		return
	}
	for _, a := range rows {
		if a.WholeSession == 0 && a.EndedAt != "" && a.LastStatus != goalContextStateUnknown {
			continue
		}
		started := now
		if activity.TurnStartedAt != nil {
			started = *activity.TurnStartedAt
		}
		rule := caseRulePickedTurn
		if a.Kind == caseKindPrompted {
			rule = caseRuleMessageTurn
		}
		if a.WholeSession != 0 {
			rule = caseRuleCreatedForCase
		}
		recordCaseTurnStart(ctx, exec, a, activity.TurnID, rule, started)
		caseSavepoint(ctx, exec, "stall", &a.CaseID, a.ID, now, func() error {
			return writeCaseStall(ctx, q, &a, update.Liveness, now)
		})
	}
}

// writeCaseStall records a change between stalled and running on one attempt.
func writeCaseStall(
	ctx context.Context,
	q *sqlcgen.Queries,
	a *sqlcgen.CaseAttempt,
	liveness *store.SessionLivenessMeta,
	now time.Time,
) error {
	last, err := q.GetLatestCaseStall(ctx, sql.NullString{String: a.ID, Valid: true})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	stalled := liveness.StallState == store.SessionStallStateDetected
	if stalled == (last.Kind == caseFactStallDetected) {
		return nil
	}
	kind, at := caseFactStallCleared, store.FormatTimestamp(now)
	since := ""
	status := goalJudgeStatusRunning
	if stalled {
		kind, status = caseFactStallDetected, caseStatusStalled
		if liveness.Activity.LastActivityAt != nil {
			since = store.FormatTimestamp(*liveness.Activity.LastActivityAt)
		}
	}
	detail, err := json.Marshal(struct {
		Since  string `json:"since"`
		Reason string `json:"reason"`
	}{since, liveness.StallReason})
	if err != nil {
		return err
	}
	if err := q.InsertCaseFact(
		ctx,
		sqlcgen.InsertCaseFactParams{
			ID:        kind + "_" + a.ID + "_" + at,
			CaseID:    a.CaseID,
			AttemptID: sql.NullString{String: a.ID, Valid: true},
			Kind:      kind,
			At:        at,
			Detail:    string(detail),
		},
	); err != nil {
		return err
	}
	if _, err := q.SetCaseAttemptStatus(
		ctx,
		sqlcgen.SetCaseAttemptStatusParams{ID: a.ID, LastStatus: status, EndedAt: a.EndedAt, Error: a.Error},
	); err != nil {
		return err
	}
	return q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: a.CaseID, UpdatedAt: at})
}

func recordCaseSessionDelete(ctx context.Context, exec globalSQLExecutor, sessionID string, now time.Time) {
	q := sqlcgen.New(exec)
	// The statements of a deleted session stay, without their words.
	if err := q.ClearCaseStatementNotes(ctx, sessionID); err != nil {
		slog.WarnContext(ctx, "case statement notes not cleared", "session_id", sessionID, "error", err)
	}
	rows, err := q.ListCaseSessionAttempts(ctx, sessionID)
	if err != nil {
		slog.WarnContext(ctx, "case deletion lookup failed", "error", err)
		return
	}
	for _, a := range rows {
		caseSavepoint(ctx, exec, "session_deleted", &a.CaseID, sessionID, now, func() error {
			if a.SessionDeletedAt.Valid {
				return nil
			}
			if a.SubagentID != "" && a.LastStatus != caseStatusStalled {
				sub, err := q.GetSubagent(ctx, a.SubagentID)
				if err != nil && !errors.Is(err, sql.ErrNoRows) {
					return err
				}
				if err == nil {
					latest, err := caseSubagentStatusAttempt(ctx, q, &sub, a.CaseID)
					if err != nil {
						return err
					}
					if latest.ID == a.ID {
						if _, err := q.SetCaseAttemptStatus(
							ctx,
							sqlcgen.SetCaseAttemptStatusParams{
								ID:         a.ID,
								LastStatus: sub.Status,
								EndedAt:    sub.SettledAt.String,
								Error:      diagnostics.RedactAndBound(sub.Error.String, 2000),
							},
						); err != nil {
							return err
						}
					}
				}
			}
			if err := q.TombstoneCaseAttempt(
				ctx,
				sqlcgen.TombstoneCaseAttemptParams{
					ID:               a.ID,
					SessionDeletedAt: sql.NullString{String: store.FormatTimestamp(now), Valid: true},
				},
			); err != nil {
				return err
			}
			// A deletion is no work: the case keeps the time of its last update, and so its end and its length.
			return q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: a.CaseID, UpdatedAt: ""})
		})
	}
}

// caseCurrentTurn returns the turn that a session works on. A running turn reaches the session row only with a
// lifecycle change, so the open turn of the ledger answers while the row names none.
func caseCurrentTurn(ctx context.Context, q *sqlcgen.Queries, session *sqlcgen.Session) (string, error) {
	if turn := caseActivity(session.ActivityJson).TurnID; turn != "" || session.State != globalDBSessionStateActive {
		return turn, nil
	}
	return q.GetCaseOpenTurn(ctx, session.ID)
}

func caseActivity(raw string) store.SessionActivityMeta {
	var activity store.SessionActivityMeta
	if err := json.Unmarshal([]byte(raw), &activity); err != nil {
		return store.SessionActivityMeta{}
	}
	return activity
}
