package terminal

import (
	"context"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/credential"
)

// CredentialPrompt binds an approval to the current hidden request of the originating session.
func (m *Service) CredentialPrompt(
	ctx context.Context,
	caller credential.Caller,
	terminalID string,
) (credential.Prompt, error) {
	if err := ctx.Err(); err != nil {
		return credential.Prompt{}, err
	}
	item, err := m.lookup(terminalKey{workspaceID: caller.WorkspaceID, profileID: caller.ProfileID, id: ID(terminalID)})
	if err != nil {
		return credential.Prompt{}, credential.ErrPromptMissing
	}
	pending, err := item.credentialPrompt(caller.SessionID, "")
	if err != nil {
		return credential.Prompt{}, err
	}
	info := item.Info()
	program := info.Shell
	if info.Foreground != nil {
		program = info.Foreground.Command
	}
	return credential.Prompt{InputRequestID: string(pending.ID), Program: program, Excerpt: pending.PromptExcerpt}, nil
}

func (s *session) credentialPrompt(sessionID string, id InputRequestID) (*PendingInputRequest, error) {
	if sessionID == "" || s.origin.SessionID != sessionID {
		return nil, credential.ErrPromptMissing
	}
	registry := s.manager.inputs
	registry.mu.Lock()
	defer registry.mu.Unlock()
	for _, pending := range registry.pending {
		p := pending.projection
		if pending.session != s || pending.resolving || p.Source != InputSourceDetected || (id != "" && id != p.ID) {
			continue
		}
		if !p.Redacted {
			return nil, credential.ErrPromptVisible
		}
		return &p, nil
	}
	return nil, credential.ErrPromptMissing
}

func (s *session) answerCredential(
	ctx context.Context,
	actor Actor,
	id InputRequestID,
	ref credential.Ref,
) (*InputOutcome, error) {
	if strings.TrimSpace(string(ref)) == "" {
		return nil, credential.ErrRefInvalid
	}
	if !validRunActor(actor) {
		return nil, credential.ErrSessionRequired
	}
	pending, err := s.credentialPrompt(actor.SessionID, id)
	if err != nil {
		return nil, err
	}
	if s.secrets.Load() == nil {
		s.secrets.CompareAndSwap(nil, &credentialFilter{})
	}
	filter := s.secrets.Load()
	filter.gate.Lock()
	defer filter.gate.Unlock()
	if _, err := s.credentialPrompt(actor.SessionID, pending.ID); err != nil {
		return nil, err
	}
	destination := credential.Destination{TerminalID: string(pending.TerminalID)}
	delivery, err := s.manager.beginDelivery(
		ctx,
		credential.Caller{SessionID: actor.SessionID, ProfileID: actor.ProfileID, WorkspaceID: pending.WorkspaceID},
		pending.TerminalID,
		destination,
		pending.ID,
		[]credential.FieldBinding{{Ref: ref, Prompt: true}},
		filter,
	)
	if err != nil {
		return nil, err
	}
	outcome, err := s.answerInput(delivery.request, actor, pending.ID, []byte(delivery.input.Reveal()), delivery)
	code := ""
	if err != nil {
		code = "terminal_input_failed"
		switch {
		case errors.Is(err, ErrInputRequiresHidden):
			err = credential.ErrPromptVisible
		case errors.Is(err, ErrInputSuperseded),
			errors.Is(err, ErrInputAnswered),
			errors.Is(err, ErrInputNotFound),
			errors.Is(err, ErrInputResolved),
			errors.Is(err, ErrInputResolving),
			errors.Is(err, errPromptEnded),
			errors.Is(err, ErrExited):
			err = credential.ErrPromptMissing
		default:
			// A partial write error contains the length of the secret.
			err = errors.New("terminal: cannot deliver the credential")
		}
		if typed, ok := errors.AsType[*credential.Error](err); ok {
			code = typed.Code
		}
	}
	delivery.finish(ctx, s.manager, code)
	if err != nil {
		return nil, err
	}
	outcome.DeliveredBytes = 0
	return outcome, nil
}
