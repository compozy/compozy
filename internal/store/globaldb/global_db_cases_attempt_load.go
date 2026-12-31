package globaldb

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// caseAttemptLoader holds the live rows read once for every attempt of a case.
type caseAttemptLoader struct {
	q          *sqlcgen.Queries
	snapshot   *cases.Snapshot
	signalKeys map[string]string
	rows       []sqlcgen.CaseAttempt
	sessions   map[string]*sqlcgen.Session
	// current is the turn that each live session works on.
	current      map[string]string
	subagents    map[string]*sqlcgen.SessionSubagent
	queue        map[string]*sqlcgen.SessionInputQueue
	links        map[string][]sqlcgen.CaseAttemptSignal
	turns        []sqlcgen.CaseAttemptTurn
	attemptTurns map[string][]sqlcgen.CaseAttemptTurn
	admissions   map[string]*sqlcgen.SessionPromptAdmission
	senders      map[string]*sqlcgen.Session
	receipts     map[caseTurnKey]string
	attemptsByID map[string]*sqlcgen.CaseAttempt
	sessionIDs   map[string]bool
	// interactions and native are the requests to the operator and the provider subagents of the sessions.
	interactions       []sqlcgen.ListCaseInteractionsRow
	native             []sqlcgen.ListCaseNativeSubagentsRow
	credentialSessions []string
	// work holds the start of each row and whether later work of its session replaced it.
	work []cases.AttemptRecord
}

func loadCaseAttempts(
	ctx context.Context,
	q *sqlcgen.Queries,
	snapshot *cases.Snapshot,
	signalKeys map[string]string,
) ([]sqlcgen.CaseAttempt, error) {
	l := &caseAttemptLoader{q: q, snapshot: snapshot, signalKeys: signalKeys}
	if err := l.read(ctx); err != nil {
		return nil, err
	}
	for index := range l.rows {
		l.add(index)
	}
	return l.rows, nil
}

func (l *caseAttemptLoader) read(ctx context.Context) (err error) {
	id := l.snapshot.Summary.ID
	if l.rows, err = l.q.ListCaseAttempts(ctx, id); err != nil {
		return err
	}
	if err := l.readLive(ctx, id); err != nil {
		return err
	}
	links, err := l.q.ListCaseAttemptSignals(ctx, id)
	if err != nil {
		return err
	}
	l.links = make(map[string][]sqlcgen.CaseAttemptSignal)
	for _, link := range links {
		l.links[link.AttemptID] = append(l.links[link.AttemptID], link)
	}
	if l.turns, err = l.q.ListCaseAttemptTurns(ctx, id); err != nil {
		return err
	}
	l.attemptTurns = make(map[string][]sqlcgen.CaseAttemptTurn)
	for _, turn := range l.turns {
		l.attemptTurns[turn.AttemptID] = append(l.attemptTurns[turn.AttemptID], turn)
	}
	l.attemptsByID = make(map[string]*sqlcgen.CaseAttempt, len(l.rows))
	l.sessionIDs = make(map[string]bool)
	for i := range l.rows {
		l.attemptsByID[l.rows[i].ID] = &l.rows[i]
		l.sessionIDs[l.rows[i].SessionID] = true
	}
	l.rankWork()
	if err := l.readMessages(ctx, id); err != nil {
		return err
	}
	return l.readContext(ctx, id)
}

func (l *caseAttemptLoader) rankWork() {
	l.work = make([]cases.AttemptRecord, len(l.rows))
	for index := range l.rows {
		row, work := &l.rows[index], &l.work[index]
		work.ID, work.SessionID, work.StartedAt = row.ID, row.SessionID, row.StartedAt
		work.WorkedAt = row.StartedAt
		if row.Kind != caseKindPick && row.Kind != caseKindPrompted {
			continue
		}
		queued, ok := l.queue[row.AdmissionID]
		work.NotStarted = ok && queued.Status != store.SessionInputQueueStatusSent
		first := ""
		for _, turn := range l.attemptTurns[row.ID] {
			if first == "" || turn.StartedAt < first {
				first = turn.StartedAt
			}
		}
		work.WorkedAt = cmp.Or(first, row.StartedAt)
	}
	cases.MarkSuperseded(l.work)
}

