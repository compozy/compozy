package globaldb

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"slices"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var _ cases.StatementStore = (*CaseRepo)(nil)

// caseStatementDetail names the earlier statements that a fact replaces or withdraws.
type caseStatementDetail struct {
	Retires []string `json:"retires,omitempty"`
}

// retiredCaseStatements lists the statements that a later fact replaced or withdrew.
func retiredCaseStatements(facts []sqlcgen.CaseFact) (map[string]bool, error) {
	retired := map[string]bool{}
	for index := range facts {
		fact := &facts[index]
		if fact.StatedBy != caseActorOperator && fact.StatedBy != caseActorAgent {
			continue
		}
		var detail caseStatementDetail
		if err := json.Unmarshal([]byte(fact.Detail), &detail); err != nil {
			return nil, err
		}
		for _, id := range detail.Retires {
			retired[id] = true
		}
	}
	return retired, nil
}

// standingCaseStatements keeps the statements of one author that were neither replaced nor withdrawn.
func standingCaseStatements(facts []sqlcgen.CaseFact) ([]sqlcgen.CaseFact, error) {
	retired, err := retiredCaseStatements(facts)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(facts), func(f sqlcgen.CaseFact) bool {
		return f.Kind == caseFactWithdrawn || retired[f.ID]
	}), nil
}

// insertCaseStatement appends one statement fact that retires the given ones.
func insertCaseStatement(
	ctx context.Context,
	q *sqlcgen.Queries,
	fact *sqlcgen.InsertCaseFactParams,
	retires []string,
) error {
	id, err := store.NewID(caseFactIDPrefix)
	if err != nil {
		return err
	}
	detail, err := json.Marshal(caseStatementDetail{Retires: retires})
	if err != nil {
		return err
	}
	fact.ID, fact.Detail = id, string(detail)
	return q.InsertCaseFact(ctx, *fact)
}

// withdrawalOf copies what a statement said, so that complete tracking shows what was taken back.
func withdrawalOf(standing *sqlcgen.CaseFact, at, requestKey string) *sqlcgen.InsertCaseFactParams {
	return &sqlcgen.InsertCaseFactParams{
		CaseID:          standing.CaseID,
		AttemptID:       standing.AttemptID,
		SignalID:        standing.SignalID,
		Kind:            caseFactWithdrawn,
		At:              at,
		StatedBy:        standing.StatedBy,
		OutcomeKind:     standing.OutcomeKind,
		Strength:        standing.Strength,
		Note:            standing.Note,
		AuthorSessionID: standing.AuthorSessionID,
		RequestKey:      sql.NullString{String: requestKey, Valid: requestKey != ""},
	}
}

func statedOutcome(fact *sqlcgen.CaseFact) (cases.Outcome, error) {
	record, err := caseOutcomeRecord(fact, "")
	return record.Outcome, err
}

// StateOperatorOutcome records the result that the operator states about a whole case.
func (r *CaseRepo) StateOperatorOutcome(
	ctx context.Context,
	in cases.OperatorStatement,
) (outcome cases.Outcome, created bool, err error) {
	in.Note = diagnostics.Redact(in.Note)
	err = r.withImmediateTransaction(ctx, "state case outcome", func(exec globalSQLExecutor) error {
		outcome, created, err = r.stateOperator(ctx, sqlcgen.New(exec), in)
		return err
	})
	return outcome, created, err
}

