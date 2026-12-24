package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// caseRepair replays the ledger writes that were recorded as missing.
type caseRepair struct {
	exec globalSQLExecutor
	q    *sqlcgen.Queries
	now  time.Time
}

func repairCaseFacts(
	ctx context.Context,
	exec globalSQLExecutor,
	limit int,
	now time.Time,
	sessionIDs ...string,
) error {
	r := &caseRepair{exec: exec, q: sqlcgen.New(exec), now: now}
	sessionID := ""
	if len(sessionIDs) > 0 {
		sessionID = sessionIDs[0]
	}
	facts, err := r.q.ListCaseMissingFacts(
		ctx,
		sqlcgen.ListCaseMissingFactsParams{BatchLimit: int64(limit), SessionID: sessionID},
	)
	if err != nil {
		return err
	}
	for index := range facts {
		fact := &facts[index]
		if err := isolateCaseRow(ctx, exec, fact.ID, func() error {
			repaired, err := r.replay(ctx, fact)
			if err != nil || !repaired {
				return err
			}
			return r.markRepaired(ctx, fact)
		}); err != nil {
			return err
		}
	}
	return nil
}

// replay repeats one missing write and reports whether the ledger now holds it.
func (r *caseRepair) replay(ctx context.Context, fact *sqlcgen.CaseFact) (bool, error) {
	var detail struct {
		Transition string `json:"transition"`
		SourceID   string `json:"source_id"`
	}
	if err := json.Unmarshal([]byte(fact.Detail), &detail); err != nil {
		skipCaseBackfillRow(ctx, fact.ID, caseBackfillDataError{err})
		return false, nil
	}
	var repaired bool
	var err error
	switch detail.Transition {
	case caseTransitionSubagentStatus:
		repaired, err = r.subagentStatus(ctx, fact, detail.SourceID)
	case loopRunEventPayloadKeyMessage:
		repaired, err = r.message(ctx, fact, detail.SourceID)
	case caseKindCheck:
		repaired, err = r.check(ctx, fact, detail.SourceID)
	case instanceReportProposal, caseKindPick:
		repaired, err = r.report(ctx, fact, detail.Transition, detail.SourceID)
	case caseTransitionDelegation, caseTransitionChildLink:
		repaired, err = r.delegation(ctx, fact, detail.Transition, detail.SourceID)
	case caseKindPullRequest:
		repaired, err = r.pullRequest(ctx, fact, detail.SourceID)
	}
	// The source row is gone, so there is nothing left to replay.
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return repaired, err
}

func (r *caseRepair) markRepaired(ctx context.Context, fact *sqlcgen.CaseFact) error {
	detail, err := json.Marshal(struct {
		MissingID string `json:"missing_id"`
	}{fact.ID})
	if err != nil {
		return err
	}
	at := store.FormatTimestamp(r.now)
	if err := r.q.InsertCaseFact(
		ctx,
		sqlcgen.InsertCaseFactParams{
			ID:     "repaired_" + fact.ID,
			CaseID: fact.CaseID,
			Kind:   "write_repaired",
			At:     at,
			Detail: string(detail),
		},
	); err != nil {
		return err
	}
	return r.q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: fact.CaseID, UpdatedAt: at})
}

func (r *caseRepair) subagentStatus(ctx context.Context, fact *sqlcgen.CaseFact, sourceID string) (bool, error) {
	row, err := r.q.GetSubagent(ctx, sourceID)
	if err != nil {
		return false, err
	}
	recordCaseSubagentStatus(ctx, r.exec, row.ID, r.now)
	a, err := caseSubagentStatusAttempt(ctx, r.q, &row, fact.CaseID)
	if err != nil {
		return false, err
	}
	return a.LastStatus == row.Status && a.EndedAt == row.SettledAt.String, nil
}

func (r *caseRepair) message(ctx context.Context, fact *sqlcgen.CaseFact, sourceID string) (bool, error) {
	row, err := r.q.GetCaseAdmission(ctx, sourceID)
	if err != nil {
		return false, err
	}
	recordCaseMessage(ctx, r.exec, &row)
	_, err = r.q.GetCaseAttempt(ctx, "prompted_"+row.ID+"_"+fact.CaseID)
	return err == nil, err
}

func (r *caseRepair) check(ctx context.Context, fact *sqlcgen.CaseFact, sourceID string) (bool, error) {
	preview, err := r.q.GetCaseCheckPreview(ctx, sourceID)
	if err != nil {
		return false, err
	}
	at, err := time.Parse(time.RFC3339Nano, fact.At)
	if err != nil {
		skipCaseBackfillRow(ctx, fact.ID, caseBackfillDataError{err})
		return false, nil
	}
	recordCaseChecks(
		ctx,
		r.exec,
		&heartbeat.FinishRequest{
			InstanceID:   preview.InstanceID,
			OccurrenceID: preview.OccurrenceID,
			Result:       preview.Result,
			Now:          at,
		},
		sqlcgen.AgentInstanceWakeState{TriageSessionID: preview.TriageSessionID},
	)
	_, err = r.q.GetCaseAttempt(ctx, caseCheckPrefix+preview.OccurrenceID+"_"+fact.CaseID)
	return err == nil, err
}

