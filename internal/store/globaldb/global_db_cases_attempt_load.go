package globaldb

import (
	"context"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func loadCaseAttempts(
	ctx context.Context,
	q *sqlcgen.Queries,
	snapshot *cases.Snapshot,
	signalKeys map[string]string,
) error {
	id := snapshot.Summary.ID
	rows, err := q.ListCaseAttempts(ctx, id)
	if err != nil {
		return err
	}
	sessions, err := q.ListCaseLiveSessions(ctx, id)
	if err != nil {
		return err
	}
	subagents, err := q.ListCaseLiveSubagents(ctx, id)
	if err != nil {
		return err
	}
	links, err := q.ListCaseAttemptSignals(ctx, id)
	if err != nil {
		return err
	}
	turns, err := q.ListCaseAttemptTurns(ctx, id)
	if err != nil {
		return err
	}
	queueRows, err := q.ListCaseLiveQueue(ctx, id)
	if err != nil {
		return err
	}
	queueByID := map[string]sqlcgen.SessionInputQueue{}
	for _, queued := range queueRows {
		queueByID[queued.ID] = queued
		if queued.PromptAdmissionID.Valid {
			queueByID[queued.PromptAdmissionID.String] = queued
		}
	}
	sessionMap := map[string]sqlcgen.Session{}
	for _, session := range sessions {
		sessionMap[session.ID] = session
	}
	subagentMap := map[string]sqlcgen.SessionSubagent{}
	for _, subagent := range subagents {
		subagentMap[subagent.ID] = subagent
	}
	latestSessionAttempt := map[string]string{}
	for _, row := range rows {
		if row.SessionID != "" {
			latestSessionAttempt[row.SessionID] = row.ID
		}
	}
	for _, row := range rows {
		a := cases.AttemptRecord{
			Attempt: cases.Attempt{
				ID:        row.ID,
				Title:     row.Title,
				Status:    row.LastStatus,
				StartedAt: row.StartedAt,
				EndedAt:   row.EndedAt,
			},
			Kind:            row.Kind,
			AgentName:       row.AgentName,
			Role:            row.Role,
			CallerAttemptID: row.CallerAttemptID.String,
			CallerSessionID: row.CallerSessionID,
			SessionID:       row.SessionID,
			ProfileID:       row.ProfileID,
			WorkspaceID:     row.WorkspaceID,
			PriorAttemptID:  row.PriorAttemptID.String,
			ReportID:        row.ReportID,
			Shared:          row.Shared != 0,
			DeletedAt:       row.SessionDeletedAt.String,
			Superseded:      row.SessionID != "" && latestSessionAttempt[row.SessionID] != row.ID,
		}
		if row.Error != "" {
			a.Error = &cases.AttemptError{Detail: row.Error}
		}
		sender, err := loadCaseMessage(ctx, q, rows, row, &a)
		if err != nil {
			return err
		}
		if subagent, ok := subagentMap[row.SubagentID]; ok && !a.Superseded && row.LastStatus != "stalled" &&
			(subagent.SettledAt.String == "" || subagent.SettledAt.String >= row.StartedAt) {
			snapshot.Summary.UpdatedAt = max(snapshot.Summary.UpdatedAt, subagent.UpdatedAt)
			a.Status = subagent.Status
			a.IdempotencyKey = subagent.IdempotencyKey
			a.Returned, a.Truncated = cases.BoundText(diagnostics.Redact(subagent.Result.String), 2000)
			a.Truncated = a.Truncated || subagent.ResultTruncated != 0
			if row.Kind == "delegated" {
				a.Asked = diagnostics.Redact(subagent.PendingTask.String)
			}
			if row.Kind == "delegated" && subagent.StartedAt.Valid {
				a.StartedAt = subagent.StartedAt.String
			}
			a.EndedAt = subagent.SettledAt.String
			if subagent.Error.Valid {
				a.Error = &cases.AttemptError{Detail: diagnostics.RedactAndBound(subagent.Error.String, 2000)}
			}
			if a.Status == "waiting" {
				a.WaitingOn = "child"
			}
		}
		if queued, ok := queueByID[row.AdmissionID]; ok && (row.Kind == "pick" || row.Kind == "prompted") {
			a.TurnID = queued.TurnID
			a.Asked = diagnostics.Redact(queued.Text)
			switch queued.Status {
			case "queued", "dispatching":
				a.Status = "queued"
			case "failed":
				a.Status, a.EndedAt = "failed", queued.FailedAt.String
			case "canceled", "superseded":
				a.Status, a.EndedAt = "canceled", queued.CanceledAt.String
			case "sent":
				if row.EndedAt == "" {
					a.Status = "unknown"
				}
			}
		}
		for _, turn := range turns {
			if turn.AttemptID == a.ID {
				a.TurnID = turn.TurnID
				if turn.Outcome != "" && row.Kind != "delegated" && !(a.Superseded && row.LastStatus == "stalled") {
					a.Status = turn.Outcome
					a.EndedAt = turn.EndedAt
				}
			}
		}
		if session, ok := sessionMap[row.SessionID]; ok {
			if row.WholeSession != 0 || a.EndedAt == "" {
				snapshot.Summary.UpdatedAt = max(snapshot.Summary.UpdatedAt, session.UpdatedAt)
			}
			activity := caseActivity(session.ActivityJson)
			active := !a.Superseded && session.State == "active" && a.EndedAt == "" &&
				(row.WholeSession != 0 || (a.TurnID != "" && activity.TurnID == a.TurnID))
			if !active && a.EndedAt == "" && a.Status == "running" && row.Kind != "delegated" {
				a.Status = "unknown"
			}
			if active && a.Status != "stalled" && (row.Kind == "pick" || row.Kind == "prompted") &&
				activity.TurnID == a.TurnID {
				a.Status = "running"
			}
			if activity.LastActivityAt != nil {
				a.StallSince = store.FormatTimestamp(*activity.LastActivityAt)
			}
			a.ProfileID, a.WorkspaceID = session.ProfileID, session.WorkspaceID
			a.Session = &cases.SessionRef{
				Accessible:  true,
				SessionID:   session.ID,
				WorkspaceID: session.WorkspaceID,
				Title:       session.Name.String,
				AgentName:   session.AgentName,
			}
			if active && session.StallState == "stalled" {
				a.Status = "stalled"
			}
			if active && (session.PendingPermissionCount > 0 || session.PendingClarifyCount > 0) {
				a.Status = "waiting"
				a.WaitingOn = "operator"
			}
			if session.TranscriptEpoch > 0 {
				snapshot.Gaps = append(snapshot.Gaps, cases.Gap{ID: "journal_" + row.ID, Kind: "journal_cleared"})
			}
		} else if row.SessionID != "" {
			a.Deleted = true
			if a.EndedAt == "" && (a.Status == "running" || a.Status == "queued") {
				a.Status = "unknown"
			}
			a.Asked = ""
			a.Returned = ""
		}
		for _, link := range links {
			if link.AttemptID == a.ID {
				a.SignalKeys = append(a.SignalKeys, signalKeys[link.SignalID])
				a.SignalEvidence = link.Evidence
			}
		}
		if a.CallerAttemptID != "" && !a.Shared {
			kind := "delegated"
			if row.Kind == "pick" {
				kind = "picked"
			}
			if row.Kind == "prompted" {
				kind = "prompted"
			}
			evidence := "recorded"
			rule := ""
			if a.SignalEvidence == "derived" {
				evidence = "derived"
				for _, link := range links {
					if link.AttemptID == a.ID {
						rule = link.Rule
						break
					}
				}
			}
			snapshot.Links = append(
				snapshot.Links,
				cases.Link{
					ID:          "entry_" + a.ID,
					From:        a.CallerAttemptID,
					To:          a.ID,
					Kind:        kind,
					Evidence:    evidence,
					Rule:        rule,
					SourceField: "case_attempts.caller_attempt_id",
					Sender:      sender,
					At:          row.StartedAt,
				},
			)
		}
		snapshot.Attempts = append(snapshot.Attempts, a)
	}
	return nil
}
