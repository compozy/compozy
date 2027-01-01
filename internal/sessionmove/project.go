package sessionmove

import (
	"context"
	"errors"
	"io"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/worktree"
)

type AddProjectRequest struct {
	PeerRequest
	ReportCreated bool   `json:"report_created,omitempty"`
	RepositoryKey string `json:"repository_key"`
	OriginURL     string `json:"origin_url"`
	ProfileID     string `json:"profile_id,omitempty"`
}

var addProjectScopes = []remoteproto.Scope{remoteproto.ScopeSettings, remoteproto.ScopeFilesW}

func (p *Peer) addProject(ctx context.Context, body io.Reader) (contract.ComputerMoveProject, error) {
	in, err := decodePeer[AddProjectRequest](body)
	if err != nil {
		return contract.ComputerMoveProject{}, err
	}
	if in.ReportCreated {
		// Keep the bounded target operation under its repository lock if the controller disconnects.
		ctx = context.WithoutCancel(ctx)
	}
	project, created, err := p.Service.AddProject(ctx, in.RepositoryKey, in.OriginURL, in.ProfileID)
	reply := contract.ComputerMoveProject{WorkspaceID: project.WorkspaceID, Path: project.WorkspacePath}
	if in.ReportCreated {
		if clone, ok := errors.AsType[*worktree.ErrMoveCloneFailed](err); ok {
			return reply, refusal(projectCloneFailed, clone.Diagnostic)
		}
		reply.Created = &created
	}
	return reply, err
}

func (c *Coordinator) missingProject(
	ctx context.Context,
	view *contract.ComputerMovePreflightTarget,
	target session.MoveComputer,
	origin string,
) {
	if _, err := c.checkComputer(ctx, target, addProjectScopes); err != nil {
		failure := Failure(err)
		view.Refusal = &failure.ComputerMoveRefusal
		return
	}
	failure := refusal("move_project_not_found", target.Name+" does not have this project yet.")
	failure.CanAddProject, failure.OriginURL = true, origin
	view.Refusal = &failure.ComputerMoveRefusal
}

func (c *Coordinator) addProject(
	ctx context.Context,
	id string,
	flight *preflight,
	request contract.StartComputerMoveRequest,
) error {
	if !request.AddProject || len(flight.response.Targets) != 1 {
		return nil
	}
	view := &flight.response.Targets[0]
	if view.Refusal == nil || !view.Refusal.CanAddProject {
		return nil
	}
	if err := checkConfirmedMoveWriters(flight.inspection.Writers, request.ConfirmedWriters); err != nil {
		return err
	}
	target := flight.target.Target.MoveComputer
	profile := flight.target.Target.ProfileID
	_, err := callPeer[contract.ComputerMoveProject](
		ctx,
		c.client,
		target.ComputerID,
		peerAddProject,
		"",
		AddProjectRequest{
			PeerRequest:   c.envelope(),
			RepositoryKey: flight.inspection.RepositoryKey,
			OriginURL:     view.Refusal.OriginURL,
			ProfileID:     profile,
		},
	)
	if err != nil {
		return err
	}
	var tokensSupported bool
	*view, flight.target, tokensSupported = c.inspectTarget(ctx, id, flight, target, profile, request.ReleaseRetained)
	flight.addDirTokensSupported = tokensSupported
	flight.response.Eligible = view.Eligible
	return nil
}
