package settings

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/config/lifecycle"
)

type providerWriteClassification struct {
	liveOnly bool
	noOp     bool
}

func (s *service) classifyProviderWrite(
	ctx context.Context,
	name string,
	settings ProviderSettings,
	windowOnly bool,
) (providerWriteClassification, error) {
	currentConfig, _, err := s.loadConfig(ctx, ScopeUser, "", "")
	if err != nil {
		return providerWriteClassification{}, fmt.Errorf(
			"load config for provider %q mutation validation: %w",
			name,
			err,
		)
	}
	currentProvider, currentErr := currentConfig.ResolveProvider(name)
	nextConfig := currentConfig
	nextConfig.Providers = make(map[string]compozyconfig.ProviderConfig, len(currentConfig.Providers)+1)
	maps.Copy(nextConfig.Providers, currentConfig.Providers)
	nextProviderConfig := providerConfigFromSettings(settings)
	nextProviderConfig.Enabled = cloneEnabled(currentConfig.Providers[name].Enabled)
	nextConfig.Providers[name] = nextProviderConfig
	if windowOnly {
		provider := currentConfig.Providers[name]
		provider.AutoCompactWindow = settings.AutoCompactWindow
		nextConfig.Providers[name] = provider
	}
	if err := nextConfig.Validate(); err != nil {
		return providerWriteClassification{}, validationError(
			fmt.Errorf("validate provider %q mutation: %w", name, err),
		)
	}
	nextProvider, err := nextConfig.ResolveProvider(name)
	if err != nil {
		return providerWriteClassification{}, fmt.Errorf(
			"resolve provider %q after mutation validation: %w",
			name,
			err,
		)
	}
	if currentErr != nil {
		return providerWriteClassification{}, nil
	}

	currentNormalized := providerConfigFromSettings(providerWriteSettingsFromConfig(name, currentProvider))
	nextNormalized := providerConfigFromSettings(providerWriteSettingsFromConfig(name, nextProvider))
	runtimeChanged := currentNormalized.EffectiveRuntimeMCP() != nextNormalized.EffectiveRuntimeMCP()
	currentNormalized.RuntimeMCP = ""
	nextNormalized.RuntimeMCP = ""
	currentModels := currentNormalized.Models
	nextModels := nextNormalized.Models
	currentNormalized.Models = compozyconfig.ProviderModelsConfig{}
	nextNormalized.Models = compozyconfig.ProviderModelsConfig{}
	classification := providerWriteClassification{
		liveOnly: reflect.DeepEqual(currentNormalized, nextNormalized),
	}
	if runtimeChanged || !classification.liveOnly || !reflect.DeepEqual(currentModels, nextModels) {
		return classification, nil
	}
	currentRawCurated := providerModelConfigsFromSettings(currentConfig.Providers[name].Models.Curated)
	nextRawCurated := providerModelConfigsFromSettings(settings.Models.Curated)
	classification.noOp = reflect.DeepEqual(currentRawCurated, nextRawCurated)
	return classification, nil
}

// restatedProviderEntries names each changed provider entry that starts the provider in the same way. The
// Settings form writes the complete entry, so it repeats built-in values that need no restart.
func restatedProviderEntries(active, desired *compozyconfig.Config) [][]string {
	var entries [][]string
	for _, providers := range []map[string]compozyconfig.ProviderConfig{active.Providers, desired.Providers} {
		for name := range providers {
			if reflect.DeepEqual(active.Providers[name], desired.Providers[name]) {
				continue
			}
			activeProvider, activeErr := active.ResolveProvider(name)
			desiredProvider, desiredErr := desired.ResolveProvider(name)
			if activeErr != nil || desiredErr != nil {
				continue
			}
			if reflect.DeepEqual(
				providerLaunchConfig(name, activeProvider), providerLaunchConfig(name, desiredProvider),
			) {
				entries = append(entries, []string{string(CollectionProviders), name})
			}
		}
	}
	return entries
}

// providerLaunchConfig returns the effective provider without the keys that apply live.
func providerLaunchConfig(name string, provider compozyconfig.ProviderConfig) compozyconfig.ProviderConfig {
	launch := providerConfigFromSettings(providerWriteSettingsFromConfig(name, provider))
	launch.Models = compozyconfig.ProviderModelsConfig{}
	launch.RuntimeMCP = ""
	// The Settings form does not carry these keys.
	launch.ReviewerMode = provider.ReviewerMode
	launch.NoneSecurity = provider.NoneSecurity
	launch.SessionMCP = provider.SessionMCP
	launch.SessionMCPTransport = provider.SessionMCPTransport
	launch.MCPServers = provider.MCPServers
	return launch
}

func providerWriteSettingsFromConfig(
	name string,
	provider compozyconfig.ProviderConfig,
) ProviderSettings {
	settings := providerSettingsBaseFromConfig(name, provider)
	settings.AuthLoginCmd = strings.TrimSpace(provider.AuthLoginCmd)
	settings.AuthLoginCmdSet = true
	settings.AuthACPMethod = strings.TrimSpace(provider.AuthACPMethod)
	settings.AuthACPMethodSet = true
	settings.VertexSet = true
	return settings
}

func mutationResultForProvider(target WriteTargetKind, liveOnly bool) MutationResult {
	if !liveOnly {
		return mutationResultForCollection(CollectionProviders, ScopeUser, "", target)
	}
	return MutationResult{
		Section:     SectionName(CollectionProviders),
		Scope:       ScopeUser,
		WriteTarget: target,
		Behavior:    MutationBehaviorAppliedNow,
		Applied:     true,
		Lifecycle:   lifecycle.Live,
		DiffClass:   lifecycle.DiffClassLive,
	}
}
