package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type caseMessageOrigin struct {
	Kind         string `json:"kind"`
	SessionID    string `json:"session_id"`
	SenderTurnID string `json:"sender_turn_id"`
	AgentName    string `json:"agent_name"`
	Title        string `json:"title_at_send"`
}

// caseMessage is one admitted message together with who sent it and where it landed.
type caseMessage struct {
	row    *sqlcgen.SessionPromptAdmission
	origin caseMessageOrigin
	target sqlcgen.Session
}

// caseMessagePrior is what the receiving session already did on the case.
type caseMessagePrior struct {
	attemptID  sql.NullString
	whole      int64
	role       string
	subagentID string
}

// recordCaseMessage ignores a reserved message. Its send can still fail with nothing left to end the attempt.
func recordCaseMessage(ctx context.Context, exec globalSQLExecutor, row *sqlcgen.SessionPromptAdmission) {
	if row.State == store.SessionPromptAdmissionReserved {
		return
	}
	origin, ok := caseMessageSender(ctx, row)
	if !ok {
		return
	}
	q := sqlcgen.New(exec)
	message := &caseMessage{row: row, origin: origin}
	callers, ok := message.callers(ctx, q)
	if !ok {
		return
	}
	at, err := time.Parse(time.RFC3339Nano, row.CreatedAt)
	if err != nil {
		warnCaseRead(ctx, "case message time invalid", "error", err)
		return
	}
	seen := map[string]bool{}
	for index := range callers {
		caller := &callers[index]
		if seen[caller.CaseID] {
			continue
		}
		seen[caller.CaseID] = true
		caseID := caller.CaseID
		caseSavepoint(ctx, exec, loopRunEventPayloadKeyMessage, &caseID, row.ID, at, func() error {
			return message.write(ctx, q, caller.ID, caseID)
		})
	}
}

func caseMessageSender(ctx context.Context, row *sqlcgen.SessionPromptAdmission) (caseMessageOrigin, bool) {
	var origin caseMessageOrigin
	if row.OriginJson.Valid {
		if err := json.Unmarshal([]byte(row.OriginJson.String), &origin); err != nil {
			warnCaseRead(ctx, "case message origin invalid", "admission_id", row.ID, "error", err)
			return origin, false
		}
	}
	if (origin.Kind != "session" && origin.Kind != "operator" && row.HumanIngress == 0) ||
		origin.SessionID == row.SessionID {
		return origin, false
	}
	return origin, true
}

// callers lists the attempts this message continues and fills the receiving session.
func (m *caseMessage) callers(ctx context.Context, q *sqlcgen.Queries) ([]sqlcgen.CaseAttempt, bool) {
	var callers []sqlcgen.CaseAttempt
	var err error
	if m.origin.SessionID != "" {
		callers, err = q.ListCaseCallerAttempts(
			ctx,
			sqlcgen.ListCaseCallerAttemptsParams{SessionID: m.origin.SessionID, TurnID: m.origin.SenderTurnID},
		)
		if err != nil {
			warnCaseRead(ctx, "case message lookup failed", "error", err)
			return nil, false
		}
	}
	m.target, err = q.GetCaseSession(ctx, m.row.SessionID)
	if err != nil {
		warnCaseRead(ctx, "case message target failed", "error", err)
		return nil, false
	}
	turn, err := caseCurrentTurn(ctx, q, &m.target)
	if err != nil {
		warnCaseRead(ctx, "case message turn failed", "error", err)
		return nil, false
	}
	recipients, err := q.ListCaseCallerAttempts(
		ctx,
		sqlcgen.ListCaseCallerAttemptsParams{SessionID: m.row.SessionID, TurnID: turn},
	)
	if err != nil {
		warnCaseRead(ctx, "case message recipient failed", "error", err)
		return nil, false
	}
	for index := range recipients {
		if recipients[index].WholeSession != 0 || recipients[index].EndedAt == "" {
			callers = append(callers, recipients[index])
		}
	}
	return callers, true
}

