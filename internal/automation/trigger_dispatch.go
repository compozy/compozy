package automation

import (
	"context"

	"errors"
	"fmt"

	"cmp"
	"slices"

	"strings"

	"github.com/compozy/compozy/internal/diagnostics"

	"github.com/compozy/compozy/internal/vault"
)

// triggerDispatchOptions carries the parts of a dispatch that only one ingress path needs.
type triggerDispatchOptions struct {
	filter        bool
	reservedRun   *Run
	onRunRecorded func()
	// onReserved receives the stored run of an agent-session target before its session starts.
	onReserved func(Run)
}

// matchActivation validates one envelope and returns the enabled triggers that it starts.
func (e *TriggerEngine) matchActivation(
	ctx context.Context,
	envelope ActivationEnvelope,
) ([]TriggerRegistration, error) {
	if err := envelope.Validate("envelope"); err != nil {
		return nil, err
	}
	candidates, err := e.matchingRegistrations(envelope)
	if err != nil {
		return nil, err
	}
	matches := candidates[:0]
	for _, registration := range candidates {
		if registrationPassesFilter(registration, envelope) {
			matches = append(matches, registration)
			continue
		}
		if err := e.saveFiltered(ctx, &registration.Trigger, envelope, nil); err != nil {
			e.logger.WarnContext(ctx, "automation.trigger.discard_failed",
				"trigger_id", registration.Trigger.ID, "error", err)
		}
	}
	return matches, nil
}

func (e *TriggerEngine) matchingRegistrations(envelope ActivationEnvelope) ([]TriggerRegistration, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	if e.stopped {
		return nil, ErrTriggerEngineStopped
	}

	matches := make([]TriggerRegistration, 0)
	for _, registration := range e.registrations {
		if registrationMatchesRoute(registration, envelope) {
			matches = append(matches, cloneTriggerRegistration(registration))
		}
	}
	slices.SortFunc(matches, func(a, b TriggerRegistration) int {
		return cmp.Compare(a.Trigger.ID, b.Trigger.ID)
	})
	return matches, nil
}

func (e *TriggerEngine) dispatchPreMatched(
	ctx context.Context,
	envelope ActivationEnvelope,
	registrations []TriggerRegistration,
) (TriggerResult, error) {
	return e.dispatchMatches(ctx, envelope, registrations, triggerDispatchOptions{})
}

func (e *TriggerEngine) dispatchMatches(
	ctx context.Context,
	envelope ActivationEnvelope,
	registrations []TriggerRegistration,
	options triggerDispatchOptions,
) (TriggerResult, error) {
	result := TriggerResult{
		Runs: make([]Run, 0, len(registrations)),
	}
	var errs []error
	dispatchKind := DispatchKindTrigger
	if envelope.Source == ActivationSourceExtension {
		dispatchKind = DispatchKindExtension
	}
	for _, registration := range registrations {
		if options.filter && !registrationMatchesEnvelope(registration, envelope) {
			continue
		}

		result.Matched++
		if envelope.Source == ActivationSourceHook && e.fireLimitHeld(registration.Trigger.ID) {
			continue
		}
		req := DispatchRequest{
			Kind:          dispatchKind,
			Trigger:       new(registration.Trigger),
			Envelope:      pointerToActivationEnvelope(envelope),
			ReservedRun:   cloneRun(options.reservedRun),
			onRunRecorded: options.onRunRecorded,
			onReserved:    options.onReserved,
		}
		dispatch := e.dispatcher.Dispatch
		if e.events != nil && req.isInternalEvent() {
			dispatch = e.events.enqueue
		}
		run, err := dispatch(ctx, req)
		if run != nil {
			result.Runs = append(result.Runs, *cloneRun(run))
		}
		if err != nil {
			e.holdAfterFireLimit(&registration.Trigger, err)
			errs = append(errs, err)
		}
	}
	if result.Runs == nil {
		result.Runs = []Run{}
	}
	return result, errors.Join(errs...)
}

