package automation

import (
	"context"
	"encoding/json/v2"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/agentinstance"
)

type actionResolver interface {
	ResolveAction(context.Context, Job) (agentinstance.ActionSnapshot, error)
}

func (m *Manager) validateAction(ctx context.Context, job Job) error {
	if m.dispatcher == nil {
		return ErrActionNotFound
	}
	_, err := m.dispatcher.resolveAction(ctx, job)
	return err
}

func (d *Dispatcher) resolveAction(ctx context.Context, job Job) (agentinstance.ActionSnapshot, error) {
	resolver, ok := d.instanceEvents.(actionResolver)
	if !ok {
		return agentinstance.ActionSnapshot{}, ErrActionNotFound
	}
	return resolver.ResolveAction(ctx, job)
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
