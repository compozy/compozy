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

func (r *CaseRepo) Maintain(ctx context.Context, limit int) error {
	return store.ExecuteWriteOperation(
		ctx,
		r.db,
		"recover case ledger",
		func(ctx context.Context, tx *store.WriteTx) error {
			q := sqlcgen.New(tx)
			position := caseBackfillPosition{Phase: "reports"}
			value, err := q.GetAppMetadata(ctx, caseBackfillKey)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if err == nil {
				if err := json.Unmarshal([]byte(value), &position); err != nil {
					return err
				}
			}
			if position.Phase == "reports" {
				rows, err := q.ListCaseBackfillReports(
					ctx,
					sqlcgen.ListCaseBackfillReportsParams{AfterID: position.After, BatchLimit: int64(limit)},
				)
				if err != nil {
					return err
				}
				for _, row := range rows {
					if !position.Complete || row.CreatedAt >= store.FormatTimestamp(r.now().Add(-48*time.Hour)) {
						if err := recoverCaseReport(
							ctx,
							tx,
							row,
							!position.Complete,
						); err != nil &&
							!skipCaseBackfillRow(ctx, row.ID, err) {
							return err
						}
					}
					position.After = row.ID
				}
				if len(rows) < limit {
					position.Phase, position.After = "subagents", ""
				}
			} else if position.Phase == "subagents" {
				rows, err := q.ListCaseBackfillSubagents(
					ctx,
					sqlcgen.ListCaseBackfillSubagentsParams{AfterID: position.After, BatchLimit: int64(limit)},
				)
				if err != nil {
					return err
				}
				for _, row := range rows {
					recordCaseDelegation(ctx, tx, row, caseAdmission{})
					if row.ChildSessionID.Valid {
						recordCaseChild(ctx, tx, row.ID, row.ChildSessionID.String, r.now())
					}
					position.After = row.ID
				}
				if len(rows) < limit {
					position.Phase, position.After = "messages", ""
				}
			} else if position.Phase == "messages" {
				rows, err := q.ListCaseRecentAdmissions(
					ctx,
					sqlcgen.ListCaseRecentAdmissionsParams{
						CreatedAt:  store.FormatTimestamp(r.now().Add(-48 * time.Hour)),
						AfterID:    position.After,
						BatchLimit: int64(limit),
					},
				)
				if err != nil {
					return err
				}
				for _, row := range rows {
					recordCaseMessage(ctx, tx, row)
					position.After = row.ID
				}
				if len(rows) < limit {
					position.Phase, position.After = "pull_requests", ""
				}
			} else {
				rows, err := q.ListCaseBackfillPullRequests(
					ctx,
					sqlcgen.ListCaseBackfillPullRequestsParams{AfterID: position.After, BatchLimit: int64(limit)},
				)
				if err != nil {
					return err
				}
				for _, row := range rows {
					position.After = row.WorkspaceID + "\n" + row.RepoKey + "\n" + row.Branch
					entry, err := pullRequestEntry(row)
					if err != nil {
						skipCaseBackfillRow(ctx, position.After, caseBackfillDataError{err})
						continue
					}
					recordCasePullRequest(ctx, tx, entry, r.now())
				}
				if len(rows) < limit {
					position.Phase, position.After, position.Complete = "reports", "", true
				}
			}
			encoded, err := json.Marshal(position)
			if err != nil {
				return err
			}
			if err := q.UpsertAppMetadata(
				ctx,
				sqlcgen.UpsertAppMetadataParams{
					Key:       caseBackfillKey,
					Value:     string(encoded),
					UpdatedAt: store.FormatTimestamp(r.now()),
				},
			); err != nil {
				return err
			}
			return repairCaseFacts(ctx, tx, limit, r.now())
		},
	)
}

