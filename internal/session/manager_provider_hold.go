package session

import (
	"context"

	"github.com/compozy/compozy/internal/acp"
)

// SteerProviderHold queues the notice before it tries injection. If the turn ends, the next turn reads it.
func (m *Manager) SteerProviderHold(ctx context.Context, id, turnID, approvalID, message string) error {
	entry, err := m.EnqueueSyntheticWake(ctx, id, SyntheticPromptOpts{
		MessageID: "deferred:" + approvalID + ":" + turnID, Message: message,
		Metadata: acp.PromptSyntheticMeta{Kind: "provider_hold", Reason: "awaiting_approval", RequestID: approvalID},
	})
	if err != nil {
		return err
	}
	// Never wait for a provider that is itself waiting for the permission response.
	m.startTrackedPromptTask(func() {
		target, ok := m.Get(id)
		if !ok || target.CurrentTurnID() != turnID {
			return
		}
		if _, ok := m.injectedSteerer(target.processHandle()); ok {
			m.promoteQueuedInput(m.fallbackLifecycleContext(), target, &entry, turnID)
		}
	})
	return nil
}
