package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	automation "github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const (
	pickReasonUnapproved  = "unapproved"
	pickReasonChanged     = "job_changed"
	pickReasonMissing     = "action_missing"
	pickReasonNotProposed = "not_proposed"
	pickReasonLimit       = "limit"
	pickReasonInactive    = "inactive"
	pickReasonNoMain      = "no_main"
	pickStateRefused      = "refused"
)

func currentPickJob(
	ctx context.Context,
	q *sqlcgen.Queries,
	instance sqlcgen.AgentInstance,
	id string,
	now time.Time,
) (*automation.Job, error) {
	row, err := q.GetAutomationJob(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	job, err := automationJobFromGenerated(&row)
	if err != nil {
		return nil, err
	}
	if job.Source != automation.JobSourceDynamic {
		overlay, err := q.GetAutomationJobOverlay(ctx, id)
		if err == nil {
			job.Enabled = overlay.EnabledOverride
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	if !job.Enabled || automation.IsJobExpired(job, now) || job.ProfileID != instance.ProfileID ||
		job.AgentName != instance.AgentName || job.WorkspaceID != instance.WorkspaceID ||
		job.TargetKind != automation.TargetKindAgentInstance || job.EffectiveDeliveryMode() != heartbeat.CheckModeScheduled {
		return nil, nil
	}
	return &job, nil
}

func scheduleRefusal(ctx context.Context, q *sqlcgen.Queries, instance sqlcgen.AgentInstance,
	schedule *agentinstance.PickSchedule, action heartbeat.ActionDecl, now time.Time) (string, error) {
	if schedule == nil {
		if !action.AutoAccept {
			return pickReasonUnapproved, nil
		}
		return "", nil
	}
	job, err := currentPickJob(ctx, q, instance, schedule.JobID, now)
	if err != nil {
		return "", err
	}
	if job == nil || job.ActionID != schedule.ActionID || job.ActionLinkedBy != schedule.LinkedBy {
		return pickReasonChanged, nil
	}
	var approved *automation.ScheduleAction
	if schedule.ActionID != "" {
		if action.ID != schedule.ActionID {
			return pickReasonMissing, nil
		}
		approved = new(automation.ScheduleAction(action))
	}
	if schedule.Revision == "" || schedule.Revision != automation.ScheduleRevision(job, approved) {
		return pickReasonChanged, nil
	}
	if !action.AutoAccept && (schedule.ActionID == "" || schedule.LinkedBy != pickActorOperator) {
		return pickReasonUnapproved, nil
	}
	return "", nil
}

func recordActionDecision(
	ctx context.Context,
	q *sqlcgen.Queries,
	s *agentinstance.PickSchedule,
	state, reason string,
) error {
	if s == nil || s.ActionID == "" {
		return nil
	}
	decision, err := json.Marshal(struct {
		State  string  `json:"action_state"`
		Reason *string `json:"action_reason"`
	}{State: state, Reason: nullableReason(reason)})
	if err != nil {
		return err
	}
	return q.RecordLinkedActionDecision(ctx, sqlcgen.RecordLinkedActionDecisionParams{
		Decision: string(decision), RunID: s.RunID, JobID: s.JobID, ActionID: s.ActionID,
	})
}

func nullableReason(reason string) *string {
	if reason == "" {
		return nil
	}
	return &reason
}

func pickLinkedAction(
	ctx context.Context,
	exec globalSQLExecutor,
	req *heartbeat.FinishRequest,
) ([]agentinstance.Pick, error) {
	q := sqlcgen.New(exec)
	s := req.Schedule
	prior, err := q.HasLinkedPick(ctx, s.EventID)
	if err != nil || prior > 0 {
		return nil, err
	}
	index := slices.IndexFunc(req.Actions, func(a heartbeat.ActionDecl) bool { return a.ID == s.ActionID })
	if index < 0 {
		return nil, recordActionDecision(ctx, q, s, pickStateRefused, pickReasonMissing)
	}
	if !canAutoPickReport(req) {
		return nil, recordActionDecision(ctx, q, s, instanceResultSkipped, pickReasonNotProposed)
	}
	instance, err := q.GetAgentInstance(ctx, req.InstanceID)
	if err != nil {
		return nil, err
	}
	reason, err := scheduleRefusal(ctx, q, instance, s, req.Actions[index], req.Now)
	if err != nil {
		return nil, err
	}
	if reason != "" {
		return nil, recordActionDecision(ctx, q, s, pickStateRefused, reason)
	}
	approved, err := autoPickAuthorityDigest(ctx, q, req, instance.ProfileID)
	if err != nil {
		return nil, err
	}
	count, err := q.CountAutoPicks(ctx, sqlcgen.CountAutoPicksParams{
		InstanceID: req.InstanceID, PickedAt: store.FormatTimestamp(req.Now.Add(-24 * time.Hour)),
	})
	if err != nil {
		return nil, err
	}
	if reason := autoPickSkip(req, approved, instance, count); reason != "" {
		return nil, recordActionDecision(ctx, q, s, pickStateRefused, reason)
	}
	return queueLinkedProposal(ctx, exec, req)
}

func queueLinkedProposal(
	ctx context.Context,
	exec globalSQLExecutor,
	req *heartbeat.FinishRequest,
) ([]agentinstance.Pick, error) {
	q := sqlcgen.New(exec)
	s := req.Schedule
	report, err := q.GetAgentInstanceReportBySource(ctx, sqlcgen.GetAgentInstanceReportBySourceParams{
		InstanceID: req.InstanceID, SourceKey: "occ:" + req.OccurrenceID,
	})
	if err != nil {
		return nil, err
	}
	proposals, err := pickProposals([]byte(report.Payload), actionSnapshots(req.Actions))
	if err != nil {
		return nil, err
	}
	state, reason := instanceResultSkipped, pickReasonNotProposed
	for index, p := range proposals {
		if p.Action == nil || p.Action.ID != s.ActionID {
			if p.Action != nil {
				state, reason = pickStateRefused, pickReasonNotProposed
			}
			continue
		}
		if len(p.ItemKeys) == 0 ||
			slices.ContainsFunc(p.ItemKeys, func(key string) bool { return !req.DigestItemKeys[key] }) {
			continue
		}
		pick, err := insertInstancePick(ctx, exec, agentinstance.PickRequest{
			Schedule: s, AuthorityDigest: req.AuthorityDigest, InstanceID: req.InstanceID,
			ReportID: report.ID, Actor: pickActorAutoAccept, ProposalIndex: index, QueueCap: req.QueueCap,
		}, p, req.Now)
		if errors.Is(err, store.ErrSessionInputQueueFull) {
			return nil, recordActionDecision(ctx, q, s, pickStateRefused, "queue_full")
		}
		if err != nil {
			return nil, err
		}
		return []agentinstance.Pick{pick}, recordActionDecision(ctx, q, s, "queued", "")
	}
	return nil, recordActionDecision(ctx, q, s, state, reason)
}
