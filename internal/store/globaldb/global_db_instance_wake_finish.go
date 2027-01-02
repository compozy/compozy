package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (r *InstanceRepo) Finish(ctx context.Context, input *heartbeat.FinishRequest) (heartbeat.FinishResult, error) {
	if err := validateInstanceWakeFinish(input); err != nil {
		return heartbeat.FinishResult{}, err
	}
	result := heartbeat.FinishResult{}
	err := store.ExecuteWriteOperation(
		ctx,
		r.db,
		"finish instance wake",
		func(ctx context.Context, tx *store.WriteTx) error {
			req := *input
			req.NoticesPerDay = r.sessions.noticeLimit()
			req.Schedule = nil
			result = heartbeat.FinishResult{}
			q := sqlcgen.New(tx)
			row, err := q.GetInstanceWakeState(ctx, req.InstanceID)
			if errors.Is(err, sql.ErrNoRows) || (err == nil && row.OccurrenceID != req.OccurrenceID) {
				// The instance is gone with its profile, or this occurrence is already finished.
				return nil
			}
			if err != nil {
				return err
			}
			if err := q.OrphanCheckInToolCalls(
				ctx,
				sqlcgen.OrphanCheckInToolCallsParams{
					UpdatedAt:    store.FormatTimestamp(req.Now),
					OccurrenceID: req.OccurrenceID,
				},
			); err != nil {
				return err
			}
			instance, err := q.GetAgentInstance(ctx, req.InstanceID)
			if err != nil {
				return err
			}
			if err := setWakeReportDay(&req, &row); err != nil {
				return err
			}
			if err := prepareWakeReport(ctx, q, &req, &instance, row.OccurrenceCancelled != 0); err != nil {
				return err
			}
			if req.Result != instanceWakeCanceledResult {
				result.FollowUps, err = settleFollowUps(ctx, q, &req)
				if err != nil {
					return err
				}
			}
			completed, quiet, failures, err := instanceWakeStreaks(&req, row.QuietStreak, row.FailureStreak)
			if err != nil {
				return err
			}

			if err := applyFinishedCheckLimits(ctx, q, &req, failures); err != nil {
				return err
			}
			quiet, err = finalizeCheckInActivity(ctx, q, &req, quiet)
			if err != nil {
				return err
			}
			req.NextWakeAt = nextInstanceWake(&req, quiet, failures)
			result.Changed, err = finishInstanceOccurrence(ctx, tx, q, &req, completed, quiet, failures)
			if err != nil {
				return err
			}

			recordCaseFinish(ctx, tx, &req, row)
			result.Picks, err = autoPickFinishedReport(ctx, tx, &req)
			if err != nil {
				return err
			}
			result.Paused, err = finishedInstancePause(ctx, q, instance)
			return err
		},
	)
	if err != nil {
		return heartbeat.FinishResult{}, err
	}
	return result, nil
}

func setWakeReportDay(req *heartbeat.FinishRequest, row *sqlcgen.AgentInstanceWakeState) error {
	req.Day, req.TimeZone = row.OccurrenceDay, row.OccurrenceZone
	if req.Day == "" && row.OccurrenceStartedAt != "" {
		started, err := store.ParseTimestamp(row.OccurrenceStartedAt)
		if err != nil {
			return err
		}
		req.Day, req.TimeZone = started.In(time.Local).Format(time.DateOnly), time.Local.String()
	}
	return nil
}

func validateInstanceWakeFinish(req *heartbeat.FinishRequest) error {
	if req.InstanceID == "" || req.OccurrenceID == "" || req.Now.IsZero() || !req.ExpiresAt.After(req.Now) ||
		req.DeniedCalls < 0 || req.UnattendedTurnLimit < 0 {
		return errors.New("invalid wake finalization")
	}
	if req.Source != "timer" && req.Source != instanceManualCheckSource {
		return errors.New("invalid proactive wake source")
	}
	return nil
}

func instanceWakeStreaks(req *heartbeat.FinishRequest, quiet, failures int64) (int, int64, int64, error) {
	if req.ObservedReadFailure {
		if req.Result == instanceWakeReportedResult {
			return 1, 0, failures, nil
		}
		return 0, quiet, failures, nil
	}
	if req.Result == loopNodeOutputFailed && !countsAsCheckFailure(req) {
		return 0, quiet, failures, nil
	}
	switch req.Result {
	case instanceWakeQuietResult:
		return 1, quiet + 1, 0, nil
	case instanceWakeReportedResult:
		return 1, 0, 0, nil
	case loopNodeOutputFailed:
		return 0, quiet, failures + 1, nil
	case instanceWakeCanceledResult:
		return 0, quiet, failures, nil
	default:
		return 0, quiet, failures, errors.New("invalid proactive wake result")
	}
}

