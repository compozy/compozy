package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type CaseRepo struct{ *repoBase }

func (g *GlobalDB) Cases() *CaseRepo {
	return &CaseRepo{repoBase: newRepoBase(g.db, g.readDB, g.now, &g.closed)}
}

func (g *GlobalDB) CaseLedger() cases.Ledger { return g.Cases() }

func (r *CaseRepo) Load(ctx context.Context, id string) (snapshot cases.Snapshot, err error) {
	tx, err := r.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return snapshot, err
	}
	defer func() {
		rollbackErr := tx.Rollback()
		if rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, rollbackErr)
		}
	}()
	snapshot, err = loadCaseSnapshot(ctx, sqlcgen.New(tx), id)
	if err != nil {
		return snapshot, err
	}
	return snapshot, tx.Commit()
}

func loadCaseSnapshot(ctx context.Context, q *sqlcgen.Queries, id string) (snapshot cases.Snapshot, err error) {
	row, err := q.GetCase(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return snapshot, cases.ErrNotFound
	}
	if err != nil {
		return snapshot, err
	}
	snapshot.Summary = caseSummary(row)
	snapshot.Origin = cases.Origin{
		Kind:          row.OriginKind,
		Label:         row.OriginLabel,
		ProfileID:     row.ProfileID,
		WorkspaceID:   row.WorkspaceID,
		SourceID:      row.SourceID,
		SourceRef:     row.SourceRef,
		AgentInstance: row.InstanceID,
	}
	snapshot.Revision = row.Revision
	signals, err := q.ListCaseSignals(ctx, id)
	if err != nil {
		return snapshot, err
	}
	keys, err := q.ListCaseKeys(ctx, id)
	if err != nil {
		return snapshot, err
	}
	if len(keys) > 0 {
		snapshot.Summary.CaseKey = keys[0].Key
		snapshot.Summary.KeyEvidence = keys[0].KeyKind
	}
	signalKeys := map[string]string{}
	for _, signal := range signals {
		signalKeys[signal.ID] = signal.SignalKey
		snapshot.Summary.Origin.Signals = append(
			snapshot.Summary.Origin.Signals,
			cases.Signal{
				Key:         signal.SignalKey,
				Title:       signal.Title,
				Summary:     signal.Summary,
				URL:         signal.Url,
				Attributes:  jsontext.Value(signal.Attributes),
				FirstSeenAt: signal.FirstSeenAt,
				LastSeenAt:  signal.LastSeenAt,
			},
		)
	}
	snapshot.Summary.SignalsTotal = len(signals)
	if err = loadCaseAttempts(ctx, q, &snapshot, signalKeys); err != nil {
		return snapshot, err
	}
	if err = loadCaseBatch(ctx, q, &snapshot); err != nil {
		return snapshot, err
	}
	facts, err := q.ListCaseFacts(ctx, id)
	if err != nil {
		return snapshot, err
	}
	repaired := map[string]bool{}
	for _, fact := range facts {
		if fact.Kind == "write_repaired" {
			var detail struct {
				MissingID string `json:"missing_id"`
			}
			if err = json.Unmarshal([]byte(fact.Detail), &detail); err != nil {
				return snapshot, err
			}
			repaired[detail.MissingID] = true
		}
	}
	for _, fact := range facts {
		switch fact.Kind {
		case "outcome":
			outcome := cases.OutcomeRecord{
				ID:        fact.ID,
				SignalID:  fact.SignalID.String,
				SignalKey: signalKeys[fact.SignalID.String],
				Outcome: cases.Outcome{
					Kind:      fact.OutcomeKind,
					Strength:  int(fact.Strength),
					Label:     fact.Label,
					URL:       fact.Url,
					At:        fact.At,
					AttemptID: fact.AttemptID.String,
					Note:      fact.Note,
					StatedBy:  fact.StatedBy,
					Evidence:  "recorded",
				},
			}
			if fact.OutcomeKind == "pull_request" {
				var detail struct {
					Artifact *cases.Artifact `json:"artifact"`
					Evidence string          `json:"evidence"`
				}
				if err = json.Unmarshal([]byte(fact.Detail), &detail); err != nil {
					return snapshot, err
				}
				outcome.Artifact = detail.Artifact
				if detail.Evidence != "" {
					outcome.Evidence = detail.Evidence
				}
			}
			snapshot.Outcomes = append(snapshot.Outcomes, outcome)
		case "signal_seen":
			snapshot.Sightings = append(
				snapshot.Sightings,
				cases.SightingRecord{SignalKey: signalKeys[fact.SignalID.String], At: fact.At},
			)
		case "write_missing":
			if !repaired[fact.ID] {
				snapshot.Gaps = append(snapshot.Gaps, cases.Gap{ID: fact.ID, Kind: "not_recorded", At: fact.At})
			}
		}
	}
	return snapshot, nil
}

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
	}
	sessionMap := map[string]sqlcgen.Session{}
	for _, session := range sessions {
		sessionMap[session.ID] = session
	}
	subagentMap := map[string]sqlcgen.SessionSubagent{}
	for _, subagent := range subagents {
		subagentMap[subagent.ID] = subagent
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
		}
		if row.Error != "" {
			a.Error = &cases.AttemptError{Detail: row.Error}
		}
		if subagent, ok := subagentMap[row.SubagentID]; ok {
			snapshot.Summary.UpdatedAt = max(snapshot.Summary.UpdatedAt, subagent.UpdatedAt)
			a.Status = subagent.Status
			a.IdempotencyKey = subagent.IdempotencyKey
			a.Returned, a.Truncated = cases.BoundText(diagnostics.Redact(subagent.Result.String), 2000)
			a.Truncated = a.Truncated || subagent.ResultTruncated != 0
			a.Asked = diagnostics.Redact(subagent.PendingTask.String)
			a.StartedAt = subagent.StartedAt.String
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
				if turn.Outcome != "" && row.Kind != "delegated" {
					a.Status = turn.Outcome
					a.EndedAt = turn.EndedAt
				}
			}
		}
		if session, ok := sessionMap[row.SessionID]; ok {
			if row.WholeSession != 0 || a.EndedAt == "" {
				snapshot.Summary.UpdatedAt = max(snapshot.Summary.UpdatedAt, session.UpdatedAt)
			}
			var activity store.SessionActivityMeta
			if err := json.Unmarshal([]byte(session.ActivityJson), &activity); err != nil {
				return err
			}
			active := a.EndedAt == "" && (row.WholeSession != 0 || (a.TurnID != "" && activity.TurnID == a.TurnID))
			if active && (row.Kind == "pick" || row.Kind == "prompted") && activity.TurnID == a.TurnID {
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
					At:          row.StartedAt,
				},
			)
		}
		snapshot.Attempts = append(snapshot.Attempts, a)
	}
	return nil
}

