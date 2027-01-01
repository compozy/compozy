package automation

import (
	"context"

	"errors"
	"fmt"

	"strings"
	"sync"

	"time"

	"github.com/compozy/compozy/internal/admission"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

// Start validates the runtime start contract. Trigger matching is synchronous so no background work begins here.
func (e *TriggerEngine) Start(ctx context.Context) error {
	if ctx == nil {
		return errors.New("automation: trigger engine start context is required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.stopped {
		return ErrTriggerEngineStopped
	}
	return nil
}

// Shutdown marks the runtime as stopped and clears registered triggers.
func (e *TriggerEngine) Shutdown(ctx context.Context) error {
	if ctx == nil {
		return errors.New("automation: trigger engine shutdown context is required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	e.stopped = true
	e.registrations = make(map[string]TriggerRegistration)
	e.webhookIndex = make(map[string]string)
	e.deliveries = make(map[string]time.Time)
	e.fireLimitHolds = make(map[string]time.Time)
	return nil
}

// replaceRegistrations installs the validated indexes from an unpublished projection.
// The manager serializes publication. The staged engine takes the old indexes for disposal.
func (e *TriggerEngine) replaceRegistrations(staged *TriggerEngine) {
	staged.mu.Lock()
	defer staged.mu.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()

	e.registrations, staged.registrations = staged.registrations, e.registrations
	e.webhookIndex, staged.webhookIndex = staged.webhookIndex, e.webhookIndex
	for id := range e.fireLimitHolds {
		previous := staged.registrations[id]
		current, registered := e.registrations[id]
		if !registered || !sameTriggerLimit(&previous.Trigger, &current.Trigger) {
			delete(e.fireLimitHolds, id)
		}
	}
}

// Register adds a new trigger definition to the runtime.
func (e *TriggerEngine) Register(registration TriggerRegistration) error {
	normalized, err := normalizeTriggerRegistration(registration)
	if err != nil {
		return err
	}
	if err := e.validateWebhookRegistration(normalized); err != nil {
		return err
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	if e.stopped {
		return ErrTriggerEngineStopped
	}
	if _, exists := e.registrations[normalized.Trigger.ID]; exists {
		return fmt.Errorf("%w: %s", ErrTriggerAlreadyRegistered, normalized.Trigger.ID)
	}
	if err := e.ensureUniqueWebhookLocked(normalized, ""); err != nil {
		return err
	}

	e.storeRegistrationLocked(normalized)
	return nil
}

// Update replaces an existing trigger registration.
func (e *TriggerEngine) Update(registration TriggerRegistration) error {
	normalized, err := normalizeTriggerRegistration(registration)
	if err != nil {
		return err
	}
	if err := e.validateWebhookRegistration(normalized); err != nil {
		return err
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	if e.stopped {
		return ErrTriggerEngineStopped
	}
	if _, exists := e.registrations[normalized.Trigger.ID]; !exists {
		return fmt.Errorf("%w: %s", ErrTriggerNotFound, normalized.Trigger.ID)
	}
	if err := e.ensureUniqueWebhookLocked(normalized, normalized.Trigger.ID); err != nil {
		return err
	}

	e.deleteWebhookIndexLocked(normalized.Trigger.ID)
	e.storeRegistrationLocked(normalized)
	return nil
}

// Unregister removes one trigger registration by id.
func (e *TriggerEngine) Unregister(id string) error {
	trimmedID := strings.TrimSpace(id)
	if trimmedID == "" {
		return errors.New("automation: trigger id is required")
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	if e.stopped {
		return ErrTriggerEngineStopped
	}
	if _, exists := e.registrations[trimmedID]; !exists {
		return fmt.Errorf("%w: %s", ErrTriggerNotFound, trimmedID)
	}

	e.deleteWebhookIndexLocked(trimmedID)
	delete(e.registrations, trimmedID)
	delete(e.fireLimitHolds, trimmedID)
	return nil
}

// Fire matches one normalized activation envelope against all registered triggers.
func (e *TriggerEngine) Fire(ctx context.Context, envelope ActivationEnvelope) (TriggerResult, error) {
	if ctx == nil {
		return TriggerResult{}, errors.New("automation: trigger fire context is required")
	}
	registrations, err := e.matchActivation(ctx, envelope)
	if err != nil {
		return TriggerResult{}, err
	}
	return e.dispatchPreMatched(ctx, envelope, registrations)
}

// FireSessionCreated normalizes a session-created lifecycle event and routes it through the shared matching path.
func (e *TriggerEngine) FireSessionCreated(ctx context.Context, sess *session.Session) (TriggerResult, error) {
	envelope, err := sessionEnvelope(sessionEventCreated, sess)
	if err != nil {
		return TriggerResult{}, err
	}
	return e.Fire(ctx, envelope)
}

// FireSessionStopped normalizes a session-stopped lifecycle event and routes it through the shared matching path.
func (e *TriggerEngine) FireSessionStopped(ctx context.Context, sess *session.Session) (TriggerResult, error) {
	envelope, err := sessionEnvelope(sessionEventStopped, sess)
	if err != nil {
		return TriggerResult{}, err
	}
	return e.Fire(ctx, envelope)
}

// FireHookCompletion normalizes one hook-completion telemetry record into the shared matching path.
func (e *TriggerEngine) FireHookCompletion(
	ctx context.Context,
	sessionID string,
	record hookspkg.HookRunRecord,
) (TriggerResult, error) {
	if ctx == nil {
		return TriggerResult{}, errors.New("automation: trigger fire context is required")
	}
	envelope, err := e.hookCompletionEnvelope(ctx, sessionID, record)
	if err != nil {
		return TriggerResult{}, err
	}
	return e.Fire(ctx, envelope)
}

// HandleWebhook authenticates, normalizes, and dispatches one webhook delivery.
func (e *TriggerEngine) HandleWebhook(ctx context.Context, request WebhookRequest) (TriggerResult, error) {
	return e.handleWebhook(ctx, request, nil)
}

// handleWebhook reports the stored run of an agent-session target to onReserved before its session starts.
func (e *TriggerEngine) handleWebhook(
	ctx context.Context,
	request WebhookRequest,
	onReserved func(Run),
) (TriggerResult, error) {
	if ctx == nil {
		return TriggerResult{}, errors.New("automation: webhook context is required")
	}
	registration, forgetSecret, err := e.authenticateWebhook(ctx, request)
	if err != nil {
		return TriggerResult{}, err
	}
	defer forgetSecret()
	if !registration.Trigger.Enabled {
		return TriggerResult{}, ErrWebhookTriggerDisabled
	}
	if e.localExecution != nil {
		if err := e.localExecution(); err != nil {
			return TriggerResult{}, err
		}
	}
	if request.Admit != nil {
		admit := func(ctx context.Context) error { return request.Admit(ctx, registration.Trigger) }
		if err := admit(ctx); err != nil {
			return TriggerResult{}, err
		}
		ctx = store.ContextWithMutationCommitFence(ctx, admit)
	}
	releaseAdmission := sync.OnceFunc(admission.Track(e.workAdmission))
	defer releaseAdmission()
	if err := admission.CheckRuntime(ctx, e.workAdmission); err != nil {
		return TriggerResult{}, fmt.Errorf("automation: admit webhook delivery: %w", err)
	}
	claim, err := e.claimWebhookDelivery(ctx, registration.Trigger, request)
	if err != nil {
		return TriggerResult{}, err
	}

	envelope, err := webhookEnvelope(request, registration.Trigger)
	if err != nil {
		e.releaseWebhookDelivery(ctx, claim)
		return TriggerResult{}, err
	}
	if !registrationPassesFilter(registration, envelope) {
		err := e.saveFiltered(ctx, &registration.Trigger, envelope, &request)
		e.releaseWebhookDelivery(ctx, claim)
		return TriggerResult{Runs: []Run{}}, err
	}
	// Once an attempt records the run, the dispatcher tracks subsequent attempts independently.
	result, err := e.dispatchMatches(ctx, envelope, []TriggerRegistration{registration}, triggerDispatchOptions{
		filter:        true,
		reservedRun:   claim.reservedRun,
		onRunRecorded: releaseAdmission,
		onReserved:    onReserved,
	})
	if len(result.Runs) == 0 {
		e.releaseWebhookDelivery(ctx, claim)
	}
	return result, err
}

// authenticateWebhook resolves the endpoint and proves that the owner of its secret signed the request.
// The secret stays registered for redaction until the caller calls the returned function.
func (e *TriggerEngine) authenticateWebhook(
	ctx context.Context,
	request WebhookRequest,
) (TriggerRegistration, func(), error) {
	if err := request.Validate(triggerEventWebhook); err != nil {
		return TriggerRegistration{}, nil, err
	}
	parsed, err := ParseWebhookEndpoint(request.Endpoint)
	if err != nil {
		return TriggerRegistration{}, nil, err
	}
	registration, err := e.webhookRegistration(request.Scope, request.WorkspaceID, parsed)
	if err != nil {
		return TriggerRegistration{}, nil, err
	}
	if err := ValidateWebhookTimestamp(request.Timestamp, e.now(), e.webhookFreshnessWindow); err != nil {
		return TriggerRegistration{}, nil, err
	}
	webhookSecret, forgetSecret, err := e.resolveWebhookSecret(ctx, registration.Trigger)
	if err != nil {
		return TriggerRegistration{}, nil, err
	}
	if err := validateWebhookDelivery(webhookSecret, request); err != nil {
		forgetSecret()
		return TriggerRegistration{}, nil, err
	}
	return registration, forgetSecret, nil
}
