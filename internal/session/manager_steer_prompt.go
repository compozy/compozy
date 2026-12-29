package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// SteerPrompt durably accepts guidance that replaces the fenced active turn.
func (m *Manager) SteerPrompt(ctx context.Context, id string, opts SteerPromptOpts) (SendPromptResult, error) {
	if m == nil {
		return SendPromptResult{}, errors.New("session: manager is required")
	}
	if ctx == nil {
		return SendPromptResult{}, errors.New("session: steer prompt context is required")
	}
	sender, err := m.steerPromptSender(ctx, &opts)
	if err != nil {
		return SendPromptResult{}, err
	}
	operation := promptMoveOperation(opts.Caller)
	ctx, releaseMove, err := m.guardMove(ctx, id, operation)
	if err != nil {
		return SendPromptResult{}, err
	}
	defer releaseMove()
	if err := validateCommandIngress(opts.AllowCommands, opts.Caller); err != nil {
		return SendPromptResult{}, err
	}
	req, err := m.parseSendPromptRequest(ctx, id, SendPromptOpts{
		Message: opts.Message, Attachments: opts.Attachments, BrowserAnnotations: opts.BrowserAnnotations,
	})
	if err != nil {
		return SendPromptResult{}, err
	}
	if err := req.bindMessageSender(ctx, &sender); err != nil {
		return SendPromptResult{}, err
	}
	req.meta.Origin = sender.Origin
	req.messageID = strings.TrimSpace(opts.MessageID)
	req.idempotencyKey = strings.TrimSpace(opts.IdempotencyKey)
	req.expectedTurnID = strings.TrimSpace(opts.ExpectedTurnID)
	req.runtime = cloneRuntimeSelection(opts.Runtime)
	if opts.AllowCommands {
		if err := m.preparePromptSkillInvocations(ctx, &req); err != nil {
			return SendPromptResult{}, err
		}
	}
	req.humanIngress = humanPromptCaller(opts.Caller)
	req.appIngress = opts.Caller.AppIngress
	m.prepareMentions(ctx, &req)
	if err := req.validatePromptAdmissionIdentity(); err != nil {
		return SendPromptResult{}, err
	}
	if err := m.preparePromptToolGrants(ctx, &req); err != nil {
		return SendPromptResult{}, err
	}
	session, err := m.lookupPromptSession(ctx, req.target)
	if err != nil {
		return SendPromptResult{}, err
	}
	if req.hasPromptAdmissionIdentity() {
		req.runtime, err = m.resolvePromptRuntimeAtAdmission(ctx, session, nil)
		if err != nil {
			return SendPromptResult{}, err
		}
		return m.submitAdmittedSteerCommand(ctx, session, req)
	}
	if err := m.canonicalizePromptRequestAttachments(ctx, session.WorkspaceID, session.ID, &req); err != nil {
		return SendPromptResult{}, err
	}
	if !session.IsPrompting() {
		return SendPromptResult{}, fmt.Errorf("%w: %s", ErrPromptNotInProgress, session.ID)
	}
	result, err := m.stageSteerPrompt(ctx, session, req)
	if err == nil && operation == moveHumanPrompt {
		m.onMovePromptResult(ctx, session.ID, result)
	}
	return result, err
}

func (m *Manager) steerPromptSender(ctx context.Context, opts *SteerPromptOpts) (SendPromptOpts, error) {
	var sender SendPromptOpts
	if remote := ActingRemoteCaller(ctx); remote != nil {
		origin, err := m.RemoteMessageOrigin(remote, "", false)
		if err != nil {
			return SendPromptOpts{}, err
		}
		if strings.TrimSpace(opts.MessageID) == "" || strings.TrimSpace(opts.IdempotencyKey) == "" {
			return SendPromptOpts{}, errors.New("session: a remote steer requires both message identifiers")
		}
		sender.Origin = origin
		opts.MessageID, opts.IdempotencyKey = RemoteMessageIDs(remote, opts.MessageID, opts.IdempotencyKey)
		opts.AllowCommands = false
		opts.Caller = PromptCaller{Kind: "agent", ID: remote.SessionID, Source: "steer"}
	}
	return sender, nil
}
