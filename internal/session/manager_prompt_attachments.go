package session

import (
	"context"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/acp"
)

func (m *Manager) parseSendPromptRequest(
	ctx context.Context,
	id string,
	opts SendPromptOpts,
) (promptRequest, error) {
	attachments := cloneAttachmentMeta(opts.Attachments)
	message := strings.TrimSpace(opts.Message)
	if message == "" && len(attachments) == 0 {
		if opts.Mode == BusyInputModeInterrupt {
			return m.parsePromptRequestWithMessagePolicy(ctx, id, PromptOpts{TurnSource: TurnSourceUser}, true)
		}
		return promptRequest{}, errors.New("session: prompt message is required")
	}
	if message != "" {
		req, err := m.parsePromptRequest(ctx, id, PromptOpts{
			Message:         opts.Message,
			TurnSource:      TurnSourceUser,
			DeliveryContext: opts.DeliveryContext,
		})
		if err != nil {
			return promptRequest{}, err
		}
		// A forced agent command owns its exact text: the operator's argument
		// suffix keeps its bytes, so ordinary prompt trimming never applies.
		if opts.Origin.IsComponent() || opts.ForceAgentCommand {
			req.message = opts.Message
			req.authoredMessage = opts.Message
		}
		req.attachments = attachments
		return req, nil
	}
	return m.parseAttachmentOnlyPromptRequest(ctx, id, opts, attachments)
}

func (m *Manager) parseAttachmentOnlyPromptRequest(
	ctx context.Context,
	id string,
	opts SendPromptOpts,
	attachments []AttachmentMeta,
) (promptRequest, error) {
	req, err := m.parsePromptRequestWithMessagePolicy(ctx, id, PromptOpts{
		TurnSource:      TurnSourceUser,
		DeliveryContext: opts.DeliveryContext,
	}, true)
	if err != nil {
		return promptRequest{}, err
	}
	req.attachments = attachments
	return req, nil
}

func (m *Manager) preparePromptRequestAttachments(
	ctx context.Context,
	session *Session,
	proc *AgentProcess,
	req promptRequest,
) ([]acp.PromptAttachment, error) {
	if err := validatePromptAttachmentCaps(req.attachments, proc.CapsSnapshot()); err != nil {
		return nil, err
	}
	attachments, err := m.resolvePromptAttachments(
		ctx,
		session.WorkspaceID,
		session.ID,
		req.attachments,
		proc.CapsSnapshot(),
	)
	if err != nil {
		return nil, err
	}
	if !defersPromptDispatchCommit(req) {
		if err := commitPromptDispatch(ctx, req.commitDispatch); err != nil {
			return nil, err
		}
	}
	return attachments, nil
}

// defersPromptDispatchCommit reports that the pre-submit hook must accept the
// message before the durable dispatch commit. Ordinary prompts, including
// agent commands detected from plain text, keep their last-before-driver commit
// so the reply watch survives a hook fault. Forced commands and maintenance
// own exact command text, so a hook refusal must surface before the at-most-once
// boundary.
func defersPromptDispatchCommit(req promptRequest) bool {
	return req.forceAgentCommand || req.delivery == PromptDeliveryMaintenance
}

func (m *Manager) canonicalizePromptRequestAttachments(
	ctx context.Context,
	workspaceID string,
	sessionID string,
	req *promptRequest,
) error {
	if req == nil {
		return errors.New("session: prompt request is required")
	}
	attachments, err := m.canonicalPromptAttachments(ctx, workspaceID, sessionID, req.attachments)
	if err != nil {
		return err
	}
	req.attachments = attachments
	return nil
}
