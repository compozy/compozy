package automation

import (
	"context"
	"encoding/json/v2"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/automation/model"
)

type actionResolver interface {
	ResolveAction(context.Context, *Job) (agentinstance.ActionSnapshot, error)
}

func (m *Manager) validateAction(ctx context.Context, job *Job) error {
	if m.dispatcher == nil {
		return ErrActionNotFound
	}
	_, err := m.dispatcher.resolveAction(ctx, job)
	return err
}

func (d *Dispatcher) resolveAction(ctx context.Context, job *Job) (agentinstance.ActionSnapshot, error) {
	resolver, ok := d.instanceEvents.(actionResolver)
	if !ok {
		return agentinstance.ActionSnapshot{}, ErrActionNotFound
	}
	return resolver.ResolveAction(ctx, job)
}

func (d *Dispatcher) actionRevision(ctx context.Context, job *Job) (string, error) {
	if job.ActionID == "" {
		return "", nil
	}
	action, err := d.resolveAction(ctx, job)
	if errors.Is(err, ErrActionNotFound) || errors.Is(err, ErrActionNeedsCheckMode) {
		return model.ScheduleRevision(job, nil), nil
	}
	if err != nil {
		return "", err
	}
	return model.ScheduleRevision(job, new(model.ScheduleAction(action))), nil
}

func WithDispatcherInstanceEvents(sink InstanceEventSink) DispatcherOption {
	return func(d *Dispatcher) { d.instanceEvents = sink }
}

func (d *Dispatcher) dispatchInstanceEvent(
	ctx context.Context,
	req DispatchRequest,
	run *Run,
	attempt int,
) (*Run, error) {
	if d.instanceEvents == nil {
		return d.finishRun(ctx, run, RunFailed, errors.New("automation: instance event sink is unavailable"))
	}
	// The instruction is optional for an instance target: the event alone wakes the check.
	event := InstanceEvent{RunID: run.ID, TriggerName: req.name()}
	if j := req.Job; j != nil {
		event.JobID, event.Event, event.Instruction = j.ID, "scheduled_job", j.Prompt
		event.ExpiresAt, event.AuthorGrantCeiling = j.ExpiresAt, j.GrantCeiling
		event.RequiredReads = j.RequiredReads
		valid, err := d.bindAction(ctx, j, run, &event)
		if err != nil {
			return d.finishRun(ctx, run, RunFailed, err)
		}
		if !valid {
			return d.refuseChangedJob(ctx, run)
		}
		event.DeliveryMode, event.RespectQuietWindow = j.EffectiveDeliveryMode(), j.RespectsQuietWindow()
	} else {
		event.TriggerID, event.Event, event.Instruction = req.Trigger.ID, req.Trigger.Event, req.Trigger.Prompt
	}
	prompt := ""
	if strings.TrimSpace(req.Prompt) != "" || strings.TrimSpace(event.Instruction) != "" {
		rendered, err := req.prompt()
		if err != nil {
			return d.finishRun(ctx, run, RunFailed, err)
		}
		prompt = rendered
	}
	prompt, canceled, err := d.dispatchPreFireHook(ctx, req, prompt, attempt)
	if err != nil {
		return d.finishRun(ctx, run, RunFailed, err)
	}
	if canceled {
		return d.finishRun(ctx, run, RunCancelled, nil)
	}
	// Rendered template values can contain external text. Keep the entire rendered prompt
	// inside the event fence; the stored trigger template remains the trusted instruction.
	data, err := json.Marshal(struct {
		Prompt string         `json:"prompt"`
		Data   map[string]any `json:"data"`
	}{Prompt: prompt, Data: req.envelopeData()})
	if err != nil {
		return d.finishRun(ctx, run, RunFailed, err)
	}
	event.Summary = string(data)
	result, err := d.instanceEvents.Deliver(ctx, InstanceTarget{
		ProfileID:       req.profileID(),
		WorkspaceID:     req.workspaceID(),
		AgentName:       req.agentName(),
		ChecksSupported: true,
	}, event)
	if err != nil {
		return d.finishRun(ctx, run, RunFailed, err)
	}
	if run.Metadata == nil {
		run.Metadata = map[string]any{}
	}
	run.Metadata["instance_event_trigger_name"] = event.TriggerName
	run.Metadata["instance_event_event"] = event.Event
	run.Metadata["instance_event_instruction"] = event.Instruction
	run.Metadata["instance_event_id"] = result.EventID
	run.Metadata["instance_event_instance_id"] = result.InstanceID
	run.Metadata["instance_event_check_scheduled"] = result.CheckScheduled
	run.Metadata["instance_event_reason"] = result.Reason
	d.dispatchPostFireHook(ctx, req, *run)
	return d.finishRun(ctx, run, RunCompleted, nil)
}