func (l *caseAttemptLoader) readLive(ctx context.Context, id string) error {
	sessions, err := l.q.ListCaseLiveSessions(ctx, id)
	if err != nil {
		return err
	}
	subagents, err := l.q.ListCaseLiveSubagents(ctx, id)
	if err != nil {
		return err
	}
	queued, err := l.q.ListCaseLiveQueue(ctx, id)
	if err != nil {
		return err
	}
	open, err := l.q.ListCaseLiveOpenTurns(ctx, id)
	if err != nil {
		return fmt.Errorf("list case open turns: %w", err)
	}
	l.sessions = map[string]*sqlcgen.Session{}
	l.current = map[string]string{}
	for _, turn := range open {
		l.current[turn.SessionID] = turn.TurnID
	}
	for index := range sessions {
		session := &sessions[index]
		l.sessions[session.ID] = session
		turn := caseActivity(session.ActivityJson).TurnID
		if turn != "" || session.State != globalDBSessionStateActive {
			l.current[session.ID] = turn
		}
	}
	l.subagents = map[string]*sqlcgen.SessionSubagent{}
	for index := range subagents {
		l.subagents[subagents[index].ID] = &subagents[index]
	}
	l.queue = map[string]*sqlcgen.SessionInputQueue{}
	for index := range queued {
		entry := &queued[index]
		l.queue[entry.ID] = entry
		if entry.PromptAdmissionID.Valid {
			l.queue[entry.PromptAdmissionID.String] = entry
		}
	}
	return nil
}

func (l *caseAttemptLoader) add(index int) {
	row := &l.rows[index]
	a := l.record(row)
	work := &l.work[index]
	a.WorkedAt, a.NotStarted, a.Superseded = work.WorkedAt, work.NotStarted, work.Superseded
	sender := l.loadMessage(row, &a)
	a.Sender = sender
	l.observe(row)
	l.applySubagent(row, &a)
	l.applyQueue(row, &a)
	l.applyTurns(row, &a)
	l.applyReceipt(row, &a)
	l.applySession(row, &a)
	l.applyInteractions(row, &a)
	l.applyNativeSubagents(row, &a)
	l.applySignals(&a)
	if a.CallerAttemptID != "" && !a.Shared {
		l.snapshot.Links = append(l.snapshot.Links, l.link(row, &a, sender))
	}
	l.snapshot.Attempts = append(l.snapshot.Attempts, a)
}

// observe raises the watermark over the same rows that ListDirtyCases and SweepCases compare with it.
func (l *caseAttemptLoader) observe(row *sqlcgen.CaseAttempt) {
	if session, ok := l.sessions[row.SessionID]; ok && (row.WholeSession != 0 || row.EndedAt == "") {
		l.snapshot.ObservedAt = max(l.snapshot.ObservedAt, session.UpdatedAt)
	}
	if subagent, ok := l.subagents[row.SubagentID]; ok {
		l.snapshot.ObservedAt = max(l.snapshot.ObservedAt, subagent.UpdatedAt)
	}
}

func (l *caseAttemptLoader) record(row *sqlcgen.CaseAttempt) cases.AttemptRecord {
	a := cases.AttemptRecord{
		ID:              row.ID,
		Title:           row.Title,
		Status:          row.LastStatus,
		StartedAt:       row.StartedAt,
		EndedAt:         row.EndedAt,
		Kind:            row.Kind,
		AgentName:       row.AgentName,
		Role:            row.Role,
		CallerAttemptID: row.CallerAttemptID.String,
		CallerSessionID: row.CallerSessionID,
		SenderSessionID: row.CallerSessionID,
		SessionID:       row.SessionID,
		ProfileID:       row.ProfileID,
		WorkspaceID:     row.WorkspaceID,
		PriorAttemptID:  row.PriorAttemptID.String,
		ReportID:        row.ReportID,
		Shared:          row.Shared != 0,
		DeletedAt:       row.SessionDeletedAt.String,
	}
	if row.Error != "" {
		a.Error = &cases.AttemptError{Detail: row.Error}
	}
	return a
}

