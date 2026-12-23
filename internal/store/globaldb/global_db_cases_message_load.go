package globaldb

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func loadCaseMessage(
	ctx context.Context,
	q *sqlcgen.Queries,
	rows []sqlcgen.CaseAttempt,
	row sqlcgen.CaseAttempt,
	a *cases.AttemptRecord,
) (*cases.Sender, error) {
	if row.Kind != caseKindPrompted {
		return nil, nil
	}
	if admission, err := q.GetCaseAdmission(ctx, row.AdmissionID); err == nil {
		a.Asked = diagnostics.Redact(admission.AuthoredText)
		a.TurnID = admission.TurnID
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	priorID := row.PriorAttemptID.String
	for range len(rows) {
		found := false
		for _, prior := range rows {
			if prior.ID != priorID || prior.SessionID != row.SessionID {
				continue
			}
			a.CallerSessionID, a.AgentName, a.Role = prior.CallerSessionID, prior.AgentName, prior.Role
			if prior.Kind == caseKindPick || prior.Kind == caseKindCheck {
				a.CallerSessionID = ""
			}
			priorID, found = prior.PriorAttemptID.String, true
			break
		}
		if !found || priorID == "" {
			break
		}
	}
	for _, caller := range rows {
		if caller.SessionID == row.CallerSessionID {
			return nil, nil
		}
	}
	sender := &cases.Sender{Title: row.CallerTitle}
	if row.CallerSessionID == "" {
		return sender, nil
	}
	session, err := q.GetCaseSession(ctx, row.CallerSessionID)
	if errors.Is(err, sql.ErrNoRows) {
		sender.Title = ""
		return sender, nil
	}
	if err != nil {
		return nil, err
	}
	sender.ProfileID = session.ProfileID
	sender.Session = &cases.SessionRef{
		Accessible:  true,
		SessionID:   session.ID,
		WorkspaceID: session.WorkspaceID,
		Title:       row.CallerTitle,
		AgentName:   row.CallerAgentName,
	}
	return sender, nil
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