const (
	actionRevisionKey = "action_revision"
	actionIDKey       = "action_id"
)

func (d *Dispatcher) bindAction(ctx context.Context, job *Job, run *Run, event *InstanceEvent) (bool, error) {
	if job.ActionID == "" {
		if job.EffectiveDeliveryMode() == "check" {
			// The entry must still match the instruction if triage proposes an auto_accept action.
			event.ActionRevision = model.ScheduleRevision(job, nil)
		}
		return run.Metadata[actionRevisionKey] == nil, nil
	}
	revision, err := d.actionRevision(ctx, job)
	if err != nil {
		return false, err
	}
	if prior, ok := run.Metadata[actionRevisionKey].(string); ok && prior != revision {
		return false, nil
	}
	if run.Metadata == nil {
		run.Metadata = map[string]any{}
	}
	event.ActionID, event.ActionLinkedBy, event.ActionRevision = job.ActionID, job.ActionLinkedBy, revision
	run.Metadata[actionIDKey], run.Metadata[actionRevisionKey] = job.ActionID, revision
	return true, nil
}

func (d *Dispatcher) refuseChangedJob(ctx context.Context, run *Run) (*Run, error) {
	run.Metadata["action_state"], run.Metadata["action_reason"] = "refused", "job_changed"
	return d.finishRun(ctx, run, RunCancelled, nil)
}

// Recovery runs after projection. A durable event receipt already settled the run in reconcileRuns.
func (m *Manager) recoverLinkedJobs(ctx context.Context, jobs []Job) error {
	if len(m.pendingLinked) == 0 {
		return nil
	}
	byID := jobMapFromSlice(jobs)
	for _, run := range m.pendingLinked {
		job := byID[run.JobID]
		matches, err := m.matchesLinkedJob(ctx, &job, &run)
		if err != nil {
			return err
		}
		if !matches {
			if _, err := m.dispatcher.refuseChangedJob(ctx, &run); err != nil {
				return err
			}
			continue
		}
		req := DispatchRequest{Job: &job, Kind: DispatchKindSchedule, ReservedRun: &run, ScheduledAt: run.ScheduledAt}
		if run.FireID == "" {
			req.Kind = DispatchKindManual
		}
		if _, err := m.dispatcher.Dispatch(ctx, req); err != nil {
			current, readErr := m.store.GetRun(ctx, run.ID)
			if readErr != nil || current.Status == RunScheduled || current.Status == RunRunning {
				return errors.Join(err, readErr)
			}
		}
	}
	m.pendingLinked = nil
	return nil
}

func (m *Manager) matchesLinkedJob(ctx context.Context, job *Job, run *Run) (bool, error) {
	if !job.Enabled || job.ActionID == "" || isJobExpired(*job, m.now()) ||
		job.EffectiveDeliveryMode() != "check" || run.ProfileID != job.ProfileID ||
		job.TargetKind != TargetKindAgentInstance || (run.WorkspaceID != nil && *run.WorkspaceID != job.WorkspaceID) {
		return false, nil
	}
	revision, err := m.dispatcher.actionRevision(ctx, job)
	return revision == run.Metadata[actionRevisionKey], err
}

func (d *Dispatcher) checkInstanceMove(ctx context.Context, req *DispatchRequest) error {
	if !req.targetsAgentInstance() {
		return nil
	}
	gate, ok := d.runs.(interface {
		CheckMoveDispatch(context.Context, string) error
	})
	if !ok {
		return nil
	}
	if req.Job != nil {
		return gate.CheckMoveDispatch(ctx, req.Job.ID)
	}
	return gate.CheckMoveDispatch(ctx, req.Trigger.ID)
}
