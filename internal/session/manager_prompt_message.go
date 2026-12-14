package session

import (
	"context"
	"fmt"
	"strings"

	commandpkg "github.com/compozy/compozy/internal/command"
	"github.com/compozy/compozy/internal/mention"
)

// preparePromptRequestMessage resolves the message the turn delivers. The
// pre-submit hook runs on every delivery, so a denial always blocks the turn
// and a rewrite of a command-owned text is refused instead of replacing it.
func (m *Manager) preparePromptRequestMessage(
	ctx context.Context,
	session *Session,
	req *promptRequest,
) (string, error) {
	if err := m.validateSpawnWake(ctx, session.ID, req.meta.Synthetic); err != nil {
		return "", err
	}
	if req.delivery == PromptDeliveryMaintenance {
		// Maintenance commands run the pre-submit hook so it can deny the turn.
		// A rewrite means the daemon-owned command is no longer the one that was
		// requested, so it is refused instead of silently replaced.
		message, err := m.dispatchInputPreSubmit(
			ctx,
			session,
			req.turnID,
			req.turnSource,
			req.message,
			req.attachments,
			req.mentions,
		)
		if err != nil {
			return "", err
		}
		if message != req.authoredMessage {
			return "", fmt.Errorf("%w: %s", ErrCommandRewritten, firstCommandToken(message))
		}
		return message, nil
	}
	message, err := m.dispatchInputPreSubmit(
		ctx,
		session,
		req.turnID,
		req.turnSource,
		req.message,
		req.attachments,
		req.mentions,
	)
	if err != nil {
		return "", err
	}
	if err := m.prepareAgentCommandDelivery(ctx, req, message); err != nil {
		return "", err
	}
	if req.delivery == PromptDeliveryAgentCommand && !req.forceAgentCommand {
		// A command detected from ordinary prompt text keeps the ordinary
		// normalization. A forced command owns its exact authored bytes, so its
		// argument suffix reaches the agent unchanged.
		message = strings.TrimSpace(message)
	}
	req.skillInvocations = commandpkg.ReconcileInvocations(message, req.skillInvocations)
	// A hook rewrite keeps only admitted mentions whose exact token is still present; it never adds one.
	// Survivors keep their authored-text offsets, which the transcript displays.
	req.mentions = mention.Reconcile(message, req.mentions)
	return message, nil
}
