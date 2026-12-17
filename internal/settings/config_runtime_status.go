package settings

import "context"

// HasPendingConfigRestart reports whether persisted desired config still
// differs from the daemon's active base or read view, or a scoped mutation awaits boot.
func (s *service) HasPendingConfigRestart(ctx context.Context) (bool, error) {
	state, err := s.ensureActiveConfigState(ctx)
	if err != nil {
		return false, err
	}
	desired, err := s.desiredStateForProfile(ctx, activeLayerFromState(&state))
	if err != nil {
		return false, err
	}
	// The global divergence is compared separately from the read view: a profile overlay can
	// mask a pending global field while the effective read value stays unchanged.
	return desired.globalHash != state.globalHash ||
		desired.viewHash != state.reconciledHash ||
		state.scopedRestartRequired, nil
}
