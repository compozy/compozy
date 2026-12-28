package settings

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/config/lifecycle"
)

// SetProviderEnabled edits only providers.<name>.enabled in the global overlay, under the settings
// mutation serialization, and applies it live (BR-10, BR-11). enabled=false writes the key;
// enabled=true deletes it and deletes the provider table when it becomes empty. Other keys are
// never read or rewritten. Disabling the desired or active default provider is rejected before
// anything is written.
func (s *service) SetProviderEnabled(
	ctx context.Context,
	name string,
	enabled bool,
) (ProviderItem, ApplyResult, error) {
	if ctx == nil {
		return ProviderItem{}, ApplyResult{}, errors.New("settings: provider enabled context is required")
	}
	s.applyMu.Lock()
	defer s.applyMu.Unlock()

	providerID := compozyconfig.CanonicalProviderName(strings.TrimSpace(name))
	currentConfig, _, err := s.loadConfig(ctx, ScopeUser, "", "")
	if err != nil {
		return ProviderItem{}, ApplyResult{}, err
	}
	if !providerDeclared(&currentConfig, providerID) {
		return ProviderItem{}, ApplyResult{}, notFoundError(fmt.Errorf("settings: provider %q not found", name))
	}
	state, err := s.ensureActiveConfigState(ctx)
	if err != nil {
		return ProviderItem{}, ApplyResult{}, err
	}
	authored := enabledOverlayValue(enabled)
	nextConfig := withProviderEnabled(&currentConfig, providerID, authored)
	if err := nextConfig.Validate(); err != nil {
		return ProviderItem{}, ApplyResult{}, unprocessableError(err)
	}
	projected := projectProvidersEnabled(&state.global, &nextConfig, []string{providerID})
	if err := validateEnabledProjection(&projected); err != nil {
		return ProviderItem{}, ApplyResult{}, unprocessableError(err)
	}
	reconciled := projectProvidersEnabled(&state.reconciled, &nextConfig, []string{providerID})
	if err := validateEnabledProjection(&reconciled); err != nil {
		return ProviderItem{}, ApplyResult{}, unprocessableError(err)
	}
	profileProjected, _, err := s.profileView(ctx, &projected, activeLayerFromState(&state))
	if err != nil {
		return ProviderItem{}, ApplyResult{}, unprocessableError(err)
	}
	if err := validateEnabledProjection(&profileProjected); err != nil {
		return ProviderItem{}, ApplyResult{}, unprocessableError(err)
	}
	target, err := compozyconfig.ResolveConfigWriteTarget(s.homePaths, "", compozyconfig.WriteScopeUser, "")
	if err != nil {
		return ProviderItem{}, ApplyResult{}, err
	}
	mutation := mutationResultAtPath(mutationResultForProvider(target.Kind(), true), target.Path())
	fileCurrent := reflect.DeepEqual(currentConfig.Providers[providerID].Enabled, authored)
	activeCurrent := reflect.DeepEqual(state.global.Providers[providerID].Enabled, authored)
	switch {
	case fileCurrent && activeCurrent:
		mutation.Warnings = []string{sectionsNoChangesValue}
	case fileCurrent:
		// The file already holds the value but an earlier apply did not reach the active config:
		// retry the projection instead of reporting a no-op (BR-10).
	default:
		if err := writeProviderEnabled(s.homePaths, target, providerID, enabled); err != nil {
			return ProviderItem{}, ApplyResult{}, err
		}
		if err := s.emitSettingsChanged(ctx, mutation, "replace"); err != nil {
			return ProviderItem{}, ApplyResult{}, err
		}
	}
	apply, err := s.recordProviderEnabledApply(ctx, mutation, []string{providerID})
	if err != nil {
		return ProviderItem{}, ApplyResult{}, err
	}
	item, err := s.providerItemByName(ctx, providerID)
	if err != nil {
		return ProviderItem{}, ApplyResult{}, err
	}
	return item, apply, nil
}

func providerDeclared(cfg *compozyconfig.Config, providerID string) bool {
	if providerID == "" {
		return false
	}
	if _, builtin := compozyconfig.BuiltinProviders()[providerID]; builtin {
		return true
	}
	_, configured := cfg.Providers[providerID]
	return configured
}