func nextInstanceWake(req *heartbeat.FinishRequest, quiet, failures int64) time.Time {
	if req.Source == instanceManualCheckSource || req.Result == instanceWakeCanceledResult {
		return time.Time{}
	}
	if req.Interval <= 0 || req.MaxInterval <= 0 {
		return req.NextWakeAt
	}
	// A rejected configuration fails the same way until the operator fixes it.
	if req.Result == loopNodeOutputFailed && !countsAsCheckFailure(req) {
		return heartbeat.NextAllowedCheckTime(req.Now, req.MaxInterval, req.InstanceID, req.Preferences)
	}
	if req.SourceMore && (req.Result == instanceWakeQuietResult || req.Result == instanceWakeReportedResult) {
		return heartbeat.NextAllowedCheckTime(req.Now, req.MinInterval, req.InstanceID, req.Preferences)
	}
	streak := int64(0)
	if req.Result == instanceWakeQuietResult && !req.HasSources {
		streak = quiet / 3
	}
	if req.Result == loopNodeOutputFailed {
		streak = failures
		if req.ObservedReadFailure {
			streak++
		}
	}
	maximum := req.MaxInterval
	if req.Result == instanceWakeQuietResult && req.QuietBackoffCap > 0 {
		maximum = req.QuietBackoffCap
	}
	return heartbeat.NextAllowedCheckTime(
		req.Now,
		heartbeat.CheckBackoff(req.Interval, maximum, streak),
		req.InstanceID,
		req.Preferences,
	)
}

func insertInstanceWakeReport(ctx context.Context, q *sqlcgen.Queries, req *heartbeat.FinishRequest) error {
	if req.Report == nil {
		return nil
	}
	report := *req.Report
	payload, err := preparePickReport(report.Payload)
	if err != nil {
		return err
	}
	report.Payload = payload
	report.SourceKey = "occ:" + req.OccurrenceID
	if err := report.Validate(); err != nil {
		return err
	}
	reportID, err := store.NewID("arpt")
	if err != nil {
		return err
	}
	inserted, err := q.InsertAgentInstanceReport(ctx, sqlcgen.InsertAgentInstanceReportParams{
		ID:         reportID,
		InstanceID: req.InstanceID,
		SourceKey:  report.SourceKey,
		Kind:       report.Kind,
		Payload: string(
			report.Payload,
		),
		Fingerprint: report.Fingerprint,
		CreatedAt:   store.FormatTimestamp(req.Now),
	})
	if err != nil || inserted == 0 {
		return err
	}
	card, changed, err := mergeBriefingReport(ctx, q, req, reportID, report.Payload)
	if err != nil {
		return err
	}
	n := noticeRequest{id: "report:" + reportID, instance: req.InstanceID, producer: noticeProducerReport, at: req.Now,
		day: req.Day, zone: req.TimeZone, limit: req.NoticesPerDay, card: card, requested: changed || req.HasWrites}
	return reserveReport(ctx, q, &n, report.Kind, report.SourceKey, report.Payload)
}

const instanceWakeCanceledResult = "cancelled" //nolint:misspell // Matches the persisted wake result.

const instancePauseFatigue = "fatigue"

const instanceWakeQuietResult = "quiet"

func pauseFatiguedInstance(
	ctx context.Context,
	q *sqlcgen.Queries,
	req *heartbeat.FinishRequest,
	failures int64,
) error {
	if countsAsCheckFailure(req) && req.FatigueLimit > 0 && failures >= req.FatigueLimit {
		if changed, err := q.PauseAgentInstance(ctx, sqlcgen.PauseAgentInstanceParams{
			ID: req.InstanceID, PauseReason: instancePauseFatigue, UpdatedAt: store.FormatTimestamp(req.Now),
		}); err != nil {
			return err
		} else if changed == 0 {
			return nil
		}
		if err := cancelQueuedAutoPicks(ctx, q, req.InstanceID, req.Now); err != nil {
			return err
		}
		if req.Reason == heartbeat.ReasonIncompleteRead {
			return nil
		}
		req.Report = &agentinstance.ReportInput{
			Kind: instanceReportKindFailure,
			Payload: []byte(
				`{"reason":"fatigue","detail":"Proactive checks paused after consecutive failures."}`,
			),
		}
	}
	return nil
}

