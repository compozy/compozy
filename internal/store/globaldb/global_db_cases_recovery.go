package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const caseBackfillKey = "cases.backfill.v1"

type caseBackfillPosition struct {
	Phase    string `json:"phase"`
	After    string `json:"after"`
	Complete bool   `json:"complete"`
}

type caseBackfillDataError struct{ error }

func skipCaseBackfillRow(ctx context.Context, id string, err error) bool {
	if _, ok := errors.AsType[caseBackfillDataError](err); !ok {
		return false
	}
	slog.WarnContext(ctx, "case backfill skipped invalid row", "row_id", id, "error", err)
	return true
}

// isolateCaseRow runs one recovery row in its own savepoint. A row that fails is undone, logged and skipped, so
// it cannot hold back the rows after it. A failure of the database itself is returned and nothing is skipped.
func isolateCaseRow(ctx context.Context, exec globalSQLExecutor, id string, write func() error) error {
	if _, err := exec.ExecContext(ctx, "SAVEPOINT case_recovery_row"); err != nil {
		return err
	}
	err := write()
	if err != nil {
		if _, rollbackErr := exec.ExecContext(ctx, "ROLLBACK TO SAVEPOINT case_recovery_row"); rollbackErr != nil {
			return errors.Join(err, rollbackErr)
		}
	}
	if _, releaseErr := exec.ExecContext(ctx, "RELEASE SAVEPOINT case_recovery_row"); releaseErr != nil {
		return errors.Join(err, releaseErr)
	}
	if err == nil {
		return nil
	}
	if ctx.Err() != nil || store.IsStorageUnavailable(err) ||
		errors.Is(err, sql.ErrConnDone) || errors.Is(err, sql.ErrTxDone) {
		return err
	}
	slog.WarnContext(ctx, "case recovery skipped a failing row", "row_id", id, "error", err)
	return nil
}

func (r *CaseRepo) Maintain(ctx context.Context, limit int) error {
	return store.ExecuteWriteOperation(
		ctx,
		r.db,
		"recover case ledger",
		func(ctx context.Context, tx *store.WriteTx) error {
			q := sqlcgen.New(tx)
			position, err := loadCaseBackfillPosition(ctx, q)
			if err != nil {
				return err
			}
			backfill := &caseBackfill{tx: tx, q: q, position: &position, limit: limit, now: r.now}
			if err := backfill.step(ctx); err != nil {
				return err
			}
			if err := r.saveCaseBackfillPosition(ctx, q, position); err != nil {
				return err
			}
			return repairCaseFacts(ctx, tx, limit, r.now())
		},
	)
}

func loadCaseBackfillPosition(ctx context.Context, q *sqlcgen.Queries) (caseBackfillPosition, error) {
	position := caseBackfillPosition{Phase: caseBackfillReports}
	value, err := q.GetAppMetadata(ctx, caseBackfillKey)
	if errors.Is(err, sql.ErrNoRows) {
		return position, nil
	}
	if err != nil {
		return position, err
	}
	err = json.Unmarshal([]byte(value), &position)
	return position, err
}

func (r *CaseRepo) saveCaseBackfillPosition(
	ctx context.Context,
	q *sqlcgen.Queries,
	position caseBackfillPosition,
) error {
	encoded, err := json.Marshal(position)
	if err != nil {
		return err
	}
	return q.UpsertAppMetadata(
		ctx,
		sqlcgen.UpsertAppMetadataParams{
			Key:       caseBackfillKey,
			Value:     string(encoded),
			UpdatedAt: store.FormatTimestamp(r.now()),
		},
	)
}

// caseBackfill advances one bounded batch of one backfill phase.
type caseBackfill struct {
	tx       *store.WriteTx
	q        *sqlcgen.Queries
	position *caseBackfillPosition
	limit    int
	now      func() time.Time
}

func (b *caseBackfill) step(ctx context.Context) error {
	switch b.position.Phase {
	case caseBackfillReports:
		return b.reports(ctx)
	case "subagents":
		return b.subagents(ctx)
	case "messages":
		return b.messages(ctx)
	default:
		return b.pullRequests(ctx)
	}
}

// advance moves to the next phase once the batch came back short.
func (b *caseBackfill) advance(count int, next string) {
	if count < b.limit {
		b.position.Phase, b.position.After = next, ""
	}
}