func recoverCaseReport(
	ctx context.Context,
	exec globalSQLExecutor,
	report sqlcgen.AgentInstanceReport,
	backfill bool,
) error {
	q := sqlcgen.New(exec)
	instance, err := q.GetAgentInstance(ctx, report.InstanceID)
	if errors.Is(err, sql.ErrNoRows) {
		return caseBackfillDataError{err}
	}
	if err != nil {
		return err
	}
	var payload struct {
		Proposals []heartbeat.TriageProposal       `json:"proposals"`
		Source    *heartbeat.AutomationEventSource `json:"source"`
	}
	if err := json.Unmarshal([]byte(report.Payload), &payload); err != nil {
		return caseBackfillDataError{err}
	}
	at, err := time.Parse(time.RFC3339Nano, report.CreatedAt)
	if err != nil {
		return caseBackfillDataError{err}
	}
	for _, proposal := range payload.Proposals {
		sources := proposal.Sources
		if len(sources) == 0 && payload.Source != nil {
			sources = []heartbeat.AutomationEventSource{*payload.Source}
		}
		for _, source := range sources {
			if source.SourceID == "" || source.ItemKey == "" {
				continue
			}
			alias := sqlcgen.GetCaseAliasParams{
				ProfileID:   instance.ProfileID,
				WorkspaceID: instance.WorkspaceID,
				OriginKind:  "heartbeat_source",
				SourceID:    source.SourceID,
				SourceRef:   source.SourceRef,
				KeyKind:     "signal_key",
				Key:         source.ItemKey,
			}
			_, err := q.GetCaseAlias(ctx, alias)
			if err == nil {
				continue
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			caseID := ""
			caseSavepoint(ctx, exec, "proposal", &caseID, report.ID, at, func() error {
				var err error
				caseID, err = recordCaseSighting(
					ctx,
					q,
					cases.Origin{
						Kind:          "heartbeat_source",
						Label:         source.SourceID,
						ProfileID:     instance.ProfileID,
						WorkspaceID:   instance.WorkspaceID,
						SourceID:      source.SourceID,
						SourceRef:     source.SourceRef,
						AgentInstance: instance.ID,
					},
					cases.SignalSighting{
						Key:     source.ItemKey,
						Title:   proposal.Title,
						Summary: source.Summary,
						URL:     source.URL,
					},
					at,
				)
				if err != nil {
					return err
				}
				if backfill {
					return q.MarkCaseBackfilled(ctx, caseID)
				}
				return nil
			})
		}
	}
	occurrence := strings.TrimPrefix(report.SourceKey, "occ:")
	wake := sqlcgen.AgentInstanceWakeState{OccurrenceID: occurrence}
	preview, err := q.GetCaseCheckPreview(ctx, occurrence)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil {
		wake.TriageSessionID = preview.TriageSessionID
	}
	recordCaseFinish(
		ctx,
		exec,
		&heartbeat.FinishRequest{
			InstanceID:   instance.ID,
			OccurrenceID: occurrence,
			Now:          at,
			Report:       &agentinstance.ReportInput{},
		},
		wake,
	)
	picks, err := q.ListCaseReportPicks(ctx, report.ID)
	if err != nil {
		return err
	}
	for _, pick := range picks {
		index := int(pick.ProposalIndex)
		if index < 0 || index >= len(payload.Proposals) {
			continue
		}
		proposal := payload.Proposals[index]
		pickedAt, err := time.Parse(time.RFC3339Nano, pick.PickedAt)
		if err != nil {
			skipCaseBackfillRow(ctx, report.ID, caseBackfillDataError{err})
			continue
		}
		recordCasePick(
			ctx,
			exec,
			agentinstance.PickRequest{InstanceID: instance.ID, ReportID: report.ID, ProposalIndex: index},
			agentinstance.ProposalPayload{Title: proposal.Title, Body: proposal.Body, ItemKeys: proposal.ItemKeys},
			pick.TargetSessionID,
			pick.QueueEntryID.String,
			pickedAt,
		)
	}
	return nil
}