func (r *CaseRepo) stateOperator(
	ctx context.Context,
	q *sqlcgen.Queries,
	in cases.OperatorStatement,
) (cases.Outcome, bool, error) {
	rows, err := q.ListCaseStatements(
		ctx,
		sqlcgen.ListCaseStatementsParams{CaseID: in.CaseID, StatedBy: caseActorOperator},
	)
	if err != nil {
		return cases.Outcome{}, false, err
	}
	same := func(f *sqlcgen.CaseFact) bool {
		return f.Kind == globalDBOutcomeKey && f.OutcomeKind == in.Kind && f.Note == in.Note
	}
	// A late retry must not bring back a statement that a newer one replaced.
	for index := range rows {
		if in.RequestKey == "" || rows[index].RequestKey.String != in.RequestKey {
			continue
		}
		if !same(&rows[index]) {
			return cases.Outcome{}, false, cases.ErrOutcomeKeyConflict
		}
		outcome, err := statedOutcome(&rows[index])
		return outcome, false, err
	}
	standing, err := currentCaseStatements(ctx, q, in.CaseID, rows)
	if err != nil {
		return cases.Outcome{}, false, err
	}
	retires := make([]string, 0, len(standing))
	for index := range standing {
		if same(&standing[index]) {
			outcome, err := statedOutcome(&standing[index])
			return outcome, false, err
		}
		retires = append(retires, standing[index].ID)
	}
	fact := &sqlcgen.InsertCaseFactParams{
		CaseID:      in.CaseID,
		Kind:        globalDBOutcomeKey,
		At:          store.FormatTimestamp(r.now()),
		StatedBy:    caseActorOperator,
		OutcomeKind: in.Kind,
		Strength:    caseStatementStrength(in.Kind),
		Note:        in.Note,
		RequestKey:  sql.NullString{String: in.RequestKey, Valid: in.RequestKey != ""},
	}
	if err := insertCaseStatement(ctx, q, fact, retires); err != nil {
		return cases.Outcome{}, false, err
	}
	if err := q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: in.CaseID, UpdatedAt: fact.At}); err != nil {
		return cases.Outcome{}, false, err
	}
	return cases.Outcome{
		Kind:     in.Kind,
		Strength: int(fact.Strength),
		At:       fact.At,
		Note:     in.Note,
		StatedBy: caseActorOperator,
		Evidence: caseEvidenceRecorded,
	}, true, nil
}

func caseStatementStrength(kind string) int64 {
	switch kind {
	case cases.StatementResolved:
		return 3
	case cases.StatementRejected:
		return 0
	default:
		return 1
	}
}

// WithdrawOperatorOutcome takes back the standing statement of the operator and returns it. With statedAt,
// it leaves a statement of another time in place and returns that one.
func (r *CaseRepo) WithdrawOperatorOutcome(
	ctx context.Context,
	caseID, statedAt string,
) (result cases.WithdrawnResult, err error) {
	err = r.withImmediateTransaction(ctx, "withdraw case outcome", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		rows, err := q.ListCaseStatements(
			ctx,
			sqlcgen.ListCaseStatementsParams{CaseID: caseID, StatedBy: caseActorOperator},
		)
		if err != nil {
			return err
		}
		standing, err := currentCaseStatements(ctx, q, caseID, rows)
		if err != nil || len(standing) == 0 {
			return err
		}
		at := store.FormatTimestamp(r.now())
		for index := range standing {
			outcome, err := statedOutcome(&standing[index])
			if err != nil {
				return err
			}
			result.Outcome = &outcome
			if statedAt != "" && standing[index].At != statedAt {
				return nil
			}
			result.Withdrawn = true
			if err := insertCaseStatement(
				ctx, q, withdrawalOf(&standing[index], at, ""), []string{standing[index].ID},
			); err != nil {
				return err
			}
		}
		return q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: caseID, UpdatedAt: at})
	})
	return result, err
}

// callerCaseAttempt is the attempt of the active turn in one case, with its signals.
type callerCaseAttempt struct {
	attempt sqlcgen.CaseAttempt
	// signals maps the signal key to its id.
	signals map[string]string
}

// callerCaseAttempts finds the latest attempt of the turn in each case that it works on.
func callerCaseAttempts(
	ctx context.Context,
	q *sqlcgen.Queries,
	sessionID, turnID string,
) ([]callerCaseAttempt, error) {
	rows, err := q.ListCaseCallerAttempts(
		ctx,
		sqlcgen.ListCaseCallerAttemptsParams{SessionID: sessionID, TurnID: turnID},
	)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(rows, func(a, b sqlcgen.CaseAttempt) int {
		return cmp.Or(
			cmp.Compare(a.CaseID, b.CaseID),
			cmp.Compare(b.StartedAt, a.StartedAt),
			cmp.Compare(a.ID, b.ID),
		)
	})
	rows = slices.CompactFunc(rows, func(a, b sqlcgen.CaseAttempt) bool { return a.CaseID == b.CaseID })
	callers := make([]callerCaseAttempt, 0, len(rows))
	for index := range rows {
		signals, err := q.ListCaseSignals(ctx, rows[index].CaseID)
		if err != nil {
			return nil, err
		}
		links, err := q.ListCaseAttemptSignals(ctx, rows[index].CaseID)
		if err != nil {
			return nil, err
		}
		caller := callerCaseAttempt{attempt: rows[index], signals: map[string]string{}}
		for i := range signals {
			if slices.ContainsFunc(links, func(link sqlcgen.CaseAttemptSignal) bool {
				return link.AttemptID == rows[index].ID && link.SignalID == signals[i].ID
			}) {
				caller.signals[signals[i].SignalKey] = signals[i].ID
			}
		}
		callers = append(callers, caller)
	}
	return callers, nil
}