func finishedInstancePause(
	ctx context.Context,
	q *sqlcgen.Queries,
	before sqlcgen.AgentInstance,
) (*agentinstance.Instance, error) {
	if before.State != instanceStateActive {
		return nil, nil
	}
	after, err := q.GetAgentInstance(ctx, before.ID)
	if err != nil || after.State != goalStatusPaused {
		return nil, err
	}
	instance, err := instanceFromRow(after)
	if err != nil {
		return nil, err
	}
	return &instance, nil
}

func recordFinishedWakeEvent(
	ctx context.Context,
	tx *store.WriteTx,
	q *sqlcgen.Queries,
	req *heartbeat.FinishRequest,
) error {
	outcomesRecorded := writeHeartbeatSourceOutcomes(ctx, tx, req.InstanceID, func() error {
		return q.FinishHeartbeatSourceOutcomes(
			ctx,
			sqlcgen.FinishHeartbeatSourceOutcomesParams{
				InstanceID: req.InstanceID,
				CheckID:    req.OccurrenceID,
				ExpiresAt:  store.FormatTimestamp(req.ExpiresAt),
			},
		)
	})
	eventID, err := store.NewID("hwe")
	if err != nil {
		return err
	}
	missing, evidence, err := encodeReadAudit(req.ReadAudit)
	if err != nil {
		return err
	}
	if err := q.InsertInstanceWakeEvent(ctx, sqlcgen.InsertInstanceWakeEventParams{
		SourceOutcomesFailed: boolInt64(!outcomesRecorded),
		ReadStatus:           req.ReadStatus, UnsatisfiedReads: missing, ReadEvidence: evidence,
		ID:           eventID,
		InstanceID:   req.InstanceID,
		Source:       req.Source,
		Result:       req.Result,
		Reason:       req.Reason,
		Detail:       req.Detail,
		ToolsStatus:  req.ToolsStatus,
		DeniedCalls:  req.DeniedCalls,
		OccurrenceID: req.OccurrenceID,
		CreatedAt:    store.FormatTimestamp(req.Now),
		ExpiresAt:    store.FormatTimestamp(req.ExpiresAt),
	}); err != nil {
		return err
	}
	return nil
}

const instanceWakeReportedResult = "reported"

func applyFinishedCheckLimits(
	ctx context.Context,
	q *sqlcgen.Queries,
	req *heartbeat.FinishRequest,
	failures int64,
) error {
	if req.ObservedReadFailure {
		return nil
	}
	if err := countFinishedCheck(ctx, q, req); err != nil {
		return err
	}
	return pauseFatiguedInstance(ctx, q, req, failures)
}

func countFinishedCheck(ctx context.Context, q *sqlcgen.Queries, req *heartbeat.FinishRequest) error {
	if req.Result != instanceWakeReportedResult && !countsAsCheckFailure(req) {
		return nil
	}
	_, err := advanceInstanceUnattended(ctx, q, req.InstanceID, req.OccurrenceID, req.UnattendedTurnLimit, req.Now)
	return err
}

// countsAsCheckFailure excludes provider configuration rejections: the triage turn never ran,
// so the rejection must not advance the failure streak, fatigue pause, or unattended budget.
func countsAsCheckFailure(req *heartbeat.FinishRequest) bool {
	return req.Result == loopNodeOutputFailed && !heartbeat.IsTriageDiagnostic(req.Reason)
}

// finishInstanceWakeState clears the occurrence and persists streaks and the next deadline.
func finishInstanceWakeState(
	ctx context.Context,
	q *sqlcgen.Queries,
	req *heartbeat.FinishRequest,
	completed int,
	quiet, failures int64,
) (int64, error) {
	next := ""
	if !req.NextWakeAt.IsZero() {
		next = store.FormatTimestamp(req.NextWakeAt)
	}
	return q.FinishInstanceWake(ctx, sqlcgen.FinishInstanceWakeParams{
		InstanceID:   req.InstanceID,
		OccurrenceID: sql.NullString{String: req.OccurrenceID, Valid: true},
		Now:          store.FormatTimestamp(req.Now),
		Completed:    completed, Digest: req.Digest, AutomationCursor: req.AutomationCursor,
		QuietStreak: quiet, FailureStreak: failures, NextWakeAt: next,
		HoldForEvents:       holdForPendingEvents(req),
		ObservedReadFailure: boolInt64(req.ObservedReadFailure),
	})
}