func caseSummary(row sqlcgen.Case) cases.Summary {
	s := cases.Summary{
		ID:            row.ID,
		Title:         row.Title,
		State:         row.State,
		Worked:        row.Worked != 0,
		NeedsOperator: row.NeedsOperator != 0,
		OpenedAt:      row.OpenedAt,
		UpdatedAt:     row.UpdatedAt,
		ClosedAt:      row.ClosedAt.String,
		Origin: cases.CaseOrigin{
			Kind:            row.OriginKind,
			Label:           row.OriginLabel,
			SourceID:        row.SourceID,
			SourceRef:       row.SourceRef,
			AgentInstanceID: row.InstanceID,
			Accessible:      true,
			Signals:         []cases.Signal{},
		},
		WorkspaceIDs: []string{},
		MainPath:     []string{},
		PathKind:     "last_tried",
	}
	s.Counts = cases.Counts{
		Sessions:        int(row.Sessions),
		Attempts:        int(row.Attempts),
		Failures:        int(row.Failures),
		Retries:         int(row.Retries),
		Again:           int(row.Again),
		Stalls:          int(row.Stalls),
		WaitingOperator: int(row.WaitingOperator),
		Gaps:            int(row.Gaps),
	}
	if row.LastAgent != "" {
		s.LastAgent = &cases.AgentRef{AgentName: row.LastAgent, Role: row.LastAgentRole}
	}
	return s
}

func (r *CaseRepo) Dirty(ctx context.Context, limit int) ([]string, error) {
	return r.readQueries.ListDirtyCases(ctx, int64(limit))
}

func (r *CaseRepo) SaveSummary(ctx context.Context, id string, s cases.Summary, basedOn int64) error {
	params := sqlcgen.SaveCaseSummaryParams{
		ID:                 id,
		State:              s.State,
		Worked:             boolInt64(s.Worked),
		NeedsOperator:      boolInt64(s.NeedsOperator),
		Sessions:           int64(s.Counts.Sessions),
		Attempts:           int64(s.Counts.Attempts),
		Failures:           int64(s.Counts.Failures),
		Retries:            int64(s.Counts.Retries),
		Again:              int64(s.Counts.Again),
		Stalls:             int64(s.Counts.Stalls),
		WaitingOperator:    int64(s.Counts.WaitingOperator),
		Gaps:               int64(s.Counts.Gaps),
		ClosedAt:           sql.NullString{String: s.ClosedAt, Valid: s.ClosedAt != ""},
		SummarizedRevision: basedOn,
		Revision:           basedOn,
		UpdatedAt:          s.UpdatedAt,
	}
	if s.LastAgent != nil {
		params.LastAgent = s.LastAgent.AgentName
		params.LastAgentRole = s.LastAgent.Role
	}
	if s.Outcome != nil {
		params.OutcomeKind = s.Outcome.Kind
	}
	return store.ExecuteWriteOperation(
		ctx,
		r.db,
		"save case summary",
		func(ctx context.Context, tx *store.WriteTx) error {
			return sqlcgen.New(tx).SaveCaseSummary(ctx, params)
		},
	)
}

func (r *CaseRepo) Sweep(ctx context.Context, before time.Time, limit int) (int, error) {
	var count int64
	err := store.ExecuteWriteOperation(ctx, r.db, "sweep cases", func(ctx context.Context, tx *store.WriteTx) error {
		var err error
		count, err = sqlcgen.New(tx).
			SweepCases(ctx, sqlcgen.SweepCasesParams{ClosedBefore: sql.NullString{String: store.FormatTimestamp(before), Valid: true}, BatchLimit: int64(limit)})
		return err
	})
	return int(count), err
}