// enabledOverlayValue maps a requested state to its authored form: enabling removes the key.
func enabledOverlayValue(enabled bool) *bool {
	if enabled {
		return nil
	}
	return new(false)
}

func writeProviderEnabled(
	homePaths compozyconfig.HomePaths,
	target compozyconfig.WriteTarget,
	providerID string,
	enabled bool,
) error {
	path := []string{string(CollectionProviders), providerID, sectionsEnabledKey}
	// SetValueAtTarget edits the authored table name ([providers.OPENCODE]) and turns a re-enable
	// into a key delete, the same as the CLI and native config writes.
	if _, err := compozyconfig.EditConfigOverlay(
		homePaths,
		"",
		target,
		func(editor *compozyconfig.OverlayEditor) error {
			return editor.SetValueAtTarget(homePaths, target, path, enabled)
		},
	); err != nil {
		return fmt.Errorf("settings: write provider %q enabled: %w", providerID, err)
	}
	return nil
}

// withProviderEnabled clones cfg with providers.<id>.enabled set to authored. An override entry
// left with no fields is removed so the projection hashes like a config without that block.
// projectProvidersEnabled copies only the desired enabled values of providerIDs that both the
// active and desired configs declare; every other pending field stays pending.
func projectProvidersEnabled(
	active *compozyconfig.Config,
	desired *compozyconfig.Config,
	providerIDs []string,
) compozyconfig.Config {
	projected := cloneActiveConfig(active)
	for _, providerID := range providerIDs {
		if !providerDeclared(active, providerID) {
			// The provider's definition is still pending; its enabled value applies with it, and an
			// enabled-only entry would fail validation for every other toggle in the projection.
			continue
		}
		if !providerDeclared(desired, providerID) {
			// The provider's removal is still pending; it keeps its active enabled value until the
			// removal applies, so a disabled provider never reappears enabled before restart.
			continue
		}
		projected = withProviderEnabled(&projected, providerID, desired.Providers[providerID].Enabled)
	}
	return projected
}

func withProviderEnabled(cfg *compozyconfig.Config, providerID string, authored *bool) compozyconfig.Config {
	projected := cloneActiveConfig(cfg)
	if projected.Providers == nil {
		projected.Providers = make(map[string]compozyconfig.ProviderConfig)
	}
	provider := projected.Providers[providerID]
	provider.Enabled = cloneEnabled(authored)
	if reflect.DeepEqual(provider, compozyconfig.ProviderConfig{}) {
		delete(projected.Providers, providerID)
	} else {
		projected.Providers[providerID] = provider
	}
	return projected
}

// isProjectionValidationError reports whether the projection failed validation rather than
// failing to build.
//
// The two kinds must not be confused: a partial configuration that does not validate is a
// pending change the caller warns about, while an unreadable profile layer or a canceled
// request is an operational failure that must reach the caller as an error.
func isProjectionValidationError(err error) bool {
	if err == nil {
		return false
	}
	_, ok := errors.AsType[*projectionValidationError](err)
	return ok
}

// validateEnabledProjection validates a partially applied active config (B-013). A default
// provider rejection names the pending defaults.provider change.
func validateEnabledProjection(projected *compozyconfig.Config) error {
	err := projected.Validate()
	if defaultErr, ok := errors.AsType[*compozyconfig.ProviderDefaultDisableError](err); ok {
		return &compozyconfig.ProviderDefaultDisableError{Provider: defaultErr.Provider, PendingDefault: true}
	}
	return err
}

// changedProviderEnabledIDs lists providers whose authored enabled value differs.
func changedProviderEnabledIDs(active *compozyconfig.Config, desired *compozyconfig.Config) []string {
	ids := slices.Sorted(maps.Keys(active.Providers))
	for id := range desired.Providers {
		if _, ok := active.Providers[id]; !ok {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	changed := make([]string, 0, len(ids))
	for _, id := range ids {
		if !reflect.DeepEqual(active.Providers[id].Enabled, desired.Providers[id].Enabled) {
			changed = append(changed, id)
		}
	}
	return changed
}

func (s *service) recordProviderEnabledApply(
	ctx context.Context,
	result MutationResult,
	providerIDs []string,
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
			return projectProvidersEnabled(active, desiredConfig, providerIDs), nil
		},
	)
	if err != nil {
		if isProjectionValidationError(err) {
			return ApplyResult{}, unprocessableError(err)
		}
		return ApplyResult{}, err
	}
	if err := validateEnabledProjection(&projection.view); err != nil {
		return ApplyResult{}, unprocessableError(err)
	}
	apply, err := s.recordProjectedMutationApplyFrom(ctx, result, &state, desired.viewHash, &projection)
	if err != nil {
		return ApplyResult{}, err
	}
	reportPendingRestart(&apply, &projection.view, &desired.view, projection.viewHash != desired.viewHash)
	reportPendingRestart(&apply, &projection.global, &desired.global, projection.globalHash != desired.globalHash)
	return apply, nil
}

