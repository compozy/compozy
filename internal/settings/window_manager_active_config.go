package settings

import (
	"context"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

func (s *service) recordWindowManagerSectionApply(
	ctx context.Context,
	result MutationResult,
) (ApplyResult, error) {
	state, err := s.ensureActiveConfigState(ctx)
	if err != nil {
		return ApplyResult{}, err
	}
	desired, err := s.desiredStateForProfile(ctx, activeLayerFromState(&state))
	if err != nil {
		return ApplyResult{}, err
	}
	projection, err := s.projectedActiveProjection(
		ctx,
		&state,
		&desired,
		func(active, desiredConfig *compozyconfig.Config) (compozyconfig.Config, error) {
			next := cloneActiveConfig(active)
			next.WindowManager = cloneWindowManagerConfig(desiredConfig.WindowManager)
			next.CmdPalette.Aliases = cloneAliases(desiredConfig.CmdPalette.Aliases)
			return next, nil
		},
	)
	if err != nil {
		return ApplyResult{}, err
	}
	return s.recordProjectedMutationApply(ctx, result, &state, desired.viewHash, &projection)
}
