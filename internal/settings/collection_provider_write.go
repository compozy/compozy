package settings

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"slices"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"

	"github.com/compozy/compozy/internal/vault"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func (s *service) buildMCPServerItems(
	ctx context.Context,
	scope ScopeKind,
	workspaceID string,
	profileName string,
	resolved *workspacepkg.ResolvedWorkspace,
	skipRuntimeStatus, cachedRuntimeStatus bool,
) ([]MCPServerItem, error) {
	root := ""
	if resolved != nil {
		root = resolved.RootDir
	}

	generation := s.mcpProbeSnapshot(skipRuntimeStatus || cachedRuntimeStatus)
	sources, err := s.loadMCPSources(workspaceID, root, scope, profileName)
	if err != nil {
		return nil, err
	}

	names := slices.Sorted(maps.Keys(sources))

	items := make([]mcpCollectionItem, 0, len(names))
	for _, name := range names {
		entries := sources[name]
		if len(entries) == 0 {
			continue
		}
		effective := entries[len(entries)-1]
		items = append(items, mcpCollectionItem{
			item:  baseMCPServerItem(effective, entries, scope, workspaceID, profileName),
			entry: effective,
		})
	}
	items, err = s.appendPublishedMCPItems(
		ctx,
		items,
		MCPAuthTargetRequest{Scope: scope, WorkspaceID: workspaceID, ProfileName: profileName},
	)
	if err != nil {
		return nil, err
	}
	items, err = s.appendExtensionMCPItems(
		ctx,
		items,
		MCPAuthTargetRequest{Scope: scope, WorkspaceID: workspaceID, ProfileName: profileName},
	)
	if err != nil {
		return nil, err
	}
	if err := s.populateMCPCollectionStatuses(
		ctx,
		items,
		skipRuntimeStatus,
		cachedRuntimeStatus,
		generation,
	); err != nil {
		return nil, err
	}
	markInheritedMCPAuthStatuses(items, MCPAuthTargetRequest{
		Scope: scope, WorkspaceID: workspaceID, ProfileName: profileName,
	})
	result := make([]MCPServerItem, 0, len(items))
	for index := range items {
		result = append(result, cloneMCPServerItem(&items[index].item))
	}
	return result, nil
}

func (s *service) putProvider(
	ctx context.Context,
	name string,
	settings ProviderSettings,
	modelCuration *ProviderModelCurationRequest,
	secrets []ProviderSecretWrite,
) (MutationResult, error) {
	if overlayWriteLockFromContext(ctx) != nil {
		return s.putProviderLocked(ctx, name, settings, modelCuration, secrets)
	}
	var result MutationResult
	err := compozyconfig.WithConfigOverlayLock(ctx, s.homePaths, func(lock *compozyconfig.OverlayWriteLock) error {
		var writeErr error
		result, writeErr = s.putProviderLocked(withOverlayWriteLock(ctx, lock), name, settings, modelCuration, secrets)
		return writeErr
	})
	return result, err
}

func (s *service) putProviderLocked(
	ctx context.Context,
	name string,
	settings ProviderSettings,
	modelCuration *ProviderModelCurationRequest,
	secrets []ProviderSecretWrite,
) (MutationResult, error) {
	// A newly supported window-only request edits one value, not the provider's
	// authored launch policy. Keep full provider PUT replacement semantics intact.
	windowOnly := settings.AutoCompactWindow != nil && !settings.ModelsSet && !settings.VertexSet &&
		len(providerSettingsMap(settings)) == 1
	reconciledSettings, err := s.reconcileProviderCuratedWrite(ctx, name, settings, modelCuration)
	if err != nil {
		return MutationResult{}, err
	}
	settings = reconciledSettings
	settings, err = s.preserveProviderOptionalFields(ctx, name, settings)
	if err != nil {
		return MutationResult{}, err
	}
	values := providerSettingsMap(settings)
	if len(values) == 0 && len(secrets) == 0 {
		return MutationResult{}, validationError(errors.New("settings: provider overlay requires at least one field"))
	}
	secretWrites, err := s.prepareProviderSecretWrites(name, secrets)
	if err != nil {
		return MutationResult{}, err
	}
	var target compozyconfig.WriteTarget
	classification := providerWriteClassification{}
	if len(values) != 0 {
		target, err = s.providerTableWriteTarget(ctx, name, values)
		if err != nil {
			return MutationResult{}, err
		}
		classification, err = s.classifyProviderWrite(ctx, name, settings, windowOnly)
		if err != nil {
			return MutationResult{}, fmt.Errorf("settings: write provider %q: %w", name, err)
		}
	}
	if classification.noOp && len(secretWrites) == 0 && modelCuration == nil {
		result := mutationResultForProvider(target.Kind(), true)
		result.writePath = target.Path()
		result.Warnings = []string{sectionsNoChangesValue}
		return result, nil
	}
	if err := s.storePreparedSecrets(ctx, secretWrites); err != nil {
		return MutationResult{}, err
	}
	if len(values) == 0 {
		return mutationResultForCollection(CollectionProviders, ScopeUser, "", WriteTargetGlobalConfig), nil
	}

	if err := s.writeProviderOverlay(ctx, target, name, values, settings, windowOnly); err != nil {
		return MutationResult{}, err
	}
	return mutationResultAtPath(
		mutationResultForProvider(target.Kind(), classification.liveOnly && len(secretWrites) == 0),
		target.Path(),
	), nil
}

