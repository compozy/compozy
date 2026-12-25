package automation

import (
	"context"
	"errors"
	"strings"

	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/session"
)

// HandleWebhook validates, normalizes, and dispatches a webhook delivery
// through the running trigger engine. It answers when the run is accepted: the sender can
// disconnect, and the run continues.
func (m *Manager) HandleWebhook(ctx context.Context, request WebhookRequest) (TriggerResult, error) {
	engine, _, ok := m.triggerRuntime()
	if !ok {
		return TriggerResult{}, ErrManagerNotRunning
	}
	return m.dispatchUntilAccepted(ctx, func(ctx context.Context, accepted func(Run)) (TriggerResult, error) {
		return engine.handleWebhook(ctx, request, accepted)
	})
}

// FireExtensionTrigger routes one extension-originated ext.* event through the shared trigger engine.
// It answers when every matched run is accepted or refused.
func (m *Manager) FireExtensionTrigger(ctx context.Context, request ExtensionTriggerRequest) (TriggerResult, error) {
	if err := request.Validate("extension_trigger"); err != nil {
		return TriggerResult{}, err
	}

	engine, _, ok := m.triggerRuntime()
	if !ok {
		return TriggerResult{}, ErrManagerNotRunning
	}

	envelope := ActivationEnvelope{
		Kind:        strings.TrimSpace(request.Event),
		Scope:       request.Scope,
		WorkspaceID: strings.TrimSpace(request.WorkspaceID),
		Source:      ActivationSourceExtension,
		Data:        cloneJSONMap(request.Payload),
	}
	if envelope.Data == nil {
		envelope.Data = map[string]any{}
	}
	registrations, err := engine.matchActivation(envelope)
	if err != nil {
		return TriggerResult{}, err
	}
	result := TriggerResult{Matched: len(registrations), Runs: make([]Run, 0, len(registrations))}
	var errs []error
	for index := range registrations {
		outcome, dispatchErr := m.dispatchUntilAccepted(
			ctx,
			func(ctx context.Context, accepted func(Run)) (TriggerResult, error) {
				return engine.dispatchMatches(
					ctx, envelope, registrations[index:index+1], triggerDispatchOptions{onReserved: accepted},
				)
			},
		)
		result.Runs = append(result.Runs, outcome.Runs...)
		if dispatchErr != nil {
			errs = append(errs, dispatchErr)
		}
	}
	return result, errors.Join(errs...)
}

// SessionObserver exposes the existing session notifier seam for automation
// trigger ingress.
func (m *Manager) SessionObserver() session.Notifier {
	return managerSessionObserver{manager: m}
}

// HookTelemetrySink exposes the existing hook telemetry sink seam for
// hook-completion trigger ingress.
func (m *Manager) HookTelemetrySink() hookspkg.TelemetrySink {
	return managerHookTelemetrySink{manager: m}
}