func (e *TriggerEngine) webhookRegistration(
	scope Scope,
	workspaceID string,
	endpoint ParsedWebhookEndpoint,
) (TriggerRegistration, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	if e.stopped {
		return TriggerRegistration{}, ErrTriggerEngineStopped
	}

	triggerID, ok := e.webhookIndex[strings.TrimSpace(endpoint.WebhookID)]
	if !ok {
		return TriggerRegistration{}, ErrWebhookTriggerNotRegistered
	}
	registration, ok := e.registrations[triggerID]
	if !ok {
		return TriggerRegistration{}, ErrWebhookTriggerNotRegistered
	}
	if registration.Trigger.Scope != scope ||
		strings.TrimSpace(registration.Trigger.WorkspaceID) != strings.TrimSpace(workspaceID) {
		return TriggerRegistration{}, ErrWebhookTriggerNotRegistered
	}
	if strings.TrimSpace(registration.Trigger.EndpointSlug) != strings.TrimSpace(endpoint.EndpointSlug) ||
		strings.TrimSpace(registration.Trigger.WebhookID) != strings.TrimSpace(endpoint.WebhookID) {
		return TriggerRegistration{}, ErrWebhookTriggerNotRegistered
	}
	return cloneTriggerRegistration(registration), nil
}

func (e *TriggerEngine) resolveWebhookSecret(ctx context.Context, trigger Trigger) (string, func(), error) {
	ref := strings.TrimSpace(trigger.WebhookSecretRef)
	if ref == "" {
		return "", func() {}, ErrWebhookSecretRequired
	}
	if err := vault.ValidateRefNamespace(ref, "automation"); err != nil {
		return "", func() {}, fmt.Errorf("%w: %w", ErrWebhookSecretRequired, err)
	}
	if e.webhookSecrets == nil {
		return "", func() {}, ErrWebhookSecretRequired
	}
	value, err := e.webhookSecrets.ResolveRef(ctx, ref)
	if err != nil {
		if errors.Is(err, vault.ErrSecretNotFound) || errors.Is(err, vault.ErrMissingSecret) {
			return "", func() {}, ErrWebhookSecretRequired
		}
		return "", func() {}, err
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return "", func() {}, ErrWebhookSecretRequired
	}
	return value, diagnostics.RegisterDynamicSecret(value), nil
}

func (e *TriggerEngine) validateWebhookRegistration(registration TriggerRegistration) error {
	if !strings.EqualFold(strings.TrimSpace(registration.Trigger.Event), triggerEventWebhook) {
		return nil
	}
	ref := strings.TrimSpace(registration.Trigger.WebhookSecretRef)
	if ref == "" {
		return ErrWebhookSecretRequired
	}
	if err := vault.ValidateRefNamespace(ref, "automation"); err != nil {
		return fmt.Errorf("%w: %w", ErrWebhookSecretRequired, err)
	}
	if e.webhookSecrets == nil {
		return ErrWebhookSecretRequired
	}
	return nil
}

func (e *TriggerEngine) ensureUniqueWebhookLocked(registration TriggerRegistration, allowTriggerID string) error {
	webhookID := strings.TrimSpace(registration.Trigger.WebhookID)
	if webhookID == "" {
		return nil
	}

	existingTriggerID, exists := e.webhookIndex[webhookID]
	if exists && existingTriggerID != strings.TrimSpace(allowTriggerID) {
		return ErrTriggerWebhookIDTaken
	}
	return nil
}

func (e *TriggerEngine) storeRegistrationLocked(registration TriggerRegistration) {
	previous := e.registrations[registration.Trigger.ID]
	if !sameTriggerLimit(&previous.Trigger, &registration.Trigger) {
		delete(e.fireLimitHolds, registration.Trigger.ID)
	}
	e.registrations[registration.Trigger.ID] = cloneTriggerRegistration(registration)
	if webhookID := strings.TrimSpace(registration.Trigger.WebhookID); webhookID != "" {
		e.webhookIndex[webhookID] = registration.Trigger.ID
	}
}

func (e *TriggerEngine) deleteWebhookIndexLocked(triggerID string) {
	registration, ok := e.registrations[strings.TrimSpace(triggerID)]
	if !ok {
		return
	}
	if webhookID := strings.TrimSpace(registration.Trigger.WebhookID); webhookID != "" {
		delete(e.webhookIndex, webhookID)
	}
}
