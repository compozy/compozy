package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"slices"
	"strings"
	"sync"

	config "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/modelcatalog"
	"github.com/compozy/compozy/internal/procutil"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/providerenv"
	"github.com/compozy/compozy/internal/providerexec"
	"github.com/compozy/compozy/internal/providerproxy"
	"github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/providerusage"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/subprocess"
	"github.com/compozy/compozy/internal/vault"
)

const openCodeUsageProvider = "opencode"

// Resolve on each domain reconciliation so replaced bound secrets are fenced by
// the collector's credential identity, including changes without a config edit.
type providerUsageResolver struct {
	mu         sync.RWMutex
	cfg        config.Config
	home       config.HomePaths
	baseEnv    []string
	profiles   *profile.Manager
	secrets    modelcatalog.ProviderSecretResolver
	metadata   providers.VaultRefResolver
	collectors providerusage.Registry
	proxy      *providerproxy.Service
	logger     *slog.Logger
	// selectorWarned holds the selector key last logged as missing per profile ID and provider, so a
	// gated alias logs once per change instead of on every resolution. syncProfiles prunes removed profiles.
	selectorWarned   sync.Map
	unresolvedWarned sync.Map
}

// Targets skips archived and reserved profiles so they cannot block reconciliation.
func (r *providerUsageResolver) Targets(ctx context.Context, profileID string) ([]providerusage.Target, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("provider usage: resolve targets: %w", err)
	}
	profileName := daemonDefaultProfileName
	if r.profiles != nil {
		name, err := r.profiles.ProfileName(ctx, profileID)
		// Archived or lifecycle-reserved profiles cannot own new collection work;
		// they publish no targets instead of failing reconciliation for every profile.
		if errors.Is(err, profile.ErrArchived) || errors.Is(err, profile.ErrUnavailable) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		profileName = name
	} else if profileID != store.DefaultProfileID {
		return nil, providerusage.NewUsageError(providerusage.ErrorCodeProfileNotFound, profileID)
	}
	hasOverlay, err := config.HasProviderUsageProfileOverlay(r.home, profileName)
	if err != nil {
		return nil, fmt.Errorf("provider usage: load profile layer: %w", err)
	}
	if !hasOverlay {
		r.mu.RLock()
		view := config.Config{
			Providers:     r.cfg.Providers,
			ProviderUsage: r.cfg.ProviderUsage,
		}
		r.mu.RUnlock()
		return r.targetsForProfile(ctx, profileID, profileName, &view)
	}
	r.mu.RLock()
	cfg := config.CloneConfig(&r.cfg)
	r.mu.RUnlock()
	if err := config.ApplyProviderUsageProfile(r.home, profileName, &cfg); err != nil {
		return nil, fmt.Errorf("provider usage: load profile layer: %w", err)
	}
	return r.targetsForProfile(ctx, profileID, profileName, &cfg)
}

func (r *providerUsageResolver) targetsForProfile(
	ctx context.Context, profileID, profileName string, cfg *config.Config,
) ([]providerusage.Target, error) {
	ids := config.ProviderInventoryIDs(cfg)
	r.pruneUnresolvedWarnings(profileID, ids)
	var envs usageRouteEnvs
	targets := make([]providerusage.Target, 0, len(ids))
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("provider usage: resolve provider: %w", err)
		}
		provider, err := cfg.ResolveProvider(id)
		warningKey := profileID + "\x00" + id
		if err != nil {
			if _, logged := r.unresolvedWarned.LoadOrStore(warningKey, true); !logged && r.logger != nil {
				r.logger.Warn("provider_usage.provider_unresolved", "profile_id", profileID, "provider", id)
			}
			continue
		}
		r.unresolvedWarned.Delete(warningKey)
		target := providerusage.Target{ProfileID: profileID, ProviderID: id, ProviderName: provider.DisplayName}
		if target.ProviderName == "" {
			target.ProviderName = id
		}
		authMode := provider.EffectiveAuthMode()
		if authMode == config.ProviderAuthModeNativeCLI {
			target.AuthRouteFingerprint = providers.AuthenticationRouteFingerprint(id, provider)
		}
		target.CollectorID = r.collectorFamily(id, provider)
		proxyRouted := authMode != config.ProviderAuthModeBoundSecret &&
			authMode != config.ProviderAuthModeNone &&
			r.isProxyRouted(id) &&
			r.collectors[providerusage.ProviderProxyCollectorID] != nil
		switch {
		case cfg.IsProviderDisabled(id) || !cfg.ProviderUsage.ProviderEnabled(id):
			target.Error = providerusage.NewUsageError(providerusage.ErrorCodeDisabled, id)
		case proxyRouted:
			target.AuthRouteFingerprint = ""
			target.CollectorID = providerusage.ProviderProxyCollectorID
			target.RouteFingerprint = providerUsageProxyRouteFingerprint(r.proxy, id)
		case r.collectors[target.CollectorID] == nil:
			target.Error = providerusage.NewUsageError(providerusage.ErrorCodeNoCollector, id)
		case !config.ProviderUsageAuthSupported(target.CollectorID, authMode):
			target.Error = providerusage.NewUsageError(providerusage.ErrorCodeNoCollector, id)
			target.Error.Message = "Usage collection does not support this provider authentication mode"
		default:
			route, fingerprint, routeErr := r.route(
				ctx,
				profileID,
				profileName,
				id,
				target.CollectorID,
				provider,
				cfg.ProviderUsage.KeychainAccess(target.CollectorID),
				envs.clone(r.baseEnv, provider.EffectiveEnvPolicy()),
			)
			if err := ctx.Err(); err != nil {
				return nil, fmt.Errorf("provider usage: resolve route: %w", err)
			}
			target.Route, target.RouteFingerprint = route, fingerprint
			if routeErr != nil {
				target.Error = providerusage.AsUsageError(routeErr, id)
			}
		}
		if target.Error != nil {
			target.Status = target.Error.Status()
		}
		targets = append(targets, target)
	}
	return targets, nil
}

