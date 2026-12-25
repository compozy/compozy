package automation

import (
	"context"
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
// It answers when every matched run ends. A canceled call also cancels its runs.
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
	// Extension authors read the final status of each run, so this dispatch never reports an early answer.
	return m.dispatchUntilAccepted(ctx, func(ctx context.Context, _ func(Run)) (TriggerResult, error) {
		return engine.Fire(ctx, envelope)
	})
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