// selectedSignals names the signals that a result covers. A task with several signals must name them.
func selectedSignals(callers []callerCaseAttempt, named []string) ([]string, error) {
	candidates := []string{}
	for _, caller := range callers {
		for key := range caller.signals {
			candidates = append(candidates, key)
		}
	}
	slices.Sort(candidates)
	candidates = slices.Compact(candidates)
	if len(named) == 0 {
		if len(candidates) > 1 {
			return nil, &cases.OutcomeTargetError{SignalKeys: candidates}
		}
		return candidates, nil
	}
	for _, key := range named {
		if !slices.Contains(candidates, key) {
			return nil, &cases.OutcomeInvalidError{Field: "signal_keys"}
		}
	}
	return named, nil
}

// agentTarget is one case, attempt and signal that an agent statement is about.
type agentTarget struct {
	attempt  sqlcgen.CaseAttempt
	signalID string
}

// agentTargets lists what the statement is about. A rejection is about the attempt, not about a signal.
func agentTargets(callers []callerCaseAttempt, in *cases.AgentStatement) ([]agentTarget, error) {
	result := in.Kind == cases.StatementNoAction || in.Kind == cases.StatementSpecRecommended
	var keys []string
	if result {
		var err error
		if keys, err = selectedSignals(callers, in.SignalKeys); err != nil {
			return nil, err
		}
	}
	targets := []agentTarget{}
	for _, caller := range callers {
		if len(keys) == 0 {
			targets = append(targets, agentTarget{attempt: caller.attempt})
			continue
		}
		for _, key := range keys {
			if id, ok := caller.signals[key]; ok {
				targets = append(targets, agentTarget{attempt: caller.attempt, signalID: id})
			}
		}
	}
	return targets, nil
}

// StateAgentOutcome records what an agent states about the attempt of its active turn.
func (r *CaseRepo) StateAgentOutcome(
	ctx context.Context,
	in cases.AgentStatement,
) (result cases.AgentStatementResult, err error) {
	in.Note = diagnostics.Redact(in.Note)
	err = r.withImmediateTransaction(ctx, "state agent case outcome", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		callers, err := callerCaseAttempts(ctx, q, in.SessionID, in.TurnID)
		if err != nil {
			return err
		}
		if len(callers) == 0 {
			return cases.ErrOutcomeNotParticipant
		}
		targets, err := agentTargets(callers, &in)
		if err != nil {
			return err
		}
		result, err = r.writeAgentStatement(ctx, q, &in, targets)
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		err = cases.ErrOutcomeNotParticipant
	}
	return result, err
}

func (r *CaseRepo) writeAgentStatement(
	ctx context.Context,
	q *sqlcgen.Queries,
	in *cases.AgentStatement,
	targets []agentTarget,
) (cases.AgentStatementResult, error) {
	result := cases.AgentStatementResult{Stated: in.Kind, Cases: []cases.StatedCase{}}
	rows := map[string][]sqlcgen.CaseFact{}
	for _, target := range targets {
		caseID := target.attempt.CaseID
		if _, ok := rows[caseID]; ok {
			continue
		}
		facts, err := q.ListCaseStatements(
			ctx,
			sqlcgen.ListCaseStatementsParams{CaseID: caseID, StatedBy: caseActorAgent},
		)
		if err != nil {
			return result, err
		}
		rows[caseID] = facts
		result.Cases = append(result.Cases, cases.StatedCase{CaseID: caseID})
	}
	repeated, err := repeatedAgentRequest(in, targets, rows)
	if err != nil || repeated {
		return result, err
	}
	at := store.FormatTimestamp(r.now())
	dirty := map[string]bool{}
	for _, target := range targets {
		written, err := writeAgentTarget(ctx, q, in, target, rows[target.attempt.CaseID], at)
		if err != nil {
			return result, err
		}
		dirty[target.attempt.CaseID] = dirty[target.attempt.CaseID] || written
	}
	for _, stated := range result.Cases {
		if !dirty[stated.CaseID] {
			continue
		}
		result.Created = true
		if err := q.MarkCaseDirty(
			ctx,
			sqlcgen.MarkCaseDirtyParams{ID: stated.CaseID, UpdatedAt: at},
		); err != nil {
			return result, err
		}
	}
	return result, nil
}

