package terminal

import (
	"context"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/credential"
)

type credentialRequester interface {
	Request(context.Context, credential.Caller, credential.RequestInput) (credential.Request, error)
}

func (r ExecRequest) operatorCredentialRun() bool {
	return r.previous != nil && !r.automatic && r.Actor.Kind == ActorKindHuman && len(r.Credentials) > 0
}

func (r ExecRequest) commandCredentialCaller() (credential.Caller, error) {
	a := r.Actor
	caller := credential.Caller{SessionID: a.SessionID, ProfileID: a.ProfileID, WorkspaceID: r.WS}
	if r.operatorCredentialRun() {
		p := r.previous
		if a.ID != OperatorActorID || p.OwnerKind != sessionOwnerKind || p.SessionID == "" ||
			p.OwnerRef != p.SessionID || p.ProfileID != a.ProfileID || p.WorkspaceID != r.WS ||
			p.WorktreeID != r.Worktree || p.Cwd != r.Cwd || p.State != EndedState {
			return credential.Caller{}, credential.ErrOwnerUnavailable
		}
		caller.SessionID = p.SessionID
		return caller, nil
	}
	if !validRunActor(a) && (!a.relaunch || a.Kind != ActorKindAgent || a.SessionID == "") {
		return credential.Caller{}, credential.ErrSessionRequired
	}
	return caller, nil
}

// Only the root resolver and the move guard need the owner's identity. The operator starts the process.
func (m *Service) commandOwner(ctx context.Context, r ExecRequest) (Actor, error) {
	if r.Actor.Kind != ActorKindHuman || len(r.Credentials) == 0 {
		return r.Actor, nil
	}
	r.WS = terminalWorkspaceID(r.WS)
	caller, err := r.commandCredentialCaller()
	if err != nil {
		return Actor{}, err
	}
	if err := validateCredentialBindings(r); err != nil {
		return Actor{}, err
	}
	for _, binding := range r.Credentials {
		if binding.Stdin {
			return Actor{}, credential.ErrBindingInvalid
		}
	}
	authority, err := m.authority(ctx, r)
	if err != nil {
		return Actor{}, credentialOwnerError(err)
	}
	if authority.Agent == "" {
		return Actor{}, credential.ErrOwnerUnavailable
	}
	return Actor{Kind: ActorKindAgent, ID: authority.Agent, SessionID: caller.SessionID,
		ProfileID: caller.ProfileID, relaunch: true}, nil
}

func credentialOwnerError(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, ErrServiceUnavailable) || errors.Is(err, ErrPolicyDenied) {
		return err
	}
	return credential.ErrOwnerUnavailable
}

func (r ExecRequest) credentialDestination(cwd string) credential.Destination {
	return credential.Destination{Command: &credential.Command{
		Command: strings.TrimSpace(r.Command), Args: r.Args, Cwd: cwd, Env: r.Env, Visible: r.Visible,
	}}
}

func (m *Service) authorizeCredentialRun(
	ctx context.Context, req *ExecRequest, authority RelaunchAuthority, classification CommandClassification, ask bool,
) error {
	caller, err := req.commandCredentialCaller()
	if err != nil {
		return err
	}
	m.mu.RLock()
	requester, ok := m.credentials.(credentialRequester)
	m.mu.RUnlock()
	if !ok {
		return credential.ErrSourceUnavailable
	}
	// Request reuses an active grant or a pending request. Neither a refusal nor a wait consumes the run.
	access, err := requester.Request(ctx, caller, credential.RequestInput{
		SessionID: caller.SessionID, Fields: req.Credentials, Use: req.credentialDestination(req.Cwd),
		Purpose: "Run the saved terminal command again.",
	})
	if errors.Is(err, credential.ErrSessionRequired) {
		return credential.ErrOwnerUnavailable
	}
	if err != nil {
		return err
	}
	if access.Status == credential.RequestPending {
		return credential.ErrApprovalPending
	}
	if access.Status != credential.RequestApproved || access.Grant == nil {
		return credential.ErrApprovalRequired
	}
	if ask {
		if m.execApprovals == nil {
			return ErrApprovalRequired
		}
		prompt := *req
		prompt.Actor.SessionID = caller.SessionID
		approval, err := m.execApprovals.AuthorizeTerminalExec(ctx, prompt, classification)
		if err != nil {
			return err
		}
		if strings.TrimSpace(approval) == "" || approval == ApprovalInspection {
			return ErrApprovalRequired
		}
		req.Approval = approval
	}
	current, err := m.authority(ctx, *req)
	if err != nil {
		return credentialOwnerError(err)
	}
	if current != authority {
		return ErrPolicyDenied
	}
	return nil
}