// reportPendingRestart keeps the enabled apply live but reports restart-required edits that the
// projection left pending, so callers still see the restart next action.
func reportPendingRestart(
	apply *ApplyResult,
	active *compozyconfig.Config,
	desired *compozyconfig.Config,
	diverged bool,
) {
	if !diverged || apply.NextAction == lifecycle.NextActionRetry ||
		classifyReloadLifecycle(active, desired) != lifecycle.RestartRequired {
		return
	}
	apply.RestartRequired = true
	apply.RestartScope = restartScopeForLifecycle(lifecycle.RestartRequired)
	apply.NextAction = lifecycle.NextActionRestartDaemon
}

// reloadEnabledProjectionIDs lists the enabled values a split reload may project live. The
// comparison covers the reconciled view and, separately, the global base so a profile
// overlay cannot hide a pending global enabled change.
func reloadEnabledProjectionIDs(state *activeSnapshot, desired *desiredConfigState) []string {
	ids := changedProviderEnabledIDs(&state.reconciled, &desired.view)
	if state.globalHash != desired.globalHash {
		ids = append(ids, changedProviderEnabledIDs(&state.global, &desired.global)...)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// reloadWithEnabledProjection splits a restart-required reload (B-008): the changed
// providers.*.enabled values apply live, and the remaining live global edits of the same
// reload are composed over that projection so one live edit never hides another. Every
// restart-required change and profile-only difference stays pending. An invalid projection
// is skipped with a warning, and a projection that changes nothing is skipped silently;
// either way the whole reload stays pending.
//
// A projection that fails validation is a partial configuration, so it warns instead of
// failing the whole reload. A projection that cannot be built at all — an unreadable profile
// layer, a canceled request — is an operational failure and still propagates.
func (s *service) reloadWithEnabledProjection(
	ctx context.Context,
	state *activeSnapshot,
	desired *desiredConfigState,
	providerIDs []string,
	livePaths []string,
) (ApplyResult, []string, bool, error) {
	projection, err := s.projectedActiveProjection(
		ctx,
		state,
		desired,
		func(active, desiredConfig *compozyconfig.Config) (compozyconfig.Config, error) {
			return projectProvidersEnabled(active, desiredConfig, providerIDs), nil
		},
	)
	if err != nil {
		if !isProjectionValidationError(err) {
			return ApplyResult{}, nil, false, err
		}
		warning := fmt.Sprintf("providers %s enabled change was not applied live: %v",
			strings.Join(providerIDs, ", "), err)
		return ApplyResult{}, []string{warning}, false, nil
	}
	if err := validateEnabledProjection(&projection.view); err != nil {
		warning := fmt.Sprintf("providers %s enabled change was not applied live: %v",
			strings.Join(providerIDs, ", "), err)
		return ApplyResult{}, []string{warning}, false, nil
	}
	if err := validateEnabledProjection(&projection.reconciled); err != nil {
		warning := fmt.Sprintf("providers %s enabled change was not applied live: %v",
			strings.Join(providerIDs, ", "), err)
		return ApplyResult{}, []string{warning}, false, nil
	}
	// The global base is validated too: it is the layer a later profile switch rebuilds the
	// view from, so an invalid base would be published as the read view without an error.
	if err := validateEnabledProjection(&projection.global); err != nil {
		warning := fmt.Sprintf("providers %s enabled change was not applied live: %v",
			strings.Join(providerIDs, ", "), err)
		return ApplyResult{}, []string{warning}, false, nil
	}
	if len(livePaths) > 0 {
		projection, err = s.projectLiveEditsOverProjection(ctx, desired, &projection, livePaths)
		if err != nil {
			if !isProjectionValidationError(err) {
				return ApplyResult{}, nil, false, err
			}
			warning := fmt.Sprintf("configuration changes were not applied live: %v", err)
			return ApplyResult{}, []string{warning}, false, nil
		}
	}
	// The split is skipped only when no layer moved: the read view, the global base and the
	// last applied snapshot. A profile overlay can hide a global enabled change in the read
	// view, so comparing the view alone would discard that change and leave the global base
	// stale until the next boot.
	if projection.viewHash == state.hash &&
		projection.globalHash == state.globalHash &&
		projection.reconciledHash == state.reconciledHash {
		// Every changed provider is still pending its definition, so nothing applies live and the
		// whole reload stays pending for restart.
		return ApplyResult{}, nil, false, nil
	}
	record, plan, err := s.persistRuntimeApply(
		ctx, state, desired.viewHash, &projection, lifecycle.Live, false, "", "",
	)
	if err != nil {
		return ApplyResult{}, nil, false, err
	}
	nextAction := lifecycle.NextActionRestartDaemon
	if plan.status == lifecycle.StatusFailed {
		nextAction = lifecycle.NextActionRetry
	}
	return ApplyResult{
		Record:          record,
		Applied:         plan.applied,
		NextAction:      nextAction,
		RestartRequired: true,
		RestartScope:    restartScopeForLifecycle(lifecycle.RestartRequired),
		PartialFailures: plan.partialFailures,
	}, nil, true, nil
}

// projectLiveEditsOverProjection composes the remaining live global edits of a reload over
// the enabled projection. Only the live paths the global reload changed are allowed; a
// restart-required path and a profile-only difference stay pending.
func (s *service) projectLiveEditsOverProjection(
	ctx context.Context,
	desired *desiredConfigState,
	current *activeProjection,
	livePaths []string,
) (activeProjection, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return activeProjection{}, fmt.Errorf("settings: project active config: %w", err)
		}
	}
	nextGlobal, err := projectAllowedConfig(&current.global, &desired.global, livePaths)
	if err != nil {
		return activeProjection{}, err
	}
	nextReconciled, err := projectAllowedConfig(&current.reconciled, &desired.view, livePaths)
	if err != nil {
		return activeProjection{}, err
	}
	nextView, err := projectAllowedConfig(&current.view, &desired.view, livePaths)
	if err != nil {
		return activeProjection{}, err
	}
	globalHash, err := hashConfigSnapshot(&nextGlobal)
	if err != nil {
		return activeProjection{}, err
	}
	reconciledHash, err := hashConfigSnapshot(&nextReconciled)
	if err != nil {
		return activeProjection{}, err
	}
	viewHash, err := hashConfigSnapshot(&nextView)
	if err != nil {
		return activeProjection{}, err
	}
	return activeProjection{
		global:          nextGlobal,
		globalHash:      globalHash,
		reconciled:      nextReconciled,
		reconciledHash:  reconciledHash,
		view:            nextView,
		viewHash:        viewHash,
		profileName:     current.profileName,
		profileID:       current.profileID,
		layerUnresolved: current.layerUnresolved,
		layerDirectory:  current.layerDirectory,
	}, nil
}

func (s *service) providerItemByName(ctx context.Context, providerID string) (ProviderItem, error) {
	cfg, _, err := s.loadConfig(ctx, ScopeUser, "", "")
	if err != nil {
		return ProviderItem{}, err
	}
	if !providerDeclared(&cfg, providerID) {
		return ProviderItem{}, notFoundError(fmt.Errorf("settings: provider %q not found", providerID))
	}
	return s.buildProviderItem(ctx, &cfg, providerID)
}

func cloneEnabled(value *bool) *bool {
	if value == nil {
		return nil
	}
	return new(*value)
}

// preserveAuthoredProviderEnabled copies the authored providers.<name>.enabled into a rebuilt
// provider table so a full edit never flips it (BR-11).
func (s *service) preserveAuthoredProviderEnabled(ctx context.Context, name string, values map[string]any) error {
	cfg, _, err := s.loadConfig(ctx, ScopeUser, "", "")
	if err != nil {
		return fmt.Errorf("settings: load provider %q enabled: %w", name, err)
	}
	if enabled := cfg.Providers[name].Enabled; enabled != nil {
		values[sectionsEnabledKey] = *enabled
	}
	return nil
}