// repeatedAgentRequest reports a retry of a stored call. The same key with other content is a conflict.
func repeatedAgentRequest(
	in *cases.AgentStatement,
	targets []agentTarget,
	rows map[string][]sqlcgen.CaseFact,
) (bool, error) {
	if in.RequestKey == "" {
		return false, nil
	}
	found := false
	for _, target := range targets {
		for _, fact := range rows[target.attempt.CaseID] {
			if fact.RequestKey.String != in.RequestKey || fact.AttemptID.String != target.attempt.ID {
				continue
			}
			same := fact.Kind == caseFactWithdrawn
			if in.Kind != cases.StatementWithdraw {
				same = fact.Kind != caseFactWithdrawn && fact.OutcomeKind == in.Kind && fact.Note == in.Note &&
					slices.ContainsFunc(targets, func(t agentTarget) bool {
						return t.attempt.ID == fact.AttemptID.String && t.signalID == fact.SignalID.String
					})
			}
			if !same {
				return false, cases.ErrOutcomeKeyConflict
			}
			found = true
		}
	}
	return found, nil
}

// writeAgentTarget writes the statement for one target and reports whether the ledger changed.
func writeAgentTarget(
	ctx context.Context,
	q *sqlcgen.Queries,
	in *cases.AgentStatement,
	target agentTarget,
	rows []sqlcgen.CaseFact,
	at string,
) (bool, error) {
	standing, err := standingCaseStatements(rows)
	if err != nil {
		return false, err
	}
	standing = slices.DeleteFunc(standing, func(f sqlcgen.CaseFact) bool {
		return f.AttemptID.String != target.attempt.ID
	})
	if in.Kind == cases.StatementWithdraw {
		for index := range standing {
			if err := insertCaseStatement(
				ctx, q, withdrawalOf(&standing[index], at, in.RequestKey), []string{standing[index].ID},
			); err != nil {
				return false, err
			}
		}
		return len(standing) > 0, nil
	}
	kind := globalDBOutcomeKey
	if in.Kind == cases.StatementRejected {
		kind = caseFactRejected
	}
	retires := []string{}
	for index := range standing {
		f := &standing[index]
		if f.Kind == kind && f.OutcomeKind == in.Kind && f.SignalID.String == target.signalID && f.Note == in.Note {
			return false, nil
		}
		// A rejection and a result of one attempt replace each other.
		if kind == caseFactRejected || f.Kind == caseFactRejected || f.SignalID.String == target.signalID {
			retires = append(retires, f.ID)
		}
	}
	fact := &sqlcgen.InsertCaseFactParams{
		CaseID:          target.attempt.CaseID,
		AttemptID:       sql.NullString{String: target.attempt.ID, Valid: true},
		SignalID:        sql.NullString{String: target.signalID, Valid: target.signalID != ""},
		Kind:            kind,
		At:              at,
		StatedBy:        caseActorAgent,
		OutcomeKind:     in.Kind,
		Strength:        caseStatementStrength(in.Kind),
		Note:            in.Note,
		AuthorSessionID: in.SessionID,
		RequestKey:      sql.NullString{String: in.RequestKey, Valid: in.RequestKey != ""},
	}
	return true, insertCaseStatement(ctx, q, fact, retires)
}

// SubagentTracked reports whether a delegation is an attempt of a case.
func (r *CaseRepo) SubagentTracked(ctx context.Context, subagentID string) (bool, error) {
	ids, err := r.readQueries.ListCasesBySubagent(ctx, subagentID)
	return len(ids) > 0, err
}

// AdmissionTracked reports whether a queued input is an attempt of a case.
func (r *CaseRepo) AdmissionTracked(ctx context.Context, admissionID string) (bool, error) {
	ids, err := r.readQueries.ListCasesByAdmission(ctx, admissionID)
	return len(ids) > 0, err
}
