package delegation

import (
	"cmp"
	"context"
	"errors"

	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/worktree"
)

var errCheckoutLocal = errors.New("delegation: this checkout cannot be sent to another computer")

// Only Git export needs the repository key. Local worktree creation uses the resolved commit.
func originConstraint(key string, err error) error {
	if err != nil {
		return errors.Join(worktree.ErrMoveNoOrigin, err)
	}
	if key == "" {
		return worktree.ErrMoveNoOrigin
	}
	return nil
}

// LocalConstraint applies before probing a computer. A zero placement allows selection.
func LocalConstraint(
	req *session.SubagentRequest,
	computerName string,
	remoteParent, checkIn, folders bool,
	gitErr error,
) (store.ComputerPlacement, error) {
	var p store.ComputerPlacement
	if errors.Is(gitErr, context.Canceled) || errors.Is(gitErr, context.DeadlineExceeded) {
		return p, gitErr
	}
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
		var err error
		p, err = checkoutConstraint(gitErr)
		if err != nil {
			return store.ComputerPlacement{}, err
		}
	}
	if named && p.Reason != "" {
		return p, NotReady(computerName, cmp.Or(p.Cause, p.Reason))
	}
	return p, nil
}

func checkoutConstraint(gitErr error) (store.ComputerPlacement, error) {
	var p store.ComputerPlacement
	_, unsupported := errors.AsType[*worktree.ErrMoveOriginTransportUnsupported](gitErr)
	p.Reason = "local_checkout_state"
	switch {
	case errors.Is(gitErr, worktree.ErrMoveOperationInProgress):
		p.Cause = "operation_in_progress"
	case errors.Is(gitErr, worktree.ErrMoveLFSUnpushed):
		p.Cause = "lfs_changes"
	case errors.Is(gitErr, worktree.ErrSubagentSubmodule):
		p.Cause = "submodule_changes"
	case unsupported || errors.Is(gitErr, worktree.ErrMoveNoOrigin):
		p.Cause = "no_origin"
	case errors.Is(gitErr, errCheckoutLocal):
		p.Reason = "local_resource"
	default:
		return store.ComputerPlacement{}, gitErr
	}
	return p, nil
}
