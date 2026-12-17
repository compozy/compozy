package settings

import (
	"context"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

func (s *service) recordProviderUsageSectionApply(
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
			next.ProviderUsage = desiredConfig.ProviderUsage.Clone()
			return next, nil
		},
	)
	if err != nil {
		return ApplyResult{}, err
	}
	return s.recordProjectedMutationApply(ctx, result, &state, desired.viewHash, &projection)
}
