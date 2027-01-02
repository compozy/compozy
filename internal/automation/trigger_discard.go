package automation

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/compozy/compozy/internal/store"
)

type discardStore interface {
	SaveDiscard(context.Context, DiscardedEvent) error
	GetDiscard(context.Context, string) (DiscardedEvent, error)
	ListDiscards(context.Context, string, string) ([]DiscardedEvent, error)
	ClaimDiscard(context.Context, string, Run) (string, bool, error)
}

// DecodeWebhookPayloadData is shared by first delivery and replay.
func DecodeWebhookPayloadData(payload []byte) map[string]any {
	var data map[string]any
	if err := json.Unmarshal(payload, &data); err != nil || len(data) == 0 {
		return nil
	}
	return data
}

func rejectedRule(t *Trigger, env ActivationEnvelope) (int, string) {
	if i := failedRule(t.FilterRules, env); i >= 0 {
		return i, ruleText(t.FilterRules[i])
	}
	for i, key := range slices.Sorted(maps.Keys(t.Filter)) {
		entry, ok := triggerFilterEntryFromPath(key, t.Filter[key])
		if !ok || !entry.matches(env) {
			return len(t.FilterRules) + i, key + " = " + t.Filter[key]
		}
	}
	return -1, ""
}

func (e *TriggerEngine) saveFiltered(
	ctx context.Context,
	t *Trigger,
	env ActivationEnvelope,
	request *WebhookRequest,
) error {
	repo, ok := e.webhookDeliveries.(discardStore)
	if !ok {
		return nil
	}
	event, err := e.filteredEvent(t, env, request)
	if err != nil || event.ID == "" {
		return err
	}
	return repo.SaveDiscard(ctx, event)
}

func (e *TriggerEngine) filteredEvent(
	t *Trigger,
	env ActivationEnvelope,
	request *WebhookRequest,
) (DiscardedEvent, error) {
	index, rule := rejectedRule(t, env)
	if index < 0 {
		return DiscardedEvent{}, nil
	}
	id, ok := env.Data[triggerDeliveryIDKey].(string)
	if !ok || id == "" {
		generated, err := store.NewID("evt")
		if err != nil {
			return DiscardedEvent{}, err
		}
		id = generated
	}
	title, ok := env.Data["title"].(string)
	if !ok || title == "" {
		title = env.Kind
	}
	event := DiscardedEvent{
		TriggerID:  t.ID,
		DeliveryID: id,
		At:         e.now().UTC(),
		RuleIndex:  index,
		Title:      title,
	}
	if summary, ok := env.Data["summary"].(string); ok {
		event.Summary = summary
	}
	route := discardRoute{
		ProfileID:   t.ProfileID,
		WorkspaceID: t.WorkspaceID,
		Scope:       t.Scope,
		Source:      env.Source,
		Kind:        env.Kind,
		FailedRule:  rule,
	}
	var raw []byte
	if request != nil {
		route.EndpointSlug, route.WebhookID, route.Timestamp = t.EndpointSlug, t.WebhookID, request.Timestamp
		raw = request.Payload
	} else {
		data := maps.Clone(env.Data)
		delete(data, triggerDeliveryIDKey)
		body, err := json.Marshal(data)
		if err != nil {
			return DiscardedEvent{}, err
		}
		raw = body
	}
	return prepareDiscard(event, route, raw)
}
