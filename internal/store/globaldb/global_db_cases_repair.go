package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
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

// Session deletion must replay the session's open gaps before deleting their sources.
func repairSessionCaseFacts(ctx context.Context, exec globalSQLExecutor, sessionID string, now time.Time) error {
	q := sqlcgen.New(exec)
	facts, err := q.ListCaseMissingFacts(ctx, sqlcgen.ListCaseMissingFactsParams{
		SessionID: sessionID, BatchLimit: -1,
	})
	if err != nil {
		return err
	}
	repair := caseRepair{exec: exec, q: q, now: now}
	for index := range facts {
		fact := &facts[index]
		if err := isolateCaseRow(ctx, exec, fact.ID, func() error { return repair.repair(ctx, fact) }); err != nil {
			return err
		}
	}
	return nil
}

type caseRepairCursor struct {
	At string `json:"at"`
	ID string `json:"id"`
}

func loadCaseRepairCursor(ctx context.Context, q *sqlcgen.Queries) (caseRepairCursor, error) {
	cursor := caseRepairCursor{}
	value, err := q.GetAppMetadata(ctx, caseRepairCursorKey)
	if errors.Is(err, sql.ErrNoRows) {
		return cursor, nil
	}
	if err != nil {
		return cursor, err
	}
	err = json.Unmarshal([]byte(value), &cursor)
	return cursor, err
}

func (r *CaseRepo) repairCaseBatch(ctx context.Context, limit int, now time.Time) error {
	cursor, err := loadCaseRepairCursor(ctx, r.readQueries)
	if err != nil {
		return fmt.Errorf("load case repair cursor: %w", err)
	}
	facts, err := listCaseRepairBatch(ctx, r.readQueries, cursor, limit)
	if err != nil {
		return fmt.Errorf("list facts for case repair: %w", err)
	}
	for _, fact := range facts {
		next := caseRepairCursor{At: fact.At, ID: fact.ID}
		if err := r.repairCaseStep(ctx, cursor, next, now); err != nil {
			return err
		}
		cursor = next
	}
	return nil
}

// Wrap to retry open gaps without keeping newer gaps behind a failing row.
func listCaseRepairBatch(
	ctx context.Context, q *sqlcgen.Queries, cursor caseRepairCursor, limit int,
) ([]sqlcgen.CaseFact, error) {
	params := sqlcgen.ListCaseMissingFactsParams{
		SessionID: "", AfterAt: cursor.At, AfterID: cursor.ID, BatchLimit: int64(limit),
	}
	facts, err := q.ListCaseMissingFacts(ctx, params)
	if err != nil || cursor.ID == "" || len(facts) >= limit {
		return facts, err
	}
	listed := make(map[string]bool, len(facts))
	for index := range facts {
		listed[facts[index].ID] = true
	}
	params.AfterAt, params.AfterID, params.BatchLimit = "", "", int64(limit-len(facts))
	first, err := q.ListCaseMissingFacts(ctx, params)
	if err != nil {
		return nil, err
	}
	for index := range first {
		if !listed[first[index].ID] {
			facts = append(facts, first[index])
		}
	}
	return facts, nil
}

func (r *CaseRepo) repairCaseStep(ctx context.Context, before, next caseRepairCursor, now time.Time) error {
	return store.ExecuteWriteOperation(
		ctx,
		r.db,
		"recover case ledger",
		func(ctx context.Context, tx *store.WriteTx) error {
			q := sqlcgen.New(tx)
			current, err := loadCaseRepairCursor(ctx, q)
			if err != nil {
				return err
			}
			if current != before {
				return errCaseRecoveryPositionMoved
			}
			fact, err := q.GetOpenCaseMissingFact(ctx, next.ID)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if err == nil {
				repair := caseRepair{exec: tx, q: q, now: now}
				if err := isolateCaseRow(
					ctx,
					tx,
					fact.ID,
					func() error { return repair.repair(ctx, &fact) },
				); err != nil {
					return err
				}
			}
			encoded, err := json.Marshal(next)
			if err != nil {
				return err
			}
			return q.UpsertAppMetadata(ctx, sqlcgen.UpsertAppMetadataParams{
				Key: caseRepairCursorKey, Value: string(encoded), UpdatedAt: store.FormatTimestamp(now),
			})
		},
	)
}

// A source can disappear between discovery and replay. Keep its gap open.
func caseRepairSourceError(ctx context.Context, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		noteCaseReplayUnreadable(ctx)
	}
	return err
}

// repair replays one fact and closes it: repaired when the ledger now holds the write, not applicable when
// nothing failed and there is nothing left to write. A fact that failed again stays open.
func (r *caseRepair) repair(ctx context.Context, fact *sqlcgen.CaseFact) error {
	replayCtx, trace := withCaseReplayTrace(ctx)
	var detail caseMissingDetail
	if err := json.Unmarshal([]byte(fact.Detail), &detail); err != nil {
		skipCaseBackfillRow(ctx, fact.ID, caseBackfillDataError{err})
		return nil
	}
	repaired, err := r.replay(replayCtx, fact, detail)
	if err != nil {
		return err
	}
	// A moved link can become eligible again. Keep the gap until its outcome exists.
	if trace.writeFailed(detail.key(fact)) ||
		!repaired && (trace.unreadable || detail.Transition == caseKindPullRequest) {
		return nil
	}
	return r.closeFact(ctx, fact, !repaired)
}