func (b *caseBackfill) reports(ctx context.Context) error {
	rows, err := b.q.ListCaseBackfillReports(
		ctx,
		sqlcgen.ListCaseBackfillReportsParams{AfterID: b.position.After, BatchLimit: int64(b.limit)},
	)
	if err != nil {
		return err
	}
	for index := range rows {
		row := &rows[index]
		if !b.position.Complete || row.CreatedAt >= store.FormatTimestamp(b.now().Add(-48*time.Hour)) {
			if err := isolateCaseRow(ctx, b.tx, row.ID, func() error {
				return recoverCaseReport(ctx, b.tx, *row, !b.position.Complete)
			}); err != nil {
				return err
			}
		}
		b.position.After = row.ID
	}
	b.advance(len(rows), "subagents")
	return nil
}

func (b *caseBackfill) subagents(ctx context.Context) error {
	rows, err := b.q.ListCaseBackfillSubagents(
		ctx,
		sqlcgen.ListCaseBackfillSubagentsParams{AfterID: b.position.After, BatchLimit: int64(b.limit)},
	)
	if err != nil {
		return err
	}
	for index := range rows {
		row := &rows[index]
		if !b.position.Complete || row.CreatedAt >= store.FormatTimestamp(b.now().Add(-48*time.Hour)) {
			// A delegation that named its signals, or whose write failed, already has its cases. The
			// subagent row has no names, so an inference here would add the cases that the caller left out.
			settled, err := b.q.CaseDelegationSettled(ctx, row.ID)
			if err != nil {
				return err
			}
			if !settled {
				recordCaseDelegation(ctx, b.tx, row, caseAdmission{})
			}
		}
		if row.ChildSessionID.Valid {
			recordCaseChild(ctx, b.tx, row.ID, row.ChildSessionID.String, b.now())
		}
		b.position.After = row.ID
	}
	b.advance(len(rows), "messages")
	return nil
}

func (b *caseBackfill) messages(ctx context.Context) error {
	rows, err := b.q.ListCaseRecentAdmissions(
		ctx,
		sqlcgen.ListCaseRecentAdmissionsParams{
			CreatedAt:  store.FormatTimestamp(b.now().Add(-48 * time.Hour)),
			AfterID:    b.position.After,
			BatchLimit: int64(b.limit),
		},
	)
	if err != nil {
		return err
	}
	for index := range rows {
		recordCaseMessage(ctx, b.tx, &rows[index])
		b.position.After = rows[index].ID
	}
	b.advance(len(rows), "pull_requests")
	return nil
}

func (b *caseBackfill) pullRequests(ctx context.Context) error {
	rows, err := b.q.ListCaseBackfillPullRequests(
		ctx,
		sqlcgen.ListCaseBackfillPullRequestsParams{AfterID: b.position.After, BatchLimit: int64(b.limit)},
	)
	if err != nil {
		return err
	}
	for index := range rows {
		row := &rows[index]
		b.position.After = row.WorkspaceID + "\n" + row.RepoKey + "\n" + row.Branch
		entry, err := pullRequestEntry(*row)
		if err != nil {
			skipCaseBackfillRow(ctx, b.position.After, caseBackfillDataError{err})
			continue
		}
		recordCasePullRequest(ctx, b.tx, entry, b.now())
	}
	if len(rows) < b.limit {
		b.position.Phase, b.position.After, b.position.Complete = caseBackfillReports, "", true
	}
	return nil
}

// caseReportRecovery rebuilds what one triage report should have written.
type caseReportRecovery struct {
	exec     globalSQLExecutor
	q        *sqlcgen.Queries
	instance sqlcgen.AgentInstance
	report   *sqlcgen.AgentInstanceReport
	payload  caseReportPayload
	at       time.Time
}

type caseReportPayload struct {
	Proposals []heartbeat.TriageProposal       `json:"proposals"`
	Source    *heartbeat.AutomationEventSource `json:"source"`
}

func recoverCaseReport(
	ctx context.Context,
	exec globalSQLExecutor,
	report sqlcgen.AgentInstanceReport,
	backfill bool,
) error {
	r := &caseReportRecovery{exec: exec, q: sqlcgen.New(exec), report: &report}
	if err := r.decode(ctx); err != nil {
		return err
	}
	if err := r.sightings(ctx, backfill); err != nil {
		return err
	}
	if err := r.finish(ctx); err != nil {
		return err
	}
	return r.picks(ctx)
}