func (m *caseMessage) write(ctx context.Context, q *sqlcgen.Queries, callerID, caseID string) error {
	id := "prompted_" + m.row.ID + "_" + caseID
	if existing, err := q.GetCaseAttempt(ctx, id); err == nil {
		return endUndeliveredCaseMessage(ctx, q, m.row, &existing)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	prior, delegationPrompt, err := m.prior(ctx, q, caseID)
	if err != nil || delegationPrompt {
		return err
	}
	if err := m.insertAttempt(ctx, q, id, callerID, caseID, prior); err != nil {
		return err
	}
	if err := m.start(ctx, q, id, caseID, prior.whole != 0); err != nil {
		return err
	}
	if err := copyCaseMessageSignals(ctx, q, callerID, id); err != nil {
		return err
	}
	if err := q.MarkCaseDirty(
		ctx, sqlcgen.MarkCaseDirtyParams{ID: caseID, UpdatedAt: m.row.CreatedAt},
	); err != nil {
		return err
	}
	inserted, err := q.GetCaseAttempt(ctx, id)
	if err != nil {
		return err
	}
	return endUndeliveredCaseMessage(ctx, q, m.row, &inserted)
}

// replayCaseMessage also recovers a failed delivery when its original turn no longer owns the case.
func replayCaseMessage(
	ctx context.Context,
	exec globalSQLExecutor,
	row *sqlcgen.SessionPromptAdmission,
	now time.Time,
) {
	if row.State == store.SessionPromptAdmissionIndeterminate {
		recordCaseAdmissionUndelivered(ctx, exec, row, now)
	}
	recordCaseMessage(ctx, exec, row)
}

// recordCaseMessageUndelivered ends the attempts of a message whose dispatch failed after its admission.
func recordCaseMessageUndelivered(
	ctx context.Context,
	exec globalSQLExecutor,
	admissionID string,
	now time.Time,
) {
	q := sqlcgen.New(exec)
	row, err := q.GetCaseAdmission(ctx, admissionID)
	if err != nil {
		warnCaseRead(ctx, "case message admission failed", "error", err)
		return
	}
	recordCaseAdmissionUndelivered(ctx, exec, &row, now)
}

func recordCaseAdmissionUndelivered(
	ctx context.Context,
	exec globalSQLExecutor,
	row *sqlcgen.SessionPromptAdmission,
	now time.Time,
) {
	q := sqlcgen.New(exec)
	attempts, err := q.ListCaseAdmissionAttempts(ctx, row.ID)
	if err != nil {
		warnCaseRead(ctx, "case admission lookup failed", "error", err)
		return
	}
	for index := range attempts {
		a := &attempts[index]
		caseSavepoint(ctx, exec, loopRunEventPayloadKeyMessage, &a.CaseID, row.ID, now, func() error {
			return endUndeliveredCaseMessage(ctx, q, row, a)
		})
	}
}

// endUndeliveredCaseMessage does nothing for a message that was delivered or that already has a result. The
// daemon cannot prove that nothing ran, so the result stays unknown until the turn itself reports one.
func endUndeliveredCaseMessage(
	ctx context.Context,
	q *sqlcgen.Queries,
	row *sqlcgen.SessionPromptAdmission,
	a *sqlcgen.CaseAttempt,
) error {
	if row.State != store.SessionPromptAdmissionIndeterminate || a.Kind != caseKindPrompted ||
		a.EndedAt != "" || a.LastStatus != goalCheckpointPhaseQueued {
		return nil
	}
	if err := q.EndCaseAttemptTurn(ctx, sqlcgen.EndCaseAttemptTurnParams{
		AttemptID: a.ID, TurnID: row.TurnID, EndedAt: row.UpdatedAt, Outcome: goalContextStateUnknown,
	}); err != nil {
		return err
	}
	if _, err := q.SetCaseAttemptStatus(ctx, sqlcgen.SetCaseAttemptStatusParams{
		ID: a.ID, LastStatus: goalContextStateUnknown, EndedAt: row.UpdatedAt,
		Error: diagnostics.RedactAndBound(row.IndeterminateReason, 2000),
	}); err != nil {
		return err
	}
	return q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: a.CaseID, UpdatedAt: row.UpdatedAt})
}

// prior reads the receiving session's earlier work.
func (m *caseMessage) prior(
	ctx context.Context,
	q *sqlcgen.Queries,
	caseID string,
) (prior caseMessagePrior, delegationPrompt bool, err error) {
	delegationPrompt, err = q.CaseMessageIsDelegation(ctx, sqlcgen.CaseMessageIsDelegationParams{
		CaseID: caseID, SessionID: m.row.SessionID, IdempotencyKey: m.row.IdempotencyKey,
	})
	if err != nil || delegationPrompt {
		return prior, delegationPrompt, err
	}
	a, err := q.GetCaseMessagePrior(ctx, sqlcgen.GetCaseMessagePriorParams{
		CaseID: caseID, SessionID: m.row.SessionID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return prior, false, nil
	}
	if err != nil {
		return prior, false, err
	}
	return caseMessagePrior{
		attemptID:  sql.NullString{String: a.ID, Valid: true},
		whole:      a.WholeSession,
		role:       a.Role,
		subagentID: a.SubagentID,
	}, false, nil
}

// closeStalledCaseAttempts ends the stalled attempts of a session once other work of the case starts in it.
func closeStalledCaseAttempts(ctx context.Context, q *sqlcgen.Queries, caseID, sessionID, startedID string) error {
	ids, err := q.ListCaseStalledSessionAttempts(ctx, sqlcgen.ListCaseStalledSessionAttemptsParams{
		CaseID: caseID, SessionID: sessionID, StartedID: startedID,
	})
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := closeStalledCaseAttempt(ctx, q, id); err != nil {
			return err
		}
	}
	return nil
}