// One resolution filters each policy at most once. Routes own their slices
// because launch overrides and credential removal can mutate the environment.
type usageRouteEnvs struct {
	filtered []string
	isolated []string
}

func (e *usageRouteEnvs) clone(base []string, policy config.ProviderEnvPolicy) []string {
	if policy == config.ProviderEnvPolicyIsolated {
		if e.isolated == nil {
			e.isolated = procutil.IsolatedDaemonEnv(base)
		}
		return slices.Clone(e.isolated)
	}
	if e.filtered == nil {
		e.filtered = procutil.FilteredDaemonEnv(base)
	}
	return slices.Clone(e.filtered)
}

func (r *providerUsageResolver) isProxyRouted(providerID string) bool {
	if r.proxy == nil {
		return false
	}
	_, routed := r.proxy.Pool(providerID, "")
	return routed
}

// collectorFamily picks the collector family that owns a provider's usage among registered collectors.
func (r *providerUsageResolver) collectorFamily(id string, provider config.ProviderConfig) string {
	return config.ProviderUsageFamily(id, provider, func(family string) bool { return r.collectors[family] != nil })
}

func (r *providerUsageResolver) route(
	ctx context.Context, profileID, profileName, id, collectorID string, provider config.ProviderConfig, keychain bool,
	env []string,
) (providerusage.ResolvedRoute, string, error) {
	parsed, err := config.ParseLaunchCommand(provider.Command)
	if err != nil {
		return providerusage.ResolvedRoute{}, "", providerusage.NewUsageError(
			providerusage.ErrorCodeProviderUnavailable,
			id,
		)
	}
	homePolicy := provider.EffectiveHomePolicy()
	env, err = providerenv.ResolveHomeEnv(r.home, id, homePolicy, env)
	if err != nil {
		return providerusage.ResolvedRoute{}, "", providerusage.NewUsageError(
			providerusage.ErrorCodeProviderUnavailable,
			id,
		)
	}
	windowsOpenCode := runtime.GOOS == daemonWindowsGOOS && collectorID == openCodeUsageProvider
	if windowsOpenCode && id == openCodeUsageProvider {
		env = openCodeWindowsUsageEnv(env, r.baseEnv, homePolicy)
	}
	// Session startup applies the home policy first and the launch command's environment last.
	env, owned, command, err := applyLaunchEnvironment(env, parsed, windowsOpenCode)
	if err != nil {
		usageErr := providerusage.NewUsageError(providerusage.ErrorCodeProviderUnavailable, id)
		usageErr.Message = err.Error()
		return providerusage.ResolvedRoute{}, "", usageErr
	}
	if usageErr := r.aliasSelectorError(profileID, id, collectorID, provider, env, owned); usageErr != nil {
		return providerusage.ResolvedRoute{}, "", usageErr
	}
	// Declared credentials never remain in the general child environment.
	for _, slot := range provider.EffectiveCredentialSlots() {
		key := slot.TargetEnv
		if windowsOpenCode {
			key = strings.ToUpper(key)
		}
		env = slices.DeleteFunc(env, func(entry string) bool { return strings.HasPrefix(entry, key+"=") })
	}
	route := providerusage.ResolvedRoute{
		Env:            env,
		BoundSecrets:   map[string]string{},
		KeychainAccess: keychain,
	}
	if err := r.bindSecrets(ctx, profileName, id, provider, &route); err != nil {
		return route, "", err
	}

	route.NativeCommand, err = r.resolveUsageCommand(ctx, id, collectorID, provider, command, env)
	if err != nil {
		return route, "", err
	}
	// Reuse the catalog's execution fingerprint, plus the resolved environment and
	// native binary identity. Secret values are fenced separately by collectors.
	source, err := modelcatalog.NewLiveProviderSource(
		id,
		provider,
		&modelcatalog.LiveProviderSourcesConfig{HomePaths: r.home, BaseEnv: env, SecretResolver: r.secrets},
	)
	var fingerprint string
	if err != nil {
		fingerprint = config.CommandFingerprint(provider.Command)
	} else {
		fingerprint, err = source.CatalogExecutionFingerprint()
		if err != nil {
			return route, "", providerusage.NewUsageError(providerusage.ErrorCodeProviderUnavailable, id)
		}
	}
	return route, modelcatalog.CatalogExecutionFingerprint(
		fingerprint,
		strings.Join(env, "\x00"),
		route.NativeCommand,
		fmt.Sprint(route.KeychainAccess),
	), nil
}

