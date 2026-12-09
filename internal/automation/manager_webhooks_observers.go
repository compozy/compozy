package automation

import (
	"context"
	"strings"

	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/session"
)

// HandleWebhook validates, normalizes, and dispatches a webhook delivery
// through the running trigger engine.
func (m *Manager) HandleWebhook(ctx context.Context, request WebhookRequest) (TriggerResult, error) {
	engine, runtimeCtx, ok := m.triggerRuntime()
	if !ok {
		return TriggerResult{}, ErrManagerNotRunning
	}
	mergedCtx, cancel := mergedRuntimeContext(ctx, runtimeCtx)
	defer cancel()
	return engine.HandleWebhook(mergedCtx, request)
}

// FireExtensionTrigger routes one extension-originated ext.* event through the shared trigger engine.
func (m *Manager) FireExtensionTrigger(ctx context.Context, request ExtensionTriggerRequest) (TriggerResult, error) {
	if err := request.Validate("extension_trigger"); err != nil {
		return TriggerResult{}, err
	}

	engine, runtimeCtx, ok := m.triggerRuntime()
	if !ok {
		return TriggerResult{}, ErrManagerNotRunning
	}

	mergedCtx, cancel := mergedRuntimeContext(ctx, runtimeCtx)
	defer cancel()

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
	return engine.Fire(mergedCtx, envelope)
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
