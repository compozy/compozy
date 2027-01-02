package automation

import (
	"context"
	"errors"
	"strings"

	modelpkg "github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

// Triggers returns overlay-aware trigger definitions from persistence.
func (m *Manager) Triggers(ctx context.Context) ([]Trigger, error) {
	return m.loadEffectiveTriggers(ctx, TriggerListQuery{ReadScope: store.ReadScope{AllProfiles: true}})
}

// ListTriggers returns overlay-aware trigger definitions using the supplied
// filters.
func (m *Manager) ListTriggers(ctx context.Context, query TriggerListQuery) (TriggerListPage, error) {
	if ctx == nil {
		return TriggerListPage{}, errors.New("automation: list triggers context is required")
	}
	page, err := m.loadEffectiveTriggerPage(ctx, modelpkg.TriggerListQueryWithDefaultLimit(query))
	if err != nil {
		return TriggerListPage{}, err
	}
	for i := range page.Triggers {
		if err := m.templateDisabledReason(ctx, &page.Triggers[i]); err != nil {
			return TriggerListPage{}, err
		}
	}
	return page, nil
}

// GetTrigger returns one overlay-aware trigger definition by id.
func (m *Manager) GetTrigger(ctx context.Context, id string) (Trigger, error) {
	if ctx == nil {
		return Trigger{}, errors.New("automation: get trigger context is required")
	}
	t, err := m.effectiveTrigger(ctx, strings.TrimSpace(id))
	if err != nil {
		return Trigger{}, err
	}
	if err := m.templateDisabledReason(ctx, &t); err != nil {
		return Trigger{}, err
	}
	return t, nil
}

// CreateTrigger stores a new dynamic trigger definition plus its write-only
// webhook secret value when applicable, then registers it into the runtime engine.
func (m *Manager) CreateTrigger(
	ctx context.Context,
	trigger Trigger,
	webhookSecret WebhookSecretWrite,
) (Trigger, error) {
	if ctx == nil {
		return Trigger{}, errors.New("automation: create trigger context is required")
	}
	if err := ValidateTriggerEvent(trigger.Event, "trigger"); err != nil {
		return Trigger{}, err
	}
	trigger.GrantCeiling = workspaceaccess.AuthoringCeiling(ctx, false)
	trigger.ProfileID = strings.TrimSpace(trigger.ProfileID)
	if trigger.ProfileID == "" {
		trigger.ProfileID = store.DefaultProfileID
	}
	if trigger.TemplateID != "" {
		if _, err := m.templateOwner(ctx, &trigger); err != nil {
			return Trigger{}, err
		}
	}
	if m.resourceDefinitionsEnabled() {
		return m.createTriggerResource(ctx, trigger, webhookSecret)
	}

	next := cloneTrigger(trigger)
	next.ProfileID = strings.TrimSpace(next.ProfileID)
	if next.ProfileID == "" {
		next.ProfileID = store.DefaultProfileID
	}
	if next.Source == "" {
		next.Source = JobSourceDynamic
	}
	if next.Source != JobSourceDynamic {
		return Trigger{}, ErrDefinitionReadOnly
	}
	if strings.TrimSpace(next.ID) == "" {
		generatedID, err := store.NewID("trg")
		if err != nil {
			return Trigger{}, errors.Join(errors.New("automation: generate trigger id"), err)
		}
		next.ID = generatedID
	}
	next = applyWebhookSecretRef(next, nil, &webhookSecret)
	if err := m.validateStoredTrigger(ctx, next); err != nil {
		return Trigger{}, err
	}

	created, err := m.store.CreateTrigger(ctx, next)
	if err != nil {
		return Trigger{}, err
	}
	created, err = m.ensureTriggerWebhookID(ctx, created)
	if err != nil {
		return Trigger{}, errors.Join(err, m.cleanupCreatedTrigger(ctx, created.ID))
	}
	if err := m.applyWebhookSecretWrite(ctx, created, webhookSecret); err != nil {
		return Trigger{}, errors.Join(err, m.cleanupCreatedTrigger(ctx, created.ID))
	}

	current, err := m.effectiveTriggerFromStored(ctx, created)
	if err != nil {
		return Trigger{}, errors.Join(err, m.cleanupCreatedTrigger(ctx, created.ID))
	}
	if err := m.applyTriggerToRuntime(current); err != nil {
		return Trigger{}, errors.Join(err, m.cleanupCreatedTrigger(ctx, created.ID))
	}

	return current, nil
}

// UpdateTrigger replaces one existing dynamic trigger definition.
func (m *Manager) UpdateTrigger(
	ctx context.Context,
	trigger Trigger,
	webhookSecret *WebhookSecretWrite,
) (Trigger, error) {
	if ctx == nil {
		return Trigger{}, errors.New("automation: update trigger context is required")
	}
	if err := ValidateTriggerEvent(trigger.Event, "trigger"); err != nil {
		return Trigger{}, err
	}
	if trigger.TemplateID != "" && trigger.Enabled {
		if _, err := m.templateOwner(ctx, &trigger); err != nil {
			return Trigger{}, err
		}
	}
	if m.resourceDefinitionsEnabled() {
		return m.updateTriggerResource(ctx, trigger, webhookSecret)
	}

	currentStored, err := m.store.GetTrigger(ctx, strings.TrimSpace(trigger.ID))
	if err != nil {
		return Trigger{}, err
	}
	if currentStored.Source != JobSourceDynamic {
		return Trigger{}, ErrDefinitionReadOnly
	}

	previousEffective, err := m.effectiveTriggerFromStored(ctx, currentStored)
	if err != nil {
		return Trigger{}, err
	}
	next := cloneTrigger(trigger)
	next.GrantCeiling, err = updatedTriggerGrant(ctx, currentStored, next)
	if err != nil {
		return Trigger{}, err
	}
	next.ID = currentStored.ID
	next.Source = currentStored.Source
	next.CreatedAt = currentStored.CreatedAt
	next = applyWebhookSecretRef(next, &currentStored, webhookSecret)
	if err := m.validateTriggerUpdate(ctx, currentStored, next); err != nil {
		return Trigger{}, err
	}

	updatedStored, err := m.store.UpdateTrigger(ctx, next)
	if err != nil {
		return Trigger{}, err
	}
	updatedStored, err = m.ensureTriggerWebhookID(ctx, updatedStored)
	if err != nil {
		if _, rollbackErr := m.store.UpdateTrigger(ctx, currentStored); rollbackErr != nil {
			return Trigger{}, errors.Join(err, rollbackErr)
		}
		return Trigger{}, err
	}
	if err := m.applyWebhookSecretWritePointer(ctx, updatedStored, webhookSecret); err != nil {
		if _, rollbackErr := m.store.UpdateTrigger(ctx, currentStored); rollbackErr != nil {
			return Trigger{}, errors.Join(err, rollbackErr)
		}
		return Trigger{}, err
	}
	if err := m.deleteSupersededOwnedWebhookSecret(ctx, currentStored, updatedStored); err != nil {
		return Trigger{}, err
	}

	return m.activateUpdatedTrigger(ctx, updatedStored, currentStored, previousEffective)
}

func (m *Manager) activateUpdatedTrigger(
	ctx context.Context,
	updatedStored, currentStored, previousEffective Trigger,
) (Trigger, error) {
	currentEffective, err := m.effectiveTriggerFromStored(ctx, updatedStored)
	if err != nil {
		if _, rollbackErr := m.store.UpdateTrigger(ctx, currentStored); rollbackErr != nil {
			return Trigger{}, errors.Join(err, rollbackErr)
		}
		return Trigger{}, err
	}
	if err := m.applyTriggerToRuntime(currentEffective); err != nil {
		if _, rollbackErr := m.store.UpdateTrigger(ctx, currentStored); rollbackErr != nil {
			return Trigger{}, errors.Join(err, rollbackErr)
		}
		if runtimeErr := m.applyTriggerToRuntime(previousEffective); runtimeErr != nil {
			return Trigger{}, errors.Join(err, runtimeErr)
		}
		return Trigger{}, err
	}

	return currentEffective, nil
}

func (m *Manager) validateTriggerUpdate(ctx context.Context, current Trigger, next Trigger) error {
	if err := ValidateImmutableTriggerTarget(current, next); err != nil {
		return err
	}
	return m.validateStoredTrigger(ctx, next)
}

func (m *Manager) validateStoredTrigger(ctx context.Context, next Trigger) error {
	if err := requireWebhookSecretRef(next); err != nil {
		return err
	}
	if err := next.Validate("trigger"); err != nil {
		return err
	}
	if err := ValidateTriggerAgentName(next, "trigger"); err != nil {
		return err
	}
	return m.validateTriggerLoopTarget(ctx, next)
}

// DeleteTrigger removes one dynamic trigger definition and clears any
// persisted webhook secret.
func (m *Manager) DeleteTrigger(ctx context.Context, id string) error {
	if ctx == nil {
		return errors.New("automation: delete trigger context is required")
	}
	if m.resourceDefinitionsEnabled() {
		return m.deleteTriggerResource(ctx, id)
	}

	currentStored, err := m.store.GetTrigger(ctx, strings.TrimSpace(id))
	if err != nil {
		return err
	}
	if currentStored.Source != JobSourceDynamic {
		return ErrDefinitionReadOnly
	}

	previousEffective, err := m.effectiveTriggerFromStored(ctx, currentStored)
	if err != nil {
		return err
	}
	engine := m.triggerEngineSnapshot()
	if engine != nil {
		if err := engine.Unregister(currentStored.ID); err != nil && !errors.Is(err, ErrTriggerNotFound) {
			return err
		}
	}

	if err := m.store.DeleteTrigger(ctx, currentStored.ID); err != nil {
		if runtimeErr := m.applyTriggerToRuntime(previousEffective); runtimeErr != nil {
			return errors.Join(err, runtimeErr)
		}
		return err
	}
	if err := m.deleteOwnedWebhookSecretIfPresent(ctx, currentStored); err != nil {
		return err
	}

	return nil
}