func closeStalledCaseAttempt(ctx context.Context, q *sqlcgen.Queries, attemptID string) error {
	stall, err := q.GetLatestCaseStall(ctx, sql.NullString{String: attemptID, Valid: true})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	_, err = q.SetCaseAttemptStatus(
		ctx,
		sqlcgen.SetCaseAttemptStatusParams{ID: attemptID, LastStatus: caseStatusStalled, EndedAt: stall.At},
	)
	return err
}

func (m *caseMessage) insertAttempt(
	ctx context.Context,
	q *sqlcgen.Queries,
	id, callerID, caseID string,
	prior caseMessagePrior,
) error {
	if err := q.InsertCaseAttempt(ctx, sqlcgen.InsertCaseAttemptParams{
		ID:              id,
		CaseID:          caseID,
		Kind:            caseKindPrompted,
		CallerAttemptID: sql.NullString{String: callerID, Valid: true},
		CallerSessionID: m.origin.SessionID,
		SessionID:       m.row.SessionID,
		ProfileID:       m.target.ProfileID,
		WorkspaceID:     m.target.WorkspaceID,
		WholeSession:    prior.whole,
		AdmissionID:     m.row.ID,
		SubagentID:      prior.subagentID,
		AgentName:       m.target.AgentName,
		Role:            prior.role,
		Title:           m.target.Name.String,
		PriorAttemptID:  prior.attemptID,
		LastStatus:      goalCheckpointPhaseQueued,
		StartedAt:       m.row.CreatedAt,
	}); err != nil {
		return err
	}
	return q.SetCaseAttemptCaller(
		ctx,
		sqlcgen.SetCaseAttemptCallerParams{ID: id, CallerTitle: m.origin.Title, CallerAgentName: m.origin.AgentName},
	)
}

// start records the turn of a delivered message. A message in the queue has no turn until the queue sends it,
// and it replaces nothing before that.
func (m *caseMessage) start(ctx context.Context, q *sqlcgen.Queries, id, caseID string, whole bool) error {
	turnID, at := m.row.TurnID, m.row.CreatedAt
	entry, err := q.GetCaseAdmissionQueueEntry(ctx, sql.NullString{String: m.row.ID, Valid: true})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil {
		if entry.Status != store.SessionInputQueueStatusSent {
			return nil
		}
		turnID, at = entry.TurnID, entry.SentAt.String
	}
	if err := closeStalledCaseAttempts(ctx, q, caseID, m.row.SessionID, id); err != nil || turnID == "" {
		return err
	}
	rule := caseRuleMessageTurn
	if whole {
		rule = caseRuleCreatedForCase
	}
	return q.InsertCaseAttemptTurn(
		ctx,
		sqlcgen.InsertCaseAttemptTurnParams{
			SessionID: m.row.SessionID,
			TurnID:    turnID,
			AttemptID: id,
			Rule:      rule,
			StartedAt: at,
		},
	)
}

func copyCaseMessageSignals(ctx context.Context, q *sqlcgen.Queries, callerID, id string) error {
	links, err := q.ListCaseMessageSignals(ctx, callerID)
	if err != nil {
		return err
	}
	for _, link := range links {
		if err := q.InsertCaseAttemptSignal(
			ctx,
			sqlcgen.InsertCaseAttemptSignalParams{
				AttemptID: id,
				SignalID:  link.SignalID,
				Evidence:  caseEvidenceRecorded,
				Rule:      loopRunEventPayloadKeyMessage,
			},
		); err != nil {
			return err
		}
	}
	return nil
}

func recordCaseQueueTurn(
	ctx context.Context,
	exec globalSQLExecutor,
	entry *store.SessionInputQueueEntry,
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
		rule := caseRulePickedTurn
		if a.Kind == caseKindPrompted {
			rule = caseRuleMessageTurn
		}
		if a.WholeSession != 0 {
			rule = caseRuleCreatedForCase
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
		if err != nil {
			return err
		}
		at := store.FormatTimestamp(now)
		if exists {
			// The turn runs, so the unconfirmed delivery of its message did happen.
			reopened, err := q.ReopenCaseAttemptTurn(
				ctx, sqlcgen.ReopenCaseAttemptTurnParams{AttemptID: a.ID, TurnID: turnID},
			)
			if err != nil || reopened == 0 {
				return err
			}
		} else if err := q.InsertCaseAttemptTurn(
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
		if a.LastStatus == goalCheckpointPhaseQueued && (a.Kind == caseKindPick || a.Kind == caseKindPrompted) {
			if err := closeStalledCaseAttempts(ctx, q, a.CaseID, a.SessionID, a.ID); err != nil {
				return err
			}
		}
		if a.Kind != caseKindDelegated {
			if _, err := q.SetCaseAttemptStatus(
				ctx,
				sqlcgen.SetCaseAttemptStatusParams{ID: a.ID, LastStatus: goalJudgeStatusRunning},
			); err != nil {
				return err
			}
		}
		return q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: a.CaseID, UpdatedAt: at})
	})
}
