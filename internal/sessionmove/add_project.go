package sessionmove

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/worktree"
)

const projectCloneFailed = "move_clone_failed"

// AddComputerProject uses the peer clone operation without starting a session move.
func (c *Coordinator) AddComputerProject(
	ctx context.Context, target *computers.View, name, root string,
) (contract.AddComputerProjectResponse, string, error) {
	origin, err := c.peer.Service.ProjectOrigin(ctx, root)
	if err != nil {
		if errors.Is(err, worktree.ErrMoveNoOrigin) || errors.Is(err, worktree.ErrMoveNotGit) {
			err = refusal("project_no_origin", name+" has no origin. Add a Git remote named origin first.")
		}
		return contract.AddComputerProjectResponse{}, "", Failure(err)
	}
	return c.sendProject(ctx, target, origin)
}

func (c *Coordinator) sendProject(
	ctx context.Context, target *computers.View, origin string,
) (contract.AddComputerProjectResponse, string, error) {
	var result contract.AddComputerProjectResponse
	key, err := worktree.NormalizeRepoKey(origin)
	if err != nil {
		return result, "", refusal("invalid_request", "Check the Git origin of the project.")
	}
	public, err := worktree.PublicMoveOrigin(origin)
	if err != nil {
		return result, "", refusal("invalid_request", "Check the Git origin of the project.")
	}
	local := c.peer.Identity()
	if local.ComputerID == "" || local.AccountID == "" || local.AccountID != target.AccountID ||
		string(target.ID) == local.ComputerID || c.bridge == nil {
		return result, "", refusal("move_requires_linked_computer", "Link both computers to the same account first.")
	}
	computer := session.MoveComputer{ComputerID: string(target.ID), Name: target.Name}
	scopes := append([]remoteproto.Scope{remoteproto.ScopeSessions}, addProjectScopes...)
	capabilities, err := c.checkComputer(ctx, computer, scopes)
	if err != nil {
		return result, "", projectFailure(err)
	}
	current := slices.Contains(capabilities, contract.CapabilityProjectAdd)
	reply, err := callPeer[contract.ComputerMoveProject](
		ctx,
		c.client,
		computer.ComputerID,
		peerAddProject,
		"",
		AddProjectRequest{
			PeerRequest: c.envelope(), RepositoryKey: key, OriginURL: public, ReportCreated: current,
		},
	)
	if err != nil {
		return result, "", projectFailure(err)
	}
	if reply.WorkspaceID == "" || reply.Path == "" || current && reply.Created == nil {
		return result, "", refusal(moveTargetUnavailableCode, "The computer did not confirm the project. Try again.")
	}
	result = contract.AddComputerProjectResponse{ComputerID: target.ID, Name: target.Name,
		WorkspaceID: reply.WorkspaceID, Path: reply.Path, Preference: target.Weight}
	if current {
		result.Created = reply.Created
	}
	return result, key, nil
}

func projectFailure(err error) error {
	failure := Failure(err)
	switch failure.Code {
	case "move_scope_missing":
		failure.Status = http.StatusForbidden
		failure.Code = "remote_scope_denied"
	case "move_target_runs_no_agents":
		failure.Code = "computer_not_ready"
	case projectCloneFailed:
		failure.Message = worktree.CloneDiagnostic(failure.Message)
	}
	return failure
}
