package daemon

import (
	"context"
	"errors"
	"fmt"

	actorpkg "github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
)

type loopParentClosePostCommit struct {
	state *bootState
}

var _ looppkg.CoordinatorPostCommitHandler = loopParentClosePostCommit{}

func (h loopParentClosePostCommit) ApplyCoordinatorPostCommit(
	ctx context.Context,
	specs []looppkg.CoordinatorParentCloseSpec,
	laneCancels []looppkg.CoordinatorLaneCancelSpec,
	actor actorpkg.Context,
) error {
	if len(specs) == 0 && len(laneCancels) == 0 {
		return nil
	}
	if h.state == nil {
		return errors.New("daemon: Loop parent-close state is unavailable")
	}
	api, ok := h.state.deps.Loops.(*daemonLoopAPIService)
	if !ok || api == nil || api.aggregate == nil {
		return errors.New("daemon: Loop parent-close service is unavailable")
	}
	var errs []error
	controller := loopCancellationSessionController{sessions: h.state.sessions}
	for idx := range laneCancels {
		spec := laneCancels[idx].Normalize()
		reason := "fan-out strategy canceled " + spec.NodeID + "/" + fmt.Sprint(spec.ItemIndex)
		for _, sessionID := range spec.SessionIDs {
			if err := controller.StopLoopSession(ctx, sessionID, reason); err != nil {
				errs = append(errs, fmt.Errorf("cancel strategy lane session %q: %w", sessionID, err))
			}
		}
	}
	for idx := range specs {
		spec := specs[idx].Normalize()
		reason := "parent Loop run " + spec.ParentLoopRunID + " closed"
		workspaceID, err := parentCloseWorkspace(ctx, api, spec)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		switch dsl.ParentClosePolicy(spec.Policy) {
		case dsl.ParentCloseTerminate:
			err = api.aggregate.CancelRun(
				ctx,
				workspaceID,
				looppkg.RunID(spec.ChildLoopRunID),
				reason,
				actor,
			)
		default:
			err = fmt.Errorf("%w: invalid parent-close policy %q", looppkg.ErrValidation, spec.Policy)
		}
		if err != nil {
			errs = append(
				errs,
				fmt.Errorf("apply parent-close %s to child %q: %w", spec.Policy, spec.ChildLoopRunID, err),
			)
		}
	}
	return errors.Join(errs...)
}

func parentCloseWorkspace(
	ctx context.Context,
	api *daemonLoopAPIService,
	spec looppkg.CoordinatorParentCloseSpec,
) (looppkg.WorkspaceID, error) {
	run, err := api.persistence.GetLoopRunByID(ctx, looppkg.RunID(spec.ChildLoopRunID))
	if err != nil {
		return "", fmt.Errorf("load parent-close child %q: %w", spec.ChildLoopRunID, err)
	}
	return run.WorkspaceID, nil
}
