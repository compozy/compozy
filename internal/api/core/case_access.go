package core

import (
	"context"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

// caseWorkspaceListError keeps a failed workspace listing apart from a policy failure.
type caseWorkspaceListError struct{ err error }

func (e *caseWorkspaceListError) Error() string { return e.err.Error() }
func (e *caseWorkspaceListError) Unwrap() error { return e.err }

// AgentCaseAccess narrows a case read to what one agent session may read: its own workspace, and others only
// when the policy allows. It is the one workspace rule of HTTP, UDS, CLI and the native tools. The caller
// sets the profile scope of access.
func AgentCaseAccess(
	ctx context.Context,
	policy workspaceaccess.Policy,
	workspaces WorkspaceService,
	actor workspaceaccess.ActorRef,
	access cases.AccessFilter,
) (cases.AccessFilter, error) {
	access.AllWorkspaces = false
	access.WorkspaceIDs = []string{actor.WorkspaceID}
	if policy == nil {
		return access, nil
	}
	decision, err := workspaceaccess.AuthorizeForCall(ctx, policy, &workspaceaccess.Request{
		Actor: actor,
		Target: workspaceaccess.TargetRef{
			Kind:        workspaceaccess.TargetAggregate,
			Surface:     caseAccessSurface,
			ProfileID:   access.ProfileID,
			AllProfiles: access.AllProfiles,
		},
		ReadOnly: true,
		Seam:     workspaceaccess.SeamCatalog,
	})
	if err != nil {
		return access, err
	}
	access.AllWorkspaces = decision.Allowed
	if access.AllWorkspaces || workspaces == nil {
		return access, nil
	}
	listed, err := workspaces.List(ctx)
	if err != nil {
		return access, &caseWorkspaceListError{err: err}
	}
	for _, workspace := range listed {
		if workspace.ID == actor.WorkspaceID {
			continue
		}
		decision, err := workspaceaccess.AuthorizeForCall(ctx, policy, &workspaceaccess.Request{
			Actor: actor,
			Target: workspaceaccess.TargetRef{
				Kind:        workspaceaccess.TargetWorkspace,
				WorkspaceID: workspace.ID,
				ProfileID:   access.ProfileID,
				Surface:     caseAccessSurface,
			},
			ReadOnly: true,
			Seam:     workspaceaccess.SeamCatalog,
		})
		if err != nil {
			return access, err
		}
		if decision.Allowed {
			access.WorkspaceIDs = append(access.WorkspaceIDs, workspace.ID)
		}
	}
	return access, nil
}

const caseAccessSurface = "cases"