func (r *caseReportRecovery) decode(ctx context.Context) error {
	var err error
	r.instance, err = r.q.GetAgentInstance(ctx, r.report.InstanceID)
	if errors.Is(err, sql.ErrNoRows) {
		return caseBackfillDataError{err}
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(r.report.Payload), &r.payload); err != nil {
		return caseBackfillDataError{err}
	}
	r.at, err = time.Parse(time.RFC3339Nano, r.report.CreatedAt)
	if err != nil {
		return caseBackfillDataError{err}
	}
	return nil
}

func (r *caseReportRecovery) sightings(ctx context.Context, backfill bool) error {
	for index := range r.payload.Proposals {
		proposal := &r.payload.Proposals[index]
		sources := proposal.Sources
		if len(sources) == 0 && r.payload.Source != nil {
			sources = []heartbeat.AutomationEventSource{*r.payload.Source}
		}
		for _, source := range sources {
			if source.SourceID == "" || source.ItemKey == "" {
				continue
			}
			if err := r.sighting(ctx, proposal.Title, source, backfill); err != nil {
				return err
			}
		}
	}
	return nil
}

// sighting records a source item that has no case yet.
func (r *caseReportRecovery) sighting(
	ctx context.Context,
	title string,
	source heartbeat.AutomationEventSource,
	backfill bool,
) error {
	_, err := r.q.GetCaseAlias(ctx, sqlcgen.GetCaseAliasParams{
		ProfileID:   r.instance.ProfileID,
		WorkspaceID: r.instance.WorkspaceID,
		OriginKind:  caseOriginHeartbeatSource,
		SourceID:    source.SourceID,
		SourceRef:   source.SourceRef,
		KeyKind:     caseSignalKeyField,
		Key:         source.ItemKey,
	})
	if err == nil {
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	caseID := ""
	caseSavepoint(ctx, r.exec, instanceReportProposal, &caseID, r.report.ID, r.at, func() error {
		var err error
		caseID, err = recordCaseSighting(
			ctx,
			r.q,
			cases.Origin{
				Kind:          caseOriginHeartbeatSource,
				Label:         source.SourceID,
				ProfileID:     r.instance.ProfileID,
				WorkspaceID:   r.instance.WorkspaceID,
				SourceID:      source.SourceID,
				SourceRef:     source.SourceRef,
				AgentInstance: r.instance.ID,
			},
			cases.SignalSighting{Key: source.ItemKey, Title: title, Summary: source.Summary, URL: source.URL},
			r.at,
		)
		if err != nil || !backfill {
			return err
		}
		return r.q.MarkCaseBackfilled(ctx, caseID)
	})
	return nil
}

func (r *caseReportRecovery) finish(ctx context.Context) error {
	occurrence := strings.TrimPrefix(r.report.SourceKey, "occ:")
	wake := sqlcgen.AgentInstanceWakeState{OccurrenceID: occurrence}
	preview, err := r.q.GetCaseCheckPreview(ctx, occurrence)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil {
		wake.TriageSessionID = preview.TriageSessionID
	}
	recordCaseFinish(
		ctx,
		r.exec,
		&heartbeat.FinishRequest{
			InstanceID:   r.instance.ID,
			OccurrenceID: occurrence,
			Now:          r.at,
			Report:       &agentinstance.ReportInput{},
		},
		wake,
	)
	return nil
}

func (r *caseReportRecovery) picks(ctx context.Context) error {
	picks, err := r.q.ListCaseReportPicks(ctx, r.report.ID)
	if err != nil {
		return err
	}
	for i := range picks {
		pick := &picks[i]
		index := int(pick.ProposalIndex)
		if index < 0 || index >= len(r.payload.Proposals) {
			continue
		}
		proposal := &r.payload.Proposals[index]
		pickedAt, err := time.Parse(time.RFC3339Nano, pick.PickedAt)
		if err != nil {
			skipCaseBackfillRow(ctx, r.report.ID, caseBackfillDataError{err})
			continue
		}
		recordCasePick(
			ctx,
			r.exec,
			agentinstance.PickRequest{InstanceID: r.instance.ID, ReportID: r.report.ID, ProposalIndex: index},
			agentinstance.ProposalPayload{Title: proposal.Title, Body: proposal.Body, ItemKeys: proposal.ItemKeys},
			pick.TargetSessionID,
			pick.QueueEntryID.String,
			pickedAt,
		)
	}
	return nil
}