// applySubagent overlays the live subagent while the attempt is still its current run.
func (l *caseAttemptLoader) applySubagent(row *sqlcgen.CaseAttempt, a *cases.AttemptRecord) {
	subagent, ok := l.subagents[row.SubagentID]
	if !ok || a.Superseded || row.LastStatus == caseStatusStalled ||
		(subagent.SettledAt.String != "" && subagent.SettledAt.String < row.StartedAt) {
		return
	}
	// A stop of a session whose work already ended updates the row, but it is no work of the case.
	l.snapshot.Summary.UpdatedAt = max(
		l.snapshot.Summary.UpdatedAt,
		cmp.Or(subagent.SettledAt.String, subagent.UpdatedAt),
	)
	a.Status = subagent.Status
	a.IdempotencyKey = subagent.IdempotencyKey
	a.Returned, a.Truncated = cases.BoundText(diagnostics.Redact(subagent.Result.String), 2000)
	a.Truncated = a.Truncated || subagent.ResultTruncated != 0
	if row.Kind == caseKindDelegated {
		a.Asked = diagnostics.Redact(subagent.PendingTask.String)
		if subagent.StartedAt.Valid {
			a.StartedAt = subagent.StartedAt.String
		}
	}
	a.EndedAt = subagent.SettledAt.String
	if subagent.Error.Valid {
		a.Error = &cases.AttemptError{Detail: diagnostics.RedactAndBound(subagent.Error.String, 2000)}
	}
	if a.Status == "waiting" {
		a.WaitingOn = "child"
	}
}

func (l *caseAttemptLoader) applyQueue(row *sqlcgen.CaseAttempt, a *cases.AttemptRecord) {
	queued, ok := l.queue[row.AdmissionID]
	if !ok && row.Kind == caseKindPrompted && a.Status == goalCheckpointPhaseQueued {
		// No queue holds this message, so its send was committed. The session tells whether its turn still runs.
		a.Status = goalJudgeStatusRunning
	}
	if !ok || (row.Kind != caseKindPick && row.Kind != caseKindPrompted) {
		return
	}
	a.TurnID = queued.TurnID
	a.Asked = diagnostics.Redact(queued.Text)
	switch queued.Status {
	case goalCheckpointPhaseQueued, "dispatching":
		a.Status = goalCheckpointPhaseQueued
	case pickStateFailed:
		a.Status, a.EndedAt = pickStateFailed, queued.FailedAt.String
	case caseStatusCanceled, caseStatusSuperseded:
		a.Status, a.EndedAt = caseStatusCanceled, queued.CanceledAt.String
	case store.SessionInputQueueStatusSent:
		if row.EndedAt == "" {
			a.Status = goalContextStateUnknown
		}
	}
}

func (l *caseAttemptLoader) applyTurns(row *sqlcgen.CaseAttempt, a *cases.AttemptRecord) {
	for _, turn := range l.attemptTurns[a.ID] {
		a.TurnID = turn.TurnID
		if _, queued := l.queue[row.AdmissionID]; queued && turn.Outcome == goalContextStateUnknown && a.EndedAt != "" {
			// The queue entry knows why this message was not delivered.
			continue
		}
		if turn.Outcome != "" && row.Kind != caseKindDelegated &&
			(!a.Superseded || row.LastStatus != caseStatusStalled) {
			a.Status = turn.Outcome
			a.EndedAt = turn.EndedAt
		}
	}
}

func (l *caseAttemptLoader) applySession(row *sqlcgen.CaseAttempt, a *cases.AttemptRecord) {
	session, ok := l.sessions[row.SessionID]
	if !ok {
		if row.SessionID != "" {
			markCaseAttemptDeleted(a)
		}
		return
	}
	if row.WholeSession != 0 || a.EndedAt == "" {
		updated := session.UpdatedAt
		if a.EndedAt != "" {
			// A session that is stopped, renamed or archived after its work ended did no more work.
			updated = min(updated, a.EndedAt)
		}
		l.snapshot.Summary.UpdatedAt = max(l.snapshot.Summary.UpdatedAt, updated)
	}
	l.applyCaseSessionStatus(row, a, session)
	a.ProfileID, a.WorkspaceID = session.ProfileID, session.WorkspaceID
	a.Session = &cases.SessionRef{
		Accessible:  true,
		SessionID:   session.ID,
		WorkspaceID: session.WorkspaceID,
		Title:       session.Name.String,
		AgentName:   session.AgentName,
	}
	if session.TranscriptEpoch > 0 {
		l.snapshot.Gaps = append(
			l.snapshot.Gaps,
			cases.Gap{
				ID: caseJournalPrefix + row.ID, Kind: caseFactJournalCleared,
				Between: []string{row.CallerAttemptID.String, row.ID},
			},
		)
	}
	l.applyCreatorGap(row, session)
}

