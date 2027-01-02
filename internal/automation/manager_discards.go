package automation

import (
	"context"
	"encoding/json/v2"
	"errors"

	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (m *Manager) ListDiscardedEvents(ctx context.Context, jobID, triggerID string) ([]DiscardedEvent, error) {
	repo, ok := m.store.(discardStore)
	if !ok || (jobID == "") == (triggerID == "") {
		return nil, ErrDiscardedEventNotFound
	}
	events, err := repo.ListDiscards(ctx, jobID, triggerID)
	if err != nil {
		return nil, err
	}
	for i := range events {
		var route discardRoute
		if err := json.Unmarshal([]byte(events[i].Routing), &route); err != nil {
			return nil, err
		}
		events[i].FailedRule = route.FailedRule
	}
	return events, nil
}

func (m *Manager) GetDiscardedEvent(ctx context.Context, id string) (DiscardedEvent, error) {
	repo, ok := m.store.(discardStore)
	if !ok {
		return DiscardedEvent{}, ErrDiscardedEventNotFound
	}
	event, err := repo.GetDiscard(ctx, id)
	if err != nil {
		return DiscardedEvent{}, err
	}
	var route discardRoute
	if err := json.Unmarshal([]byte(event.Routing), &route); err != nil {
		return DiscardedEvent{}, err
	}
	event.FailedRule = route.FailedRule
	return event, nil
}

func (m *Manager) ReplayDiscardedEvent(ctx context.Context, id string) (Run, error) {
	if workspaceaccess.OriginFromContext(ctx).Kind != workspaceaccess.ActorHuman {
		return Run{}, errors.New("automation: only the operator can run a discarded event")
	}
	event, err := m.GetDiscardedEvent(ctx, id)
	if err != nil {
		return Run{}, err
	}
	if event.ReplayRunID != "" {
		return m.GetRun(ctx, event.ReplayRunID)
	}
	req, err := m.replayRequest(ctx, &event)
	if err != nil {
		return Run{}, err
	}
	if err := req.Validate("replay"); err != nil {
		return Run{}, err
	}
	result, err := m.dispatchUntilAccepted(ctx, func(ctx context.Context, accepted func(Run)) (TriggerResult, error) {
		repo, ok := m.store.(discardStore)
		if !ok {
			return TriggerResult{}, ErrDiscardedEventNotFound
		}
		runID, created, err := repo.ClaimDiscard(ctx, id, *req.ReservedRun)
		if err != nil {
			return TriggerResult{}, err
		}
		if !created {
			run, err := m.GetRun(ctx, runID)
			return acceptedTriggerResult(run), err
		}
		accepted(*req.ReservedRun)
		run, err := m.dispatcher.Dispatch(ctx, req)
		if run == nil && err != nil {
			run, err = m.dispatcher.finishRun(ctx, req.ReservedRun, RunFailed, err)
		}
		if run == nil {
			return TriggerResult{}, err
		}
		return acceptedTriggerResult(publicRun(*run)), err
	})
	if err != nil {
		return Run{}, err
	}
	if len(result.Runs) == 0 {
		return Run{}, ErrRunNotFound
	}
	return publicRun(result.Runs[0]), nil
}

func (m *Manager) replayRequest(ctx context.Context, event *DiscardedEvent) (DispatchRequest, error) {
	var route discardRoute
	if err := json.Unmarshal([]byte(event.Routing), &route); err != nil {
		return DispatchRequest{}, err
	}
	delivery := "replay:" + event.ID
	id, err := store.NewID("run")
	if err != nil {
		return DispatchRequest{}, err
	}
	run := Run{
		ID:          id,
		JobID:       event.JobID,
		TriggerID:   event.TriggerID,
		ProfileID:   route.ProfileID,
		WorkspaceID: new(route.WorkspaceID),
		FireID:      delivery,
		Attribution: runAttributionRecorded,
		Status:      RunScheduled,
		Attempt:     1,
		StartedAt:   new(m.now()),
		Metadata:    map[string]any{triggerDeliveryIDKey: delivery},
	}
	if event.JobID != "" {
		job, err := m.manualJob(ctx, event.JobID)
		if err != nil {
			return DispatchRequest{}, err
		}
		if job.WorkspaceID != route.WorkspaceID || job.ProfileID != route.ProfileID {
			return DispatchRequest{}, ErrDiscardedEventNotFound
		}
		var item source.Item
		if err := json.Unmarshal(event.Payload, &item); err != nil {
			return DispatchRequest{}, err
		}
		if revision := actRevision(job); revision != "" {
			run.Metadata["act_revision"] = revision
		}
		reading := &PrecheckResult{
			ChangeCount: 1, Result: precheckChanged,
			Items: []source.Item{item},
		}
		return DispatchRequest{Job: &job, Kind: DispatchKindManual, ReservedRun: &run, reading: reading}, nil
	}
	trigger, err := m.GetTrigger(ctx, event.TriggerID)
	if err != nil {
		return DispatchRequest{}, err
	}
	if trigger.WorkspaceID != route.WorkspaceID || trigger.ProfileID != route.ProfileID {
		return DispatchRequest{}, ErrDiscardedEventNotFound
	}
	env, err := route.envelope(delivery, event.Payload)
	if err != nil {
		return DispatchRequest{}, err
	}
	trigger.Event = route.Kind
	kind := DispatchKindTrigger
	if route.Source == ActivationSourceExtension {
		kind = DispatchKindExtension
	}
	return DispatchRequest{Trigger: &trigger, Kind: kind, ReservedRun: &run, Envelope: &env}, nil
}

func (r discardRoute) envelope(delivery string, body []byte) (ActivationEnvelope, error) {
	if r.Source == ActivationSourceWebhook {
		return webhookEnvelope(WebhookRequest{
			Scope:       r.Scope,
			WorkspaceID: r.WorkspaceID,
			Timestamp:   r.Timestamp,
			Payload:     body,
			Data:        DecodeWebhookPayloadData(body),
			DeliveryID:  delivery,
		}, Trigger{EndpointSlug: r.EndpointSlug, WebhookID: r.WebhookID})
	}
	env := ActivationEnvelope{Scope: r.Scope, WorkspaceID: r.WorkspaceID, Kind: r.Kind, Source: r.Source}
	if err := json.Unmarshal(body, &env.Data); err != nil {
		return ActivationEnvelope{}, err
	}
	if env.Data == nil {
		env.Data = map[string]any{}
	}
	env.Data[triggerDeliveryIDKey] = delivery
	return env, nil
}
