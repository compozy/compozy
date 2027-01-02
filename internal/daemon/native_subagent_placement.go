package daemon

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/delegation"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/worktree"
)

func (n *daemonNativeTools) placeSubagent(
	ctx context.Context,
	scope toolspkg.Scope,
	req *session.SubagentRequest,
) error {
	switch req.Computer {
	case "", string(computers.LocalID):
		return nil
	case computers.AutoPlacement:
		return &session.SubagentError{Code: subagentInvalidRequestCode, Message: "Select a computer by name or ID."}
	}
	id := remoteproto.ComputerID(req.Computer)
	parent, err := n.deps.Sessions.Status(ctx, req.Caller.SessionID)
	if err != nil {
		return err
	}
	if parent == nil {
		return session.ErrSubagentParentNotActive
	}
	remote := scope.RemoteCaller != nil || parent.Lineage.RemoteSubagentRoot(parent.ID)
	if remote {
		return &delegation.Refusal{Code: "computer_not_transitive"}
	}
	service := n.computersService()
	if service == nil {
		return delegation.NotReady("", "computer_offline")
	}
	views, err := service.List(ctx)
	if err != nil {
		return err
	}
	name, err := namedSubagentComputer(views, id)
	if err != nil {
		return err
	}
	if _, err := delegation.LocalConstraint(
		req,
		name,
		false,
		parent.Type == session.SessionTypeTriage,
		false,
		nil,
	); err != nil {
		return err
	}
	if !n.placementReach(ctx, scope, false)(id) {
		return delegation.NotReady(name, "not_permitted")
	}
	profile, err := resolvePromptSkillsProfileName(ctx, n.deps.Profiles, scope.ProfileID)
	if err != nil {
		return err
	}
	d := computers.PlacementDecision{
		Reason: delegation.Named,
		Chosen: computers.PlacementCandidate{ComputerID: id, Name: name},
	}
	req.Remote, err = delegation.NewRemoteTarget(d, profile, "", true)
	return err
}

func namedSubagentComputer(views []computers.View, id remoteproto.ComputerID) (string, error) {
	for i := range views {
		if views[i].ID == id && views[i].Name != "" {
			return views[i].Name, nil
		}
	}
	return "", delegation.NotReady("", "computer_offline")
}

func remoteSubagentError(err error) (string, string) {
	if errors.Is(err, session.ErrPriorCodeNotReturned) {
		if detail, ok := errors.AsType[*session.SubagentError](err); ok {
			return detail.Code, detail.Message
		}
		return "prior_code_not_returned",
			"The prior subagent has no returned commits. Return its code first, or set base_ref."
	}
	if detail, ok := errors.AsType[*worktree.ErrCodeTooLarge](err); ok {
		return "code_too_large", delegation.CodeTooLargeMessage(detail)
	}
	r, ok := errors.AsType[*delegation.Refusal](err)
	if !ok {
		return "", ""
	}
	switch r.Code {
	case "computer_requires_worktree":
		return r.Code, `A subagent on another computer needs its own worktree. Set isolation to "worktree".`
	case "computer_not_transitive":
		return r.Code, "A subagent on another computer can delegate only on that computer."
	case "computer_update_required":
		return r.Code, fmt.Sprintf("Update CompozyOS on %s to run subagents there.", r.Computer)
	default:
		return "computer_not_ready", fmt.Sprintf(
			"%s cannot run this subagent: %s. Nothing was started.",
			cmp.Or(r.Computer, "The selected computer"), cmp.Or(r.State, r.Code),
		)
	}
}
