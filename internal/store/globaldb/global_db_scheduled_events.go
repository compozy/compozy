package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	automation "github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (r *InstanceRepo) nextScheduledEvent(
	ctx context.Context,
	id string,
	quiet bool,
) (sqlcgen.ListPendingScheduledEventRow, error) {
	if quiet {
		rows, err := r.readQueries.ListPendingQuietOverrideEvents(ctx, id)
		if err != nil || len(rows) == 0 {
			return sqlcgen.ListPendingScheduledEventRow{}, err
		}
		return sqlcgen.ListPendingScheduledEventRow(rows[0]), nil
	}
	rows, err := r.readQueries.ListPendingScheduledEvent(ctx, id)
	if err != nil || len(rows) == 0 {
		return sqlcgen.ListPendingScheduledEventRow{}, err
	}
	return rows[0], nil
}

func (r *InstanceRepo) PendingScheduledEvent(
	ctx context.Context,
	id string,
	quiet, dryRun bool,
	now time.Time,
) (*heartbeat.ScheduledEvent, error) {
	for {
		row, err := r.nextScheduledEvent(ctx, id, quiet)
		if err != nil || row.ID == "" {
			return nil, err
		}
		expiry, err := parseNullableAutomationTime(row.ExpiresAt)
		if err != nil {
			return nil, err
		}
		if !automation.IsJobExpired(automation.Job{ExpiresAt: expiry}, now) {
			var reads []automation.RequiredReadSpec
			if err := json.Unmarshal([]byte(row.RequiredReads), &reads); err != nil {
				return nil, err
			}
			if err := automation.ValidateRequiredReads(reads); err != nil {
				return nil, err
			}
			return &heartbeat.ScheduledEvent{
				ActionID: row.ActionID, RequiredReads: reads,
				Fact: heartbeat.AutomationEventFact{
					JobID:       row.JobID,
					ID:          row.ID,
					InstanceID:  id,
					Summary:     row.Summary,
					ReceivedAt:  row.ReceivedAt,
					Instruction: row.Instruction,
					TriggerName: row.TriggerName,
					RunID:       row.RunID,
					Event:       row.Event,
				},
				AuthorGrantCeiling: row.AuthorGrantCeiling,
				DeliveryMode:       row.DeliveryMode,
			}, nil
		}
		if dryRun {
			return nil, nil
		}
		var consumed bool
		err = store.ExecuteWriteOperation(
			ctx,
			r.db,
			"consume expired job event",
			func(ctx context.Context, tx *store.WriteTx) error {
				var err error
				consumed, err = expireScheduledEvent(ctx, sqlcgen.New(tx), id, row.ID, row.JobID, row.RunID, now)
				return err
			},
		)
		if err != nil || !consumed {
			return nil, err
		}
	}
}