func (r *providerUsageResolver) resolveUsageCommand(
	ctx context.Context,
	id, collectorID string,
	provider config.ProviderConfig,
	command config.LaunchCommand,
	env []string,
) (string, error) {
	if collectorID == openCodeUsageProvider {
		base, err := providerexec.DeriveOpenCodeDiscoveryBase(command)
		if err != nil || len(base.Args) != 0 {
			usage := providerusage.NewUsageError(providerusage.ErrorCodeProviderUnavailable, id)
			usage.Message = "Set the provider command to an installed OpenCode 2 CLI followed by acp"
			return "", usage
		}
		if executable, err := subprocess.ResolveExecutable(base.Executable, env, ""); err == nil {
			return executable, nil
		}
		return "", nil
	}
	if provider.EffectiveAuthMode() != config.ProviderAuthModeNativeCLI {
		return "", nil
	}
	native, err := providers.NativeCLIStatus(
		ctx, provider, &providers.ProbeEnv{ProviderName: id, HomePaths: r.home, CommandEnv: env},
	)
	if err == nil && native != nil && native.Present {
		return native.Path, nil
	}
	return "", nil
}

// aliasSelectorError fails closed for a native-CLI alias whose effective account variable was not
// assigned a non-empty value by its own launch command: inherited daemon values would read the
// default account and publish its quota under the alias. The family-ID provider and bound-secret
// aliases are exempt.
func (r *providerUsageResolver) aliasSelectorError(
	profileID, id, collectorID string, provider config.ProviderConfig, env []string, owned map[string]bool,
) *providerusage.UsageError {
	if id == collectorID || provider.EffectiveAuthMode() != config.ProviderAuthModeNativeCLI {
		return nil
	}
	selector, ok := r.collectors[collectorID].(providerusage.AccountSelector)
	if !ok {
		return nil
	}
	key := selector.SelectorKey(env)
	warnedKey := profileID + "\x00" + id
	if key == "" || owned[key] {
		r.selectorWarned.Delete(warnedKey)
		return nil
	}
	previous, logged := r.selectorWarned.Swap(warnedKey, key)
	if (!logged || previous != key) && r.logger != nil {
		r.logger.Warn("provider_usage.alias_selector_missing",
			"provider", id, "collector", collectorID, "selector_key", key)
	}
	usageErr := providerusage.NewUsageError(providerusage.ErrorCodeAuthMissing, id)
	usageErr.Message = "Set " + key + " in this provider's command so CompozyOS reads its own sign-in"
	return usageErr
}

func (r *providerUsageResolver) pruneUnresolvedWarnings(profileID string, ids []string) {
	r.unresolvedWarned.Range(func(key, _ any) bool {
		owner, id, _ := strings.Cut(fmt.Sprint(key), "\x00")
		if _, exists := slices.BinarySearch(ids, id); owner == profileID && !exists {
			r.unresolvedWarned.Delete(key)
		}
		return true
	})
}

// pruneSelectorWarnings forgets provider warnings of profiles that no longer exist.
func (r *providerUsageResolver) pruneSelectorWarnings(profileIDs []string) {
	for _, warnings := range []*sync.Map{&r.selectorWarned, &r.unresolvedWarned} {
		warnings.Range(func(key, _ any) bool {
			profileID, _, _ := strings.Cut(fmt.Sprint(key), "\x00")
			if !slices.Contains(profileIDs, profileID) {
				warnings.Delete(key)
			}
			return true
		})
	}
}

func (r *providerUsageResolver) bindSecrets(
	ctx context.Context,
	profileName, id string,
	provider config.ProviderConfig,
	route *providerusage.ResolvedRoute,
) error {
	if provider.EffectiveAuthMode() == config.ProviderAuthModeBoundSecret {
		slots, err := providers.ProfileCredentialSlots(
			ctx,
			id,
			profileName,
			provider.EffectiveCredentialSlots(),
			r.metadata,
		)
		if err != nil {
			return providerusage.NewUsageError(providerusage.ErrorCodeAuthMissing, id)
		}
		for _, slot := range slots {
			if slot.SecretRef == "" || r.secrets == nil {
				if slot.Required {
					return providerusage.NewUsageError(providerusage.ErrorCodeAuthMissing, id)
				}
				continue
			}
			value, err := r.secrets.ResolveRef(ctx, vault.NormalizeRef(slot.SecretRef))
			if err != nil || value == "" {
				if slot.Required {
					return providerusage.NewUsageError(providerusage.ErrorCodeAuthMissing, id)
				}
				continue
			}
			route.BoundSecrets[slot.Name] = value
		}
	}
	return nil
}
