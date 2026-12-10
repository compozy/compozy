package settings

import "context"

func (s *service) recordWindowManagerSectionApply(
	ctx context.Context,
	result MutationResult,
) (ApplyResult, error) {
	state, err := s.ensureActiveConfigState(ctx)
	if err != nil {
		return ApplyResult{}, err
	}
	desiredHash, desiredConfig, err := s.currentDesiredConfigHash(ctx)
	if err != nil {
		return ApplyResult{}, err
	}
	nextActiveConfig := cloneActiveConfig(&state.config)
	nextActiveConfig.WindowManager = cloneWindowManagerConfig(desiredConfig.WindowManager)
	nextActiveConfig.CmdPalette.Aliases = cloneAliases(desiredConfig.CmdPalette.Aliases)
	nextActiveHash, err := hashConfigSnapshot(&nextActiveConfig)
	if err != nil {
		return ApplyResult{}, err
	}
	return s.recordProjectedMutationApply(
		ctx,
		result,
		&state,
		desiredHash,
		nextActiveHash,
		&nextActiveConfig,
	)
}