// holdForPendingEvents keeps an earlier deadline owed to unconsumed events, except after a
// configuration rejection: it fails the same way until the operator fixes it, so its
// max_interval retry must not be pulled back by events the rejected check left pending.
func holdForPendingEvents(req *heartbeat.FinishRequest) int64 {
	if req.Result == loopNodeOutputFailed && !countsAsCheckFailure(req) {
		return 0
	}
	return 1
}

func finalizeCheckInActivity(
	ctx context.Context,
	q *sqlcgen.Queries,
	req *heartbeat.FinishRequest,
	quiet int64,
) (int64, error) {
	summary, err := q.CheckInToolCallSummary(ctx, req.OccurrenceID)
	if err != nil {
		return quiet, err
	}
	req.HasWrites = summary.WritesDone+summary.WritesMaybe > 0
	if req.Report == nil && req.HasWrites {
		payload, err := json.Marshal(
			map[string]any{
				loopRunEventPayloadKeyReason: "check_in_activity",
				eventDetailKey:               checkInActivityDetail(summary.WritesDone, summary.WritesMaybe),
			},
		)
		if err != nil {
			return quiet, err
		}
		req.Report = &agentinstance.ReportInput{Kind: "activity", Payload: payload}
		if req.Result == instanceWakeQuietResult {
			quiet = 0
		}
	}
	return quiet, nil
}

func finishInstanceOccurrence(
	ctx context.Context,
	tx *store.WriteTx,
	q *sqlcgen.Queries,
	req *heartbeat.FinishRequest,
	completed int,
	quiet, failures int64,
) (bool, error) {
	if err := settleScheduledEvent(ctx, q, req, completed); err != nil {
		return false, err
	}
	if !req.Scheduled {
		if err := suppressRepeatedReadFailure(ctx, q, req, ""); err != nil {
			return false, err
		}
	}
	if err := insertInstanceWakeReport(ctx, q, req); err != nil {
		return false, err
	}
	if err := consumeFinishedInstanceEvents(ctx, q, req, completed); err != nil {
		return false, err
	}
	// Scheduled checks consume their own event without advancing ambient sources or the digest.
	ambientCompleted := completed
	if req.Scheduled {
		ambientCompleted = 0
	}
	if err := finishHeartbeatSources(ctx, q, req, ambientCompleted); err != nil {
		return false, err
	}
	if err := recordFinishedWakeEvent(ctx, tx, q, req); err != nil {
		return false, err
	}
	count, err := finishInstanceWakeState(ctx, q, req, ambientCompleted, quiet, failures)
	return count == 1, err
}

func checkInActivityDetail(done, maybe int64) string {
	return fmt.Sprintf("Made %d %s; %d %s may have changed something.",
		done, pluralWord(done, "change", "changes"), maybe, pluralWord(maybe, "call", "calls"))
}

func pluralWord(n int64, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func prepareWakeReport(
	ctx context.Context,
	q *sqlcgen.Queries,
	req *heartbeat.FinishRequest,
	instance *sqlcgen.AgentInstance,
	canceled bool,
) error {
	if canceled || instance.State != instanceStateActive || instance.ArchivedAt.Valid {
		req.Result, req.Reason, req.Report = instanceWakeCanceledResult, instanceWakeCanceledResult, nil
		req.NextWakeAt = time.Time{}
		req.ObservedReadFailure = false
		req.ReadAudit = agentinstance.ReadAudit{ReadStatus: string(heartbeat.WakeResultFailed)}
	}
	if err := deduplicateInstanceProposals(ctx, q, req); err != nil {
		return err
	}
	if req.ObservedReadFailure && req.Result == instanceWakeQuietResult {
		req.Result, req.Reason = loopNodeOutputFailed, heartbeat.ReasonIncompleteRead
		var err error
		req.Detail, req.Report, err = heartbeat.ObservedFailureReport(req.UnsatisfiedReads)
		if err != nil {
			return err
		}
	}
	if req.SourceFailure == nil || req.Result == instanceWakeCanceledResult {
		return nil
	}
	if req.Result == instanceWakeQuietResult {
		req.Result, req.Reason, req.Report = instanceWakeReportedResult, instanceWakeReportedResult, req.SourceFailure
		return nil
	}
	failure := *req
	failure.OccurrenceID += ":source_failure"
	failure.Report = req.SourceFailure
	return insertInstanceWakeReport(ctx, q, &failure)
}
