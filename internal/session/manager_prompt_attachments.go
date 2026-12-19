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
	annotations, err := encodeBrowserAnnotations(opts.BrowserAnnotations)
	if err != nil {
		return promptRequest{}, err
	}
	refs := LinkBrowserAttachments(opts.BrowserAnnotations, cloneAttachmentMeta(opts.Attachments))
	allowEmpty := len(refs) > 0 || annotations != "" || opts.Mode == BusyInputModeInterrupt
	req, err := m.parsePromptRequestWithMessagePolicy(ctx, id, PromptOpts{
		Message:         opts.Message,
		TurnSource:      TurnSourceUser,
		DeliveryContext: opts.DeliveryContext,
	}, allowEmpty)
	if err != nil {
		return promptRequest{}, err
	}
	// Preserve the exact argument bytes for component prompts and forced commands.
	if strings.TrimSpace(opts.Message) != "" && (opts.Origin.IsComponent() || opts.ForceAgentCommand) {
		req.message = opts.Message
		req.authoredMessage = opts.Message
	}
	req.attachments = refs
	req.browserAnnotationsJSON = annotations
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
	if err := validateBrowserCrops(req.browserAnnotationsJSON, attachments); err != nil {
		return err
	}
	if !req.hasPromptAdmissionIdentity() {
		req.browserAnnotationsJSON, err = redactBrowserAnnotations(req.browserAnnotationsJSON)
		if err != nil {
			return err
		}
	}
	req.attachments = attachments
	return nil
}
