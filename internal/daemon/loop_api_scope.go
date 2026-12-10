package daemon

import (
	"context"
	"fmt"
	"strings"

	actorpkg "github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
)

func (s *daemonLoopAPIService) requireLoopRunScope(
	ctx context.Context,
	workspaceID string,
	runID string,
	readScope actorpkg.ReadScope,
) (*looppkg.Run, error) {
	if err := readScope.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %w", looppkg.ErrValidation, err)
	}
	if s == nil || s.aggregate == nil {
		return nil, looppkg.ErrActionDependencyMissing
	}
	ws, err := normalizeLoopWorkspaceID(workspaceID)
	if err != nil {
		return nil, err
	}
	run, err := s.aggregate.Get(ctx, ws, looppkg.RunID(strings.TrimSpace(runID)))
	if err != nil {
		return nil, err
	}
	if run == nil || run.WorkspaceID != ws || !readScope.Matches(run.ProfileID) {
		return nil, looppkg.ErrRunNotFound
	}
	return run, nil
}

func (s *daemonLoopAPIService) requireLoopRunMutationScope(
	ctx context.Context,
	workspaceID string,
	runID string,
	actor actorpkg.Context,
) error {
	if err := actor.Validate(); err != nil {
		return fmt.Errorf("%w: actor context: %w", looppkg.ErrValidation, err)
	}
	if actor.ReadScope.AllProfiles {
		return fmt.Errorf("%w: a Loop mutation requires one profile", looppkg.ErrValidation)
	}
	_, err := s.requireLoopRunScope(ctx, workspaceID, runID, actor.ReadScope)
	return err
}
