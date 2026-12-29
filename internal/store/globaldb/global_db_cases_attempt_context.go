package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

// An orphaned request lost its process and still waits for the operator.
const (
	caseInteractionPending  = "pending"
	caseInteractionOrphaned = "orphaned"
)

// readContext reads what the sessions of the case recorded beside their turns.
func (l *caseAttemptLoader) readContext(ctx context.Context, id string) (err error) {
	if l.interactions, err = l.q.ListCaseInteractions(ctx, id); err != nil {
		return fmt.Errorf("list case interactions: %w", err)
	}
	for _, session := range l.sessions {
		if session.PendingCredentialCount > 0 {
			if l.credentialSessions, err = l.q.ListCaseCredentialSessions(ctx, id); err != nil {
				return fmt.Errorf("list case credential sessions: %w", err)
			}
			break
		}
	}
	if l.native, err = l.q.ListCaseNativeSubagents(ctx, id); err != nil {
		return fmt.Errorf("list case native subagents: %w", err)
	}
	return nil
}

// turnOwner is the attempt that did the work of a turn. The recorded turn decides. A whole session answers
// for a turn that no attempt recorded, through the attempt that worked in it at that time.
func (l *caseAttemptLoader) turnOwner(sessionID, turnID, at string) string {
	if turnID != "" {
		for index := range l.turns {
			if turn := &l.turns[index]; turn.SessionID == sessionID && turn.TurnID == turnID {
				return turn.AttemptID
			}
		}
		for index := range l.rows {
			row := &l.rows[index]
			queued, ok := l.queue[row.AdmissionID]
			if ok && row.SessionID == sessionID && queued.TurnID == turnID {
				return row.ID
			}
		}
	}
	owner, started := "", ""
	for index := range l.rows {
		row, work := &l.rows[index], &l.work[index]
		if row.SessionID != sessionID || row.WholeSession == 0 || work.NotStarted ||
			work.WorkedAt > at || work.WorkedAt < started {
			continue
		}
		owner, started = row.ID, work.WorkedAt
	}
	return owner
}

// applyReceipt ends an old pick or message whose turn has a usage receipt and no recorded end. The receipt
// proves when the turn ended and not how, so the status stays unknown.
func (l *caseAttemptLoader) applyReceipt(
	ctx context.Context,
	row *sqlcgen.CaseAttempt,
	a *cases.AttemptRecord,
) error {
	if row.Kind != caseKindPick && row.Kind != caseKindPrompted || a.EndedAt != "" || a.TurnID == "" ||
		a.Status != goalContextStateUnknown || l.current[row.SessionID] == a.TurnID {
		return nil
	}
	at, err := l.q.GetCaseTurnReceiptAt(
		ctx, sqlcgen.GetCaseTurnReceiptAtParams{SessionID: row.SessionID, TurnID: a.TurnID},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read case turn receipt: %w", err)
	}
	a.EndedAt, a.EndEvidence = at, caseEvidenceDerived
	return nil
}

// applyInteractions adds the requests that an attempt sent to the operator: the oldest open one, and the time
// that each settled one took.
func (l *caseAttemptLoader) applyInteractions(row *sqlcgen.CaseAttempt, a *cases.AttemptRecord) {
	for index := range l.interactions {
		request := &l.interactions[index]
		if request.SessionID != row.SessionID {
			continue
		}
		if request.Status == caseInteractionPending || request.Status == caseInteractionOrphaned {
			if a.WaitingOn == caseActorOperator && a.WaitingFor == nil {
				a.WaitingFor = &cases.WaitingFor{
					Kind: request.Kind, Title: diagnostics.Redact(request.Title), Since: request.CreatedAt,
				}
			}
			continue
		}
		if request.ResolvedAt == "" ||
			l.turnOwner(request.SessionID, request.TurnID, request.CreatedAt) != row.ID {
			continue
		}
		a.Waits = append(a.Waits, cases.Wait{
			Kind: request.Kind, StartedAt: request.CreatedAt, EndedAt: request.ResolvedAt,
		})
	}
}

func (l *caseAttemptLoader) applyNativeSubagents(row *sqlcgen.CaseAttempt, a *cases.AttemptRecord) {
	for index := range l.native {
		group := &l.native[index]
		if group.ParentSessionID == row.SessionID &&
			l.turnOwner(group.ParentSessionID, group.ParentTurnID, group.FirstAt) == row.ID {
			a.NativeSubagents += int(group.Total)
		}
	}
}

// applyCreatorGap marks a session that a message of another session tied to the case. A session started from
// a shell is recorded as started by a person, also when an agent ran the command.
func (l *caseAttemptLoader) applyCreatorGap(row *sqlcgen.CaseAttempt, session *sqlcgen.Session) {
	if row.Kind != caseKindPrompted || row.PriorAttemptID.Valid || row.CallerSessionID == "" ||
		session.ParentSessionID.String != "" || session.InstanceID.String != "" ||
		session.InitiatorKind != string(workspaceaccess.ActorHuman) {
		return
	}
	l.snapshot.Gaps = append(l.snapshot.Gaps, cases.Gap{
		ID: "creator_" + row.ID, Kind: "creator_missing", At: session.CreatedAt,
		Between: []string{row.CallerAttemptID.String, row.ID},
	})
}
