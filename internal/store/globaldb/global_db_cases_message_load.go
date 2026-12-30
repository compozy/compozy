package globaldb

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type caseTurnKey struct {
	sessionID, turnID string
}

func (l *caseAttemptLoader) readMessages(ctx context.Context, id string) error {
	admissions, err := l.q.ListCaseLiveAdmissions(ctx, id)
	if err != nil {
		return fmt.Errorf("list case admissions: %w", err)
	}
	senders, err := l.q.ListCaseMessageSenders(ctx, id)
	if err != nil {
		return fmt.Errorf("list case message senders: %w", err)
	}
	receipts, err := l.q.ListCaseTurnReceipts(ctx, id)
	if err != nil {
		return fmt.Errorf("read case turn receipts: %w", err)
	}
	l.admissions = make(map[string]*sqlcgen.SessionPromptAdmission, len(admissions))
	for i := range admissions {
		admission := &admissions[i]
		l.admissions[admission.ID] = admission
	}
	l.senders = make(map[string]*sqlcgen.Session, len(senders))
	for i := range senders {
		sender := &senders[i]
		l.senders[sender.ID] = sender
	}
	l.receipts = make(map[caseTurnKey]string, len(receipts))
	for _, receipt := range receipts {
		l.receipts[caseTurnKey{receipt.SessionID, receipt.TurnID}] = receipt.CreatedAt
	}
	return nil
}

func (l *caseAttemptLoader) loadMessage(row *sqlcgen.CaseAttempt, a *cases.AttemptRecord) *cases.Sender {
	if row.Kind != caseKindPrompted {
		return nil
	}
	if admission, ok := l.admissions[row.AdmissionID]; ok {
		a.Asked = diagnostics.Redact(admission.AuthoredText)
		a.TurnID = admission.TurnID
	}
	priorID := row.PriorAttemptID.String
	for range len(l.rows) {
		prior, ok := l.attemptsByID[priorID]
		if !ok || prior.SessionID != row.SessionID {
			break
		}
		a.CallerSessionID, a.AgentName, a.Role = prior.CallerSessionID, prior.AgentName, prior.Role
		if prior.Kind == caseKindPick || prior.Kind == caseKindCheck {
			a.CallerSessionID = ""
		}
		priorID = prior.PriorAttemptID.String
		if priorID == "" {
			break
		}
	}
	if l.sessionIDs[row.CallerSessionID] {
		return nil
	}
	sender := &cases.Sender{Title: row.CallerTitle}
	if row.CallerSessionID == "" {
		return sender
	}
	session, ok := l.senders[row.CallerSessionID]
	if !ok {
		sender.Title = ""
		return sender
	}
	sender.ProfileID = session.ProfileID
	sender.Session = &cases.SessionRef{
		Accessible:  true,
		SessionID:   session.ID,
		WorkspaceID: session.WorkspaceID,
		Title:       row.CallerTitle,
		AgentName:   row.CallerAgentName,
	}
	return sender
}

func applyCaseStallSince(snapshot *cases.Snapshot, fact sqlcgen.CaseFact) {
	var detail struct {
		Since string `json:"since"`
	}
	if err := json.Unmarshal([]byte(fact.Detail), &detail); err != nil {
		return
	}
	for i := range snapshot.Attempts {
		if snapshot.Attempts[i].ID == fact.AttemptID.String {
			// Without a known last activity the stall begins when it was detected.
			snapshot.Attempts[i].StallSince = cmp.Or(detail.Since, fact.At)
		}
	}
}
