package settings

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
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
	projected := projectProviderEnabled(&state.config, &nextConfig, providerID)
	if err := validateEnabledProjection(&projected); err != nil {
		return ProviderItem{}, ApplyResult{}, unprocessableError(err)
	}
	target, err := compozyconfig.ResolveConfigWriteTarget(s.homePaths, "", compozyconfig.WriteScopeUser, "")
	if err != nil {
		return ProviderItem{}, ApplyResult{}, err
	}
	mutation := mutationResultAtPath(mutationResultForProvider(target.Kind(), true), target.Path())
	fileCurrent := reflect.DeepEqual(currentConfig.Providers[providerID].Enabled, authored)
	activeCurrent := reflect.DeepEqual(state.config.Providers[providerID].Enabled, authored)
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
	apply, pending, err := s.recordProjectedMutationApply(ctx, mutation)
	if err != nil {
		return ProviderItem{}, ApplyResult{}, err
	}
	if len(pending) > 0 {
		reportPendingRestart(&apply)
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

// projectProviderEnabled takes only the desired enabled value of a provider that both configs declare.
// A provider whose definition is still pending keeps its active state.
func projectProviderEnabled(
	active *compozyconfig.Config,
	desired *compozyconfig.Config,
	providerID string,
) compozyconfig.Config {
	enabledPath := []string{string(CollectionProviders), providerID, sectionsEnabledKey}
	return compozyconfig.ProjectConfig(active, desired, func(path []string) bool {
		return slices.Equal(path, enabledPath)
	}).Config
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

func (s *service) providerItemByName(ctx context.Context, providerID string) (ProviderItem, error) {
	cfg, _, err := s.loadConfig(ctx, ScopeUser, "", "")
	if err != nil {
		return ProviderItem{}, err
	}
	if !providerDeclared(&cfg, providerID) {
		return ProviderItem{}, notFoundError(fmt.Errorf("settings: provider %q not found", providerID))
	}
	return s.buildProviderItem(ctx, &cfg, providerID, "")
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
