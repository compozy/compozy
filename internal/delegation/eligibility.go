package delegation

import (
	"cmp"
	"errors"

	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

// LocalConstraint applies before probing a computer. A zero placement allows selection.
func LocalConstraint(
	req *session.SubagentRequest,
	computerName string,
	remoteParent, checkIn, folders bool,
	gitErr error,
) (store.ComputerPlacement, error) {
	var p store.ComputerPlacement
	if req.Computer == string(computers.LocalID) {
		p.Reason = Named
		return p, nil
	}
	named := req.Computer != "" && req.Computer != computers.AutoPlacement
	switch {
	case remoteParent:
		if named {
			return p, &Refusal{Code: "computer_not_transitive"}
		}
		p.Reason = notPermitted
	case req.Isolation != session.SubagentIsolationWorktree:
		if named {
			return p, &Refusal{Code: "computer_requires_worktree"}
		}
		p.Reason = "shared_checkout"
	case checkIn || folders || req.Narrowing != nil && req.Narrowing.WorkspacePaths != nil:
		p.Reason = notPermitted
	case gitErr != nil:
		p.Reason = "local_checkout_state"
		switch {
		case errors.Is(gitErr, worktree.ErrMoveOperationInProgress):
			p.Cause = "operation_in_progress"
		case errors.Is(gitErr, worktree.ErrMoveLFSUnpushed):
			p.Cause = "lfs_changes"
		case errors.Is(gitErr, worktree.ErrSubagentSubmodule):
			p.Cause = "submodule_changes"
		case errors.Is(gitErr, worktree.ErrMoveNoOrigin):
			p.Cause = "no_origin"
		default:
			return store.ComputerPlacement{}, gitErr
		}
	}
	if named && p.Reason != "" {
		return p, NotReady(computerName, cmp.Or(p.Cause, p.Reason))
	}
	return p, nil
}
