package automation

import "strings"

func normalizeTriggerRegistration(registration TriggerRegistration) (TriggerRegistration, error) {
	trigger := cloneTrigger(registration.Trigger)
	trigger.ID = strings.TrimSpace(trigger.ID)
	trigger.Name = strings.TrimSpace(trigger.Name)
	trigger.TargetKind = trigger.TargetKind.Normalize()
	trigger.AgentName = strings.TrimSpace(trigger.AgentName)
	trigger.WorkspaceID = strings.TrimSpace(trigger.WorkspaceID)
	trigger.Prompt = strings.TrimSpace(trigger.Prompt)
	trigger.WebhookID = strings.TrimSpace(trigger.WebhookID)
	trigger.EndpointSlug = strings.TrimSpace(trigger.EndpointSlug)
	trigger.WebhookSecretRef = strings.TrimSpace(trigger.WebhookSecretRef)
	normalized := TriggerRegistration{Trigger: trigger}
	if err := normalized.Validate("trigger_registration"); err != nil {
		return TriggerRegistration{}, err
	}
	normalized.compiledFilter = compileTriggerFilter(normalized.Trigger.Filter)
	return normalized, nil
}

func registrationMatchesRoute(registration TriggerRegistration, envelope ActivationEnvelope) bool {
	trigger := registration.Trigger
	if trigger.TemplateID != "" || !trigger.Enabled {
		return false
	}
	if strings.TrimSpace(trigger.Event) != strings.TrimSpace(envelope.Kind) {
		return false
	}
	if envelope.Source == ActivationSourceObserver &&
		(envelope.Kind == sessionEventCreated || envelope.Kind == sessionEventStopped) &&
		envelope.InitiatingAutomationID != "" && envelope.InitiatingAutomationID == trigger.ID {
		return false
	}
	if trigger.Scope != envelope.Scope {
		return false
	}
	if strings.TrimSpace(trigger.WorkspaceID) != strings.TrimSpace(envelope.WorkspaceID) {
		return false
	}
	return true
}
func registrationMatchesEnvelope(registration TriggerRegistration, envelope ActivationEnvelope) bool {
	return registrationMatchesRoute(registration, envelope) && registrationPassesFilter(registration, envelope)
}
func registrationPassesFilter(registration TriggerRegistration, envelope ActivationEnvelope) bool {
	trigger := registration.Trigger
	if failedRule(trigger.FilterRules, envelope) >= 0 {
		return false
	}
	if len(trigger.Filter) == 0 {
		return true
	}
	if filter := registration.compiledFilter; filter != nil && len(filter.entries) == len(trigger.Filter) {
		return filter.matches(envelope)
	}
	return exactFilterMatch(trigger.Filter, envelope)
}

func cloneTriggerRegistration(src TriggerRegistration) TriggerRegistration {
	return TriggerRegistration{
		Trigger:        cloneTrigger(src.Trigger),
		compiledFilter: cloneTriggerFilter(src.compiledFilter),
	}
}