func validateInstanceEventBatch(ctx context.Context, q *sqlcgen.Queries, req heartbeat.AdmitRequest) (bool, error) {
	if !req.Scheduled {
		return true, nil
	}
	if len(req.EventIDs) != 1 || len(req.Sources) > 0 {
		return false, errors.New("scheduled checks require one job event")
	}
	id, eventID, now := req.InstanceID, req.EventIDs[0], req.Now
	row, err := q.GetScheduledEventForAdmission(
		ctx,
		sqlcgen.GetScheduledEventForAdmissionParams{InstanceID: id, ID: eventID},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	expiry, err := parseNullableAutomationTime(row.ExpiresAt)
	if err != nil {
		return false, err
	}
	if automation.IsJobExpired(automation.Job{ExpiresAt: expiry}, now) {
		_, err := expireScheduledEvent(ctx, q, id, eventID, row.JobID, row.RunID, now)
		return false, err
	}
	return row.AttemptCount < 3, nil
}

func expireScheduledEvent(
	ctx context.Context,
	q *sqlcgen.Queries,
	id, eventID, jobID, runID string,
	now time.Time,
) (bool, error) {
	n, err := q.ConsumeExpiredScheduledEvent(
		ctx,
		sqlcgen.ConsumeExpiredScheduledEventParams{ID: eventID, InstanceID: id, Now: nullableAutomationTime(&now)},
	)
	if err != nil || n == 0 {
		return false, err
	}
	if err := q.TrimConsumedScheduledEvents(ctx, id); err != nil {
		return false, err
	}
	row, err := q.GetAutomationJob(ctx, jobID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if err == nil {
		expiry, err := parseNullableAutomationTime(row.ExpiresAt)
		if err != nil {
			return false, err
		}
		job := automation.Job{ID: jobID, Source: automation.JobSource(row.Source), ExpiresAt: expiry}
		if automation.IsJobExpired(job, now) {
			if err := disableExpiredJob(ctx, q, job, now); err != nil {
				return false, err
			}
		}
	}
	req := heartbeat.FinishRequest{InstanceID: id, OccurrenceID: eventID, Now: now, Report: &agentinstance.ReportInput{
		Kind: "activity",
		Payload: []byte(
			`{"reason":"automation_job_expired","detail":"The scheduled check expired before it could run."}`,
		),
	}}
	if err := insertInstanceWakeReport(ctx, q, &req); err != nil {
		return false, err
	}
	return true, writeScheduledStatus(ctx, q, &req, jobID, runID, instanceResultSkipped, "automation_job_expired")
}

func settleScheduledEvent(ctx context.Context, q *sqlcgen.Queries, req *heartbeat.FinishRequest, completed int) error {
	row, err := q.GetScheduledOccurrenceEvent(
		ctx,
		sqlcgen.GetScheduledOccurrenceEventParams{
			InstanceID:   req.InstanceID,
			OccurrenceID: nullableAutomationString(req.OccurrenceID),
		},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	req.Scheduled = true
	req.Schedule = &agentinstance.PickSchedule{JobID: row.JobID, RunID: row.RunID, EventID: row.ID,
		ActionID: row.ActionID, LinkedBy: row.ActionLinkedBy, Revision: row.ActionRevision}
	req.DeliveryMode = row.DeliveryMode
	status, code := scheduledReadStatus(req, completed)
	if completed == 0 {
		// A retry can repeat an effect even when the model failed to submit read evidence.
		summary, err := q.CheckInToolCallSummary(ctx, req.OccurrenceID)
		if err != nil {
			return err
		}
		switch {
		case summary.WritesDone+summary.WritesMaybe > 0:
			if err := consumeFinishedInstanceEvents(ctx, q, req, 1); err != nil {
				return err
			}
		case row.AttemptCount >= 3:
			if req.Report == nil || req.Report.Kind != instanceReportKindFailure {
				req.Report = &agentinstance.ReportInput{
					Kind:    instanceReportKindFailure,
					Payload: []byte(`{"reason":"triage_failed","detail":"The scheduled check failed three times."}`),
				}
			}
			if err := consumeFinishedInstanceEvents(ctx, q, req, 1); err != nil {
				return err
			}
		case req.Report != nil && req.Report.Kind == instanceReportKindFailure &&
			req.Reason != instancePauseFatigue && req.Reason != heartbeat.ReasonIncompleteRead &&
			!heartbeat.IsTriageDiagnostic(req.Reason):
			req.Report = nil
		}
	}
	if err := suppressRepeatedReadFailure(ctx, q, req, row.JobID); err != nil {
		return err
	}
	return writeScheduledStatus(ctx, q, req, row.JobID, row.RunID, status, code)
}

func scheduledReadStatus(req *heartbeat.FinishRequest, completed int) (string, string) {
	if completed == 0 {
		if req.Reason == heartbeat.ReasonIncompleteRead {
			return heartbeat.ReasonIncompleteRead, req.Reason
		}
		return string(heartbeat.WakeResultFailed), req.Reason
	}
	if req.ReadStatus == string(heartbeat.WakeResultFailed) || req.ReadStatus == heartbeat.ReasonIncompleteRead {
		return req.ReadStatus, "tool_error"
	}
	if req.Reason == string(heartbeat.WakeReasonScheduledBriefing) {
		return "briefing", ""
	}
	return req.ReadStatus, ""
}

func writeScheduledStatus(
	ctx context.Context,
	q *sqlcgen.Queries,
	req *heartbeat.FinishRequest,
	jobID, runID, status, code string,
) error {
	checked := store.FormatTimestamp(req.Now)
	verified := ""
	if req.ReadStatus == "ok" && (status == "ok" || status == "briefing") {
		verified = checked
	}
	unsatisfied, err := json.Marshal(req.UnsatisfiedReads)
	if err != nil {
		return err
	}
	return q.UpsertJobReadStatus(ctx, sqlcgen.UpsertJobReadStatusParams{
		JobID:            jobID,
		InstanceID:       req.InstanceID,
		LastOccurrenceID: req.OccurrenceID,
		LastRunID:        runID,
		LastCheckedAt:    checked,
		LastVerifiedAt:   verified,
		LastReadStatus:   status,
		LastErrorCode:    code,
		UnsatisfiedReads: string(unsatisfied),
		UpdatedAt:        checked,
	})
}