func (r *caseRepair) report(
	ctx context.Context,
	fact *sqlcgen.CaseFact,
	transition, sourceID string,
) (bool, error) {
	report, err := r.q.GetCaseReport(ctx, sourceID)
	if err != nil {
		return false, err
	}
	if err := recoverCaseReport(ctx, r.exec, report, false); err != nil {
		if skipCaseBackfillRow(ctx, report.ID, err) {
			return false, nil
		}
		return false, err
	}
	if transition == caseKindPick {
		return caseReportPicksComplete(ctx, r.q, fact.CaseID, report)
	}
	return caseReportProposalsComplete(ctx, r.q, fact.CaseID, report)
}

func (r *caseRepair) delegation(
	ctx context.Context,
	fact *sqlcgen.CaseFact,
	transition, sourceID string,
) (bool, error) {
	row, err := r.q.GetSubagent(ctx, sourceID)
	if err != nil {
		return false, err
	}
	recordCaseDelegation(ctx, r.exec, &row, caseAdmission{})
	if row.ChildSessionID.Valid {
		recordCaseChild(ctx, r.exec, row.ID, row.ChildSessionID.String, r.now)
	}
	attempts, err := r.q.ListCaseAttempts(ctx, fact.CaseID)
	if err != nil {
		return false, err
	}
	for index := range attempts {
		a := &attempts[index]
		if a.SubagentID == row.ID &&
			(transition != caseTransitionChildLink || a.SessionID == row.ChildSessionID.String) {
			return true, nil
		}
	}
	return false, nil
}

func (r *caseRepair) pullRequest(ctx context.Context, fact *sqlcgen.CaseFact, sourceID string) (bool, error) {
	parts := strings.Split(sourceID, "\n")
	if len(parts) != 3 {
		return false, nil
	}
	row, err := r.q.GetCasePullRequest(
		ctx,
		sqlcgen.GetCasePullRequestParams{WorkspaceID: parts[0], RepoKey: parts[1], Branch: parts[2]},
	)
	if err != nil {
		return false, err
	}
	entry, err := pullRequestEntry(row)
	if err != nil {
		skipCaseBackfillRow(ctx, fact.ID, caseBackfillDataError{err})
		return false, nil
	}
	recordCasePullRequest(ctx, r.exec, entry, r.now)
	outcomes, err := r.q.ListCaseFacts(ctx, fact.CaseID)
	if err != nil {
		return false, err
	}
	for index := range outcomes {
		outcome := &outcomes[index]
		if outcome.Kind == globalDBOutcomeKey && outcome.Url == row.PrUrl && outcome.At >= fact.At {
			return true, nil
		}
	}
	return false, nil
}

func caseReportProposalsComplete(
	ctx context.Context,
	q *sqlcgen.Queries,
	caseID string,
	report sqlcgen.AgentInstanceReport,
) (bool, error) {
	instance, err := q.GetAgentInstance(ctx, report.InstanceID)
	if err != nil {
		return false, err
	}
	var payload struct {
		Proposals []heartbeat.TriageProposal `json:"proposals"`
	}
	if err := json.Unmarshal([]byte(report.Payload), &payload); err != nil {
		return false, err
	}
	found := false
	for index, proposal := range payload.Proposals {
		for _, key := range proposal.ItemKeys {
			parts := strings.SplitN(key, ":", 3)
			if len(parts) != 3 || parts[0] != loopRuntimeSourcePayloadKey {
				continue
			}
			signals, err := caseReportSignals(ctx, q, instance, report.ID, index, parts[1], parts[2])
			if err != nil {
				return false, err
			}
			for _, signal := range signals {
				if signal.CaseID != caseID {
					continue
				}
				count, err := q.CaseFactCount(ctx, "proposed_"+report.ID+"_"+strconv.Itoa(index)+"_"+signal.ID)
				if err != nil || count == 0 {
					return false, err
				}
				found = true
			}
		}
	}
	return found, nil
}

func caseReportPicksComplete(
	ctx context.Context,
	q *sqlcgen.Queries,
	caseID string,
	report sqlcgen.AgentInstanceReport,
) (bool, error) {
	instance, err := q.GetAgentInstance(ctx, report.InstanceID)
	if err != nil {
		return false, err
	}
	var payload struct {
		Proposals []heartbeat.TriageProposal `json:"proposals"`
	}
	if err := json.Unmarshal([]byte(report.Payload), &payload); err != nil {
		return false, err
	}
	picks, err := q.ListCaseReportPicks(ctx, report.ID)
	if err != nil {
		return false, err
	}
	found := false
	for _, pick := range picks {
		index := int(pick.ProposalIndex)
		if index < 0 || index >= len(payload.Proposals) {
			continue
		}
		for _, key := range payload.Proposals[index].ItemKeys {
			parts := strings.SplitN(key, ":", 3)
			if len(parts) != 3 || parts[0] != loopRuntimeSourcePayloadKey {
				continue
			}
			signals, err := caseReportSignals(ctx, q, instance, report.ID, index, parts[1], parts[2])
			if err != nil {
				return false, err
			}
			for _, signal := range signals {
				if signal.CaseID != caseID {
					continue
				}
				count, err := q.CaseAttemptSignalCount(
					ctx,
					sqlcgen.CaseAttemptSignalCountParams{
						AttemptID: "pick_" + report.ID + "_" + strconv.Itoa(index) + "_" + caseID,
						SignalID:  signal.ID,
					},
				)
				if err != nil || count == 0 {
					return false, err
				}
				found = true
			}
		}
	}
	return found, nil
}
