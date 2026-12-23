package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func recordCasePick(
	ctx context.Context,
	exec globalSQLExecutor,
	req agentinstance.PickRequest,
	p agentinstance.ProposalPayload,
	target, queueID string,
	now time.Time,
) {
	q := sqlcgen.New(exec)
	instance, err := q.GetAgentInstance(ctx, req.InstanceID)
	if err != nil {
		slog.WarnContext(ctx, "case ledger write failed", "transition", "pick", "error", err)
		return
	}
	for _, key := range p.ItemKeys {
		parts := strings.SplitN(key, ":", 3)
		if len(parts) != 3 || parts[0] != "source" {
			continue
		}
		signals, err := caseReportSignals(ctx, q, instance, req.ReportID, req.ProposalIndex, parts[1], parts[2])
		if err != nil {
			slog.WarnContext(ctx, "case ledger write failed", "transition", "pick", "error", err)
			continue
		}
		for _, signal := range signals {
			caseID := signal.CaseID
			caseSavepoint(ctx, exec, "pick", &caseID, req.ReportID, now, func() error {
				id := "pick_" + req.ReportID + "_" + strconv.Itoa(req.ProposalIndex) + "_" + caseID
				count, err := q.CaseAttemptSignalCount(
					ctx,
					sqlcgen.CaseAttemptSignalCountParams{AttemptID: id, SignalID: signal.ID},
				)
				if err != nil || count > 0 {
					return err
				}
				report, err := q.GetCaseReport(ctx, req.ReportID)
				if err != nil {
					return err
				}
				var callerID sql.NullString
				caller, err := q.GetCaseAttempt(ctx, "check_"+strings.TrimPrefix(report.SourceKey, "occ:")+"_"+caseID)
				if err == nil {
					callerID = sql.NullString{String: caller.ID, Valid: true}
				} else if !errors.Is(err, sql.ErrNoRows) {
					return err
				}
				if err := q.InsertCaseAttempt(
					ctx,
					sqlcgen.InsertCaseAttemptParams{
						ID:              id,
						CaseID:          caseID,
						Kind:            "pick",
						CallerAttemptID: callerID,
						CallerSessionID: caller.SessionID,
						SessionID:       target,
						ProfileID:       instance.ProfileID,
						WorkspaceID:     instance.WorkspaceID,
						ReportID:        req.ReportID,
						ProposalIndex:   strconv.Itoa(req.ProposalIndex),
						AdmissionID:     queueID,
						AgentName:       instance.AgentName,
						Title:           p.Title,
						LastStatus:      "queued",
						StartedAt:       store.FormatTimestamp(now),
					},
				); err != nil {
					return err
				}
				if err := q.InsertCaseAttemptSignal(
					ctx,
					sqlcgen.InsertCaseAttemptSignalParams{
						AttemptID: id,
						SignalID:  signal.ID,
						Evidence:  "recorded",
						Rule:      "picked_turn",
					},
				); err != nil {
					return err
				}
				return q.MarkCaseDirty(
					ctx,
					sqlcgen.MarkCaseDirtyParams{ID: caseID, UpdatedAt: store.FormatTimestamp(now)},
				)
			})
		}
	}
}

func recordCaseFinish(
	ctx context.Context,
	exec globalSQLExecutor,
	req *heartbeat.FinishRequest,
	wake sqlcgen.AgentInstanceWakeState,
) {
	recordCaseChecks(ctx, exec, req, wake)
	if req.Report == nil {
		return
	}
	q := sqlcgen.New(exec)
	report, err := q.GetAgentInstanceReportBySource(
		ctx,
		sqlcgen.GetAgentInstanceReportBySourceParams{InstanceID: req.InstanceID, SourceKey: "occ:" + req.OccurrenceID},
	)
	if err != nil {
		slog.WarnContext(ctx, "case ledger write failed", "transition", "proposal", "error", err)
		return
	}
	instance, err := q.GetAgentInstance(ctx, req.InstanceID)
	if err != nil {
		slog.WarnContext(ctx, "case ledger write failed", "transition", "proposal", "error", err)
		return
	}
	var payload struct {
		Proposals []heartbeat.TriageProposal `json:"proposals"`
	}
	if err = json.Unmarshal([]byte(report.Payload), &payload); err != nil {
		slog.WarnContext(ctx, "case ledger write failed", "transition", "proposal", "error", err)
		return
	}
	for index, proposal := range payload.Proposals {
		for _, key := range proposal.ItemKeys {
			parts := strings.SplitN(key, ":", 3)
			if len(parts) != 3 || parts[0] != "source" {
				continue
			}
			signals, err := caseReportSignals(ctx, q, instance, report.ID, index, parts[1], parts[2])
			if err != nil {
				slog.WarnContext(ctx, "case ledger write failed", "transition", "proposal", "error", err)
				continue
			}
			for _, signal := range signals {
				caseID := signal.CaseID
				caseSavepoint(ctx, exec, "proposal", &caseID, report.ID, req.Now, func() error {
					id := "check_" + req.OccurrenceID + "_" + caseID
					factID := "proposed_" + report.ID + "_" + strconv.Itoa(index) + "_" + signal.ID
					count, err := q.CaseFactCount(ctx, factID)
					if err != nil || count > 0 {
						return err
					}
					if err := q.InsertCaseAttempt(
						ctx,
						sqlcgen.InsertCaseAttemptParams{
							ID:          id,
							CaseID:      caseID,
							Kind:        "check",
							SessionID:   wake.TriageSessionID,
							ProfileID:   instance.ProfileID,
							WorkspaceID: instance.WorkspaceID,
							ReportID:    report.ID,
							AgentName:   instance.AgentName,
							Title:       proposal.Title,
							LastStatus:  "completed",
							StartedAt:   wake.OccurrenceStartedAt,
							EndedAt:     store.FormatTimestamp(req.Now),
						},
					); err != nil {
						return err
					}
					if err := q.InsertCaseAttemptSignal(
						ctx,
						sqlcgen.InsertCaseAttemptSignalParams{
							AttemptID: id,
							SignalID:  signal.ID,
							Evidence:  "recorded",
							Rule:      "proposal",
						},
					); err != nil {
						return err
					}
					if err := q.AssignCaseAttemptReport(
						ctx,
						sqlcgen.AssignCaseAttemptReportParams{ID: id, ReportID: report.ID},
					); err != nil {
						return err
					}
					if err := q.InsertCaseFact(
						ctx,
						sqlcgen.InsertCaseFactParams{
							ID:        factID,
							CaseID:    caseID,
							AttemptID: sql.NullString{String: id, Valid: true},
							SignalID:  sql.NullString{String: signal.ID, Valid: true},
							Kind:      "proposed",
							At:        store.FormatTimestamp(req.Now),
							Detail:    "{}",
						},
					); err != nil {
						return err
					}
					return q.MarkCaseDirty(
						ctx,
						sqlcgen.MarkCaseDirtyParams{ID: caseID, UpdatedAt: store.FormatTimestamp(req.Now)},
					)
				})
			}
		}
	}
}