type caseMissingDetail struct {
	Transition      string   `json:"transition"`
	SourceID        string   `json:"source_id"`
	OriginOnly      bool     `json:"origin_only,omitzero"`
	SignalKeys      []string `json:"signal_keys,omitempty"`
	PriorSubagentID string   `json:"prior_subagent_id,omitempty"`
}

func (d caseMissingDetail) key(fact *sqlcgen.CaseFact) caseWriteKey {
	key := caseWriteKey{caseID: fact.CaseID, transition: d.Transition, sourceID: d.SourceID}
	if d.Transition == caseKindPullRequest {
		key.attemptID, key.prURL, key.originOnly = fact.AttemptID.String, fact.Url, d.OriginOnly
	}
	return key
}

// replay repeats one missing write and reports whether the ledger now holds it.
func (r *caseRepair) replay(
	ctx context.Context,
	fact *sqlcgen.CaseFact,
	detail caseMissingDetail,
) (bool, error) {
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
		repaired, err = r.delegation(ctx, fact, detail)
	case caseKindPullRequest:
		repaired, err = r.pullRequest(ctx, fact, detail.key(fact))
	}
	// A replay can find no remaining work for this case.
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return repaired, err
}

func (r *caseRepair) closeFact(ctx context.Context, fact *sqlcgen.CaseFact, notApplicable bool) error {
	detail, err := json.Marshal(struct {
		MissingID     string `json:"missing_id"`
		NotApplicable bool   `json:"not_applicable,omitempty"`
	}{fact.ID, notApplicable})
	if err != nil {
		return err
	}
	if err := r.q.InsertCaseFact(
		ctx,
		sqlcgen.InsertCaseFactParams{
			ID:     caseRepairedPrefix + fact.ID,
			CaseID: fact.CaseID,
			Kind:   caseFactWriteRepaired,
			At:     store.FormatTimestamp(r.now),
			Detail: string(detail),
		},
	); err != nil {
		return err
	}
	// The close is no work, so the case keeps the time of its last update. A replay that writes moves it.
	return r.q.MarkCaseDirty(ctx, sqlcgen.MarkCaseDirtyParams{ID: fact.CaseID, UpdatedAt: ""})
}

func (r *caseRepair) subagentStatus(ctx context.Context, fact *sqlcgen.CaseFact, sourceID string) (bool, error) {
	row, err := r.q.GetSubagent(ctx, sourceID)
	if err != nil {
		return false, caseRepairSourceError(ctx, err)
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
		return false, caseRepairSourceError(ctx, err)
	}
	replayCaseMessage(ctx, r.exec, &row, r.now)
	_, err = r.q.GetCaseAttempt(ctx, "prompted_"+row.ID+"_"+fact.CaseID)
	return err == nil, err
}

func (r *caseRepair) check(ctx context.Context, fact *sqlcgen.CaseFact, sourceID string) (bool, error) {
	preview, err := r.q.GetCaseCheckPreview(ctx, sourceID)
	if err != nil {
		return false, caseRepairSourceError(ctx, err)
	}
	at, err := time.Parse(time.RFC3339Nano, fact.At)
	if err != nil {
		noteCaseReplayUnreadable(ctx)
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
		return false, caseRepairSourceError(ctx, err)
	}
	if err := recoverCaseReport(ctx, r.exec, report, false); err != nil {
		if skipCaseBackfillRow(ctx, report.ID, err) {
			noteCaseReplayUnreadable(ctx)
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
	detail caseMissingDetail,
) (bool, error) {
	row, err := r.q.GetSubagent(ctx, detail.SourceID)
	if err != nil {
		return false, caseRepairSourceError(ctx, err)
	}
	recordCaseDelegation(ctx, r.exec, &row, caseAdmission{
		PriorSubagentID: detail.PriorSubagentID, SignalKeys: detail.SignalKeys, OnlyCase: fact.CaseID,
	})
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
			(detail.Transition != caseTransitionChildLink || a.SessionID == row.ChildSessionID.String) {
			return true, nil
		}
	}
	return false, nil
}

func (r *caseRepair) pullRequest(ctx context.Context, fact *sqlcgen.CaseFact, key caseWriteKey) (bool, error) {
	parts := strings.Split(key.sourceID, "\n")
	if len(parts) != 3 {
		return false, nil
	}
	row, err := r.q.GetCasePullRequest(
		ctx,
		sqlcgen.GetCasePullRequestParams{WorkspaceID: parts[0], RepoKey: parts[1], Branch: parts[2]},
	)
	if err != nil {
		return false, caseRepairSourceError(ctx, err)
	}
	for _, written := range replayCasePullRequests(ctx, r.exec, row, r.now) {
		// Older markers identify the shared branch observation only.
		if key.attemptID == "" {
			if written.caseID != key.caseID || written.prURL != row.PrUrl {
				continue
			}
		} else if written != key {
			continue
		}
		outcome, err := r.q.GetLatestCasePullRequestFact(ctx, sqlcgen.GetLatestCasePullRequestFactParams{
			AttemptID: sql.NullString{String: written.attemptID, Valid: true}, Url: written.prURL,
		})
		if err != nil {
			return false, err
		}
		if outcome.CaseID == key.caseID && outcome.At >= fact.At {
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
