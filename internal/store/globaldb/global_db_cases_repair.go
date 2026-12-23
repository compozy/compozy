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

func repairCaseFacts(
	ctx context.Context,
	exec globalSQLExecutor,
	limit int,
	now time.Time,
	sessionIDs ...string,
) error {
	q := sqlcgen.New(exec)
	sessionID := ""
	if len(sessionIDs) > 0 {
		sessionID = sessionIDs[0]
	}
	facts, err := q.ListCaseMissingFacts(
		ctx,
		sqlcgen.ListCaseMissingFactsParams{BatchLimit: int64(limit), SessionID: sessionID},
	)
	if err != nil {
		return err
	}
	for _, fact := range facts {
		var detail struct {
			Transition string `json:"transition"`
			SourceID   string `json:"source_id"`
		}
		if err := json.Unmarshal([]byte(fact.Detail), &detail); err != nil {
			skipCaseBackfillRow(ctx, fact.ID, caseBackfillDataError{err})
			continue
		}
		repaired := false
		switch detail.Transition {
		case "subagent_status":
			row, err := q.GetSubagent(ctx, detail.SourceID)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			recordCaseSubagentStatus(ctx, exec, row.ID, now)
			a, err := caseSubagentStatusAttempt(ctx, q, row, fact.CaseID)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			repaired = err == nil && a.LastStatus == row.Status && a.EndedAt == row.SettledAt.String
		case "message":
			row, err := q.GetCaseAdmission(ctx, detail.SourceID)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			recordCaseMessage(ctx, exec, row)
			_, err = q.GetCaseAttempt(ctx, "prompted_"+row.ID+"_"+fact.CaseID)
			repaired = err == nil
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		case "check":
			preview, err := q.GetCaseCheckPreview(ctx, detail.SourceID)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			at, err := time.Parse(time.RFC3339Nano, fact.At)
			if err != nil {
				skipCaseBackfillRow(ctx, fact.ID, caseBackfillDataError{err})
				continue
			}
			recordCaseChecks(
				ctx,
				exec,
				&heartbeat.FinishRequest{
					InstanceID:   preview.InstanceID,
					OccurrenceID: preview.OccurrenceID,
					Result:       preview.Result,
					Now:          at,
				},
				sqlcgen.AgentInstanceWakeState{
					TriageSessionID: preview.TriageSessionID,
				},
			)
			_, err = q.GetCaseAttempt(ctx, "check_"+preview.OccurrenceID+"_"+fact.CaseID)
			repaired = err == nil
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		case "proposal", "pick":
			report, err := q.GetCaseReport(ctx, detail.SourceID)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			if err := recoverCaseReport(ctx, exec, report, false); err != nil {
				if skipCaseBackfillRow(ctx, report.ID, err) {
					continue
				}
				return err
			}
			if detail.Transition == "pick" {
				repaired, err = caseReportPicksComplete(ctx, q, fact.CaseID, report)
				if err != nil {
					return err
				}
				break
			}
			repaired, err = caseReportProposalsComplete(ctx, q, fact.CaseID, report)
			if err != nil {
				return err
			}
		case "delegation", "child_link":
			row, err := q.GetSubagent(ctx, detail.SourceID)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			recordCaseDelegation(ctx, exec, row, caseAdmission{})
			if row.ChildSessionID.Valid {
				recordCaseChild(ctx, exec, row.ID, row.ChildSessionID.String, now)
			}
			attempts, err := q.ListCaseAttempts(ctx, fact.CaseID)
			if err != nil {
				return err
			}
			for _, a := range attempts {
				if a.SubagentID == row.ID &&
					(detail.Transition != "child_link" || a.SessionID == row.ChildSessionID.String) {
					repaired = true
				}
			}
		case "pull_request":
			parts := strings.Split(detail.SourceID, "\n")
			if len(parts) != 3 {
				continue
			}
			row, err := q.GetCasePullRequest(
				ctx,
				sqlcgen.GetCasePullRequestParams{WorkspaceID: parts[0], RepoKey: parts[1], Branch: parts[2]},
			)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			entry, err := pullRequestEntry(row)
			if err != nil {
				skipCaseBackfillRow(ctx, fact.ID, caseBackfillDataError{err})
				continue
			}
			recordCasePullRequest(ctx, exec, entry, now)
			outcomes, err := q.ListCaseFacts(ctx, fact.CaseID)
			if err != nil {
				return err
			}
			for _, outcome := range outcomes {
				if outcome.Kind == "outcome" && outcome.Url == row.PrUrl && outcome.At >= fact.At {
					repaired = true
				}
			}
		}
		if repaired {
			detail, err := json.Marshal(struct {
				MissingID string `json:"missing_id"`
			}{fact.ID})
			if err != nil {
				return err
			}
			if err := q.InsertCaseFact(
				ctx,
				sqlcgen.InsertCaseFactParams{
					ID:     "repaired_" + fact.ID,
					CaseID: fact.CaseID,
					Kind:   "write_repaired",
					At:     store.FormatTimestamp(now),
					Detail: string(detail),
				},
			); err != nil {
				return err
			}
			if err := q.MarkCaseDirty(
				ctx,
				sqlcgen.MarkCaseDirtyParams{ID: fact.CaseID, UpdatedAt: store.FormatTimestamp(now)},
			); err != nil {
				return err
			}
		}
	}
	return nil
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
			if len(parts) != 3 || parts[0] != "source" {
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
			if len(parts) != 3 || parts[0] != "source" {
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