func (l *caseAttemptLoader) applyCaseSessionStatus(
	row *sqlcgen.CaseAttempt,
	a *cases.AttemptRecord,
	session *sqlcgen.Session,
) {
	turn := l.current[session.ID]
	activity := caseActivity(session.ActivityJson)
	active := caseAttemptActive(row, a, session, turn)
	if !active && a.EndedAt == "" && a.Status == goalJudgeStatusRunning && row.Kind != caseKindDelegated {
		a.Status = goalContextStateUnknown
	}
	if active && a.Status != caseStatusStalled && (row.Kind == caseKindPick || row.Kind == caseKindPrompted) &&
		turn == a.TurnID {
		a.Status = goalJudgeStatusRunning
	}
	if activity.LastActivityAt != nil {
		a.StallSince = store.FormatTimestamp(*activity.LastActivityAt)
	}
	if !active {
		if l.waitsForCasePassword(a, session) {
			a.WaitingOn = caseActorOperator
		}
		return
	}
	if session.StallState == caseStatusStalled {
		a.Status = caseStatusStalled
	}
	if session.PendingCredentialCount > 0 || session.PendingPermissionCount > 0 || session.PendingClarifyCount > 0 {
		a.Status = "waiting"
		a.WaitingOn = caseActorOperator
	}
}

// After a turn ends, the current attempt carries the wait for requests from any attempt of this case.
func (l *caseAttemptLoader) waitsForCasePassword(a *cases.AttemptRecord, session *sqlcgen.Session) bool {
	return !a.Superseded && !a.NotStarted && slices.Contains(l.credentialSessions, session.ID)
}

func caseAttemptActive(
	row *sqlcgen.CaseAttempt,
	a *cases.AttemptRecord,
	session *sqlcgen.Session,
	turn string,
) bool {
	return !a.Superseded && !a.NotStarted && session.State == globalDBSessionStateActive && a.EndedAt == "" &&
		(row.WholeSession != 0 || (a.TurnID != "" && turn == a.TurnID))
}

func markCaseAttemptDeleted(a *cases.AttemptRecord) {
	a.Deleted = true
	if a.EndedAt == "" && (a.Status == goalJudgeStatusRunning || a.Status == goalCheckpointPhaseQueued) {
		a.Status = goalContextStateUnknown
	}
	a.Asked = ""
	a.Returned = ""
}

func (l *caseAttemptLoader) applySignals(a *cases.AttemptRecord) {
	for _, link := range l.links[a.ID] {
		a.SignalKeys = append(a.SignalKeys, l.signalKeys[link.SignalID])
		a.SignalEvidence = link.Evidence
	}
}

func (l *caseAttemptLoader) link(
	row *sqlcgen.CaseAttempt,
	a *cases.AttemptRecord,
	sender *cases.Sender,
) cases.Link {
	kind := caseKindDelegated
	switch row.Kind {
	case caseKindPick:
		kind = outcomePicked
	case caseKindPrompted:
		kind = caseKindPrompted
	}
	evidence, rule := caseEvidenceRecorded, ""
	if a.SignalEvidence == caseEvidenceDerived {
		evidence = caseEvidenceDerived
		if links := l.links[a.ID]; len(links) > 0 {
			rule = links[0].Rule
		}
	}
	return cases.Link{
		ID:          "entry_" + a.ID,
		From:        a.CallerAttemptID,
		To:          a.ID,
		Kind:        kind,
		Evidence:    evidence,
		Rule:        rule,
		SourceField: "case_attempts.caller_attempt_id",
		Sender:      sender,
		At:          row.StartedAt,
	}
}