func (s *service) writeProviderOverlay(
	ctx context.Context, target compozyconfig.WriteTarget, name string,
	values map[string]any, settings ProviderSettings, windowOnly bool,
) error {
	if _, err := s.editConfigOverlay(
		ctx,
		"",
		target,
		func(editor *compozyconfig.OverlayEditor) error {
			path := []string{string(CollectionProviders), name}
			if windowOnly {
				return editor.SetValue(append(path, "auto_compact_window"), *settings.AutoCompactWindow)
			}
			if err := editor.Delete(path); err != nil {
				return err
			}
			return editor.SetTable(path, values)
		},
	); err != nil {
		return fmt.Errorf("settings: write provider %q: %w", name, err)
	}

	return nil
}

// providerTableWriteTarget resolves the global write target of a provider table rebuild and
// carries the authored providers.<name>.enabled into values, so a full edit never flips it (BR-11).
func (s *service) providerTableWriteTarget(
	ctx context.Context,
	name string,
	values map[string]any,
) (compozyconfig.WriteTarget, error) {
	if err := s.preserveAuthoredProviderEnabled(ctx, name, values); err != nil {
		return compozyconfig.WriteTarget{}, err
	}
	return compozyconfig.ResolveConfigWriteTarget(s.homePaths, "", compozyconfig.WriteScopeUser, "")
}

func (s *service) preserveProviderOptionalFields(
	ctx context.Context,
	name string,
	settings ProviderSettings,
) (ProviderSettings, error) {
	if providerOptionalFieldsSet(settings) {
		return settings, nil
	}
	cfg, _, err := s.loadConfig(ctx, ScopeUser, "", "")
	if err != nil {
		return ProviderSettings{}, fmt.Errorf("settings: load provider %q write-only fields: %w", name, err)
	}
	provider, ok := cfg.Providers[name]
	if !ok {
		return settings, nil
	}
	if !settings.AuthLoginCmdSet && strings.TrimSpace(settings.AuthLoginCmd) == "" {
		settings.AuthLoginCmd = strings.TrimSpace(provider.AuthLoginCmd)
	}
	if !settings.AuthACPMethodSet && strings.TrimSpace(settings.AuthACPMethod) == "" {
		settings.AuthACPMethod = strings.TrimSpace(provider.AuthACPMethod)
	}
	if settings.RuntimeMCP == "" {
		settings.RuntimeMCP = provider.EffectiveRuntimeMCP()
	}
	if settings.SteerCapability == "" {
		settings.SteerCapability = provider.SteerCapability
	}
	if settings.AutoCompactWindow == nil {
		settings.AutoCompactWindow = provider.AutoCompactWindow
	}
	if settings.SessionEnv == nil {
		settings.SessionEnv = compozyconfig.MergeSessionEnv(nil, provider.SessionEnv)
	}
	if !settings.VertexSet && settings.Vertex == nil {
		settings.Vertex = provider.Vertex.Clone()
	}
	return settings, nil
}

type preparedSecretWrite struct {
	description string
	ref         string
	kind        string
	value       string
}

func (s *service) prepareProviderSecretWrites(
	providerName string,
	secrets []ProviderSecretWrite,
) ([]preparedSecretWrite, error) {
	if len(secrets) == 0 {
		return nil, nil
	}
	if s.providerSecrets == nil {
		return nil, validationError(errors.New("settings: secret store is not available"))
	}
	prefix, err := vaultSecretOwnerPrefix("providers", providerName)
	if err != nil {
		return nil, validationError(err)
	}
	writes := make([]preparedSecretWrite, 0, len(secrets))
	for _, secret := range secrets {
		ref := vault.NormalizeRef(secret.SecretRef)
		if ref == "" {
			return nil, validationError(errors.New("settings: provider secret ref is required"))
		}
		if err := vault.ValidateSecretRefNamespace(ref, "providers"); err != nil {
			return nil, validationError(
				fmt.Errorf("%w: provider secret refs must use vault:providers/<provider>/<slot>", err),
			)
		}
		if !strings.HasPrefix(ref, prefix) {
			return nil, validationError(fmt.Errorf(
				"settings: provider secret ref %q must be scoped under %s",
				ref,
				strings.TrimSuffix(prefix, "/"),
			))
		}
		if strings.TrimSpace(secret.Value) == "" {
			return nil, validationError(errors.New("settings: provider secret value is required"))
		}
		writes = append(writes, preparedSecretWrite{
			description: fmt.Sprintf("provider secret %q", strings.TrimSpace(secret.Name)),
			ref:         ref,
			kind:        strings.TrimSpace(secret.Kind),
			value:       secret.Value,
		})
	}
	return writes, nil
}

func providerConfigFromSettings(settings ProviderSettings) compozyconfig.ProviderConfig {
	return compozyconfig.ProviderConfig{
		Command:           strings.TrimSpace(settings.Command),
		SteerCapability:   settings.SteerCapability,
		DisplayName:       strings.TrimSpace(settings.DisplayName),
		Models:            providerModelsConfigFromSettings(settings.Models),
		Harness:           settings.Harness,
		RuntimeProvider:   strings.TrimSpace(settings.RuntimeProvider),
		Transport:         strings.TrimSpace(settings.Transport),
		BaseURL:           strings.TrimSpace(settings.BaseURL),
		AuthMode:          settings.AuthMode,
		EnvPolicy:         settings.EnvPolicy,
		HomePolicy:        settings.HomePolicy,
		RuntimeMCP:        settings.RuntimeMCP,
		AuthStatusCmd:     strings.TrimSpace(settings.AuthStatusCmd),
		AuthLoginCmd:      strings.TrimSpace(settings.AuthLoginCmd),
		AuthACPMethod:     strings.TrimSpace(settings.AuthACPMethod),
		CredentialSlots:   providerCredentialSlotsFromSettings(settings.CredentialSlots),
		SessionEnv:        compozyconfig.MergeSessionEnv(nil, settings.SessionEnv),
		AutoCompactWindow: settings.AutoCompactWindow,
		Vertex:            normalizeProviderVertexConfig(settings.Vertex),
	}
}

func normalizeProviderVertexConfig(vertex *compozyconfig.ProviderVertexConfig) *compozyconfig.ProviderVertexConfig {
	if vertex == nil {
		return nil
	}
	normalized := &compozyconfig.ProviderVertexConfig{
		Enabled:                  cloneBoolPtr(vertex.Enabled),
		Project:                  strings.TrimSpace(vertex.Project),
		Location:                 strings.TrimSpace(vertex.Location),
		Auth:                     compozyconfig.ProviderVertexAuth(strings.TrimSpace(string(vertex.Auth))),
		CredentialsFileRef:       strings.TrimSpace(vertex.CredentialsFileRef),
		APIKeyRef:                strings.TrimSpace(vertex.APIKeyRef),
		ExpressDiscoveryEndpoint: strings.TrimSpace(vertex.ExpressDiscoveryEndpoint),
	}
	if normalized.IsZero() {
		return nil
	}
	return normalized
}

func providerCredentialSlotsFromSettings(
	slots []compozyconfig.ProviderCredentialSlot,
) []compozyconfig.ProviderCredentialSlot {
	values := make([]compozyconfig.ProviderCredentialSlot, 0, len(slots))
	for _, slot := range slots {
		normalized := compozyconfig.ProviderCredentialSlot{
			Name:      strings.TrimSpace(slot.Name),
			TargetEnv: strings.TrimSpace(slot.TargetEnv),
			SecretRef: strings.TrimSpace(slot.SecretRef),
			Kind:      strings.TrimSpace(slot.Kind),
			Required:  slot.Required,
		}
		if normalized.Name == "" && normalized.TargetEnv == "" && normalized.SecretRef == "" && normalized.Kind == "" {
			continue
		}
		values = append(values, normalized)
	}
	if len(values) == 0 {
		return nil
	}
	return values
}

func (s *service) storePreparedSecrets(ctx context.Context, writes []preparedSecretWrite) error {
	if len(writes) == 0 {
		return nil
	}
	if s.providerSecrets == nil {
		return validationError(errors.New("settings: secret store is not available"))
	}
	for _, write := range writes {
		if _, err := s.providerSecrets.PutSecret(ctx, write.ref, write.kind, write.value); err != nil {
			return fmt.Errorf("settings: store %s: %w", write.description, err)
		}
	}
	return nil
}

func vaultSecretOwnerPrefix(namespace string, owner string) (string, error) {
	normalizedNamespace := strings.Trim(strings.TrimSpace(namespace), "/")
	normalizedOwner := strings.Trim(strings.TrimSpace(owner), "/")
	if normalizedNamespace == "" {
		return "", errors.New("settings: secret namespace is required")
	}
	if normalizedOwner == "" {
		return "", errors.New("settings: secret owner is required")
	}
	prefix := "vault:" + normalizedNamespace + "/" + normalizedOwner + "/"
	if err := vault.ValidateSecretRef(prefix + "value"); err != nil {
		return "", fmt.Errorf("settings: invalid secret owner %q: %w", normalizedOwner, err)
	}
	return prefix, nil
}

func providerOptionalFieldsSet(settings ProviderSettings) bool {
	return (settings.AuthLoginCmdSet || strings.TrimSpace(settings.AuthLoginCmd) != "") &&
		(settings.AuthACPMethodSet || strings.TrimSpace(settings.AuthACPMethod) != "") &&
		(settings.VertexSet || settings.Vertex != nil) &&
		settings.RuntimeMCP != "" && settings.SteerCapability != "" &&
		settings.SessionEnv != nil && settings.AutoCompactWindow != nil
}
