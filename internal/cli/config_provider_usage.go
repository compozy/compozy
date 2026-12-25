package cli

import (
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

const (
	configUsagePathUnsupported      = "cli: unsupported provider usage config path %q"
	configProviderUsageProvidersKey = "providers"
	configProviderUsageEnabledKey   = "enabled"
	configProviderUsageKeychainKey  = "keychain_access"
)

// applyDaemonProviderUsageValue saves the provider usage section through the
// daemon with one key changed. The section apply changes only this section,
// so unrelated restart-required edits on disk cannot hold it back, and it
// names the CLI's acting profile so a Keychain consent change collects for
// that profile rather than `default`.
func applyDaemonProviderUsageValue(
	cmd *cobra.Command,
	deps commandDeps,
	client DaemonClient,
	path []string,
	value any,
) (SettingsMutationRecord, error) {
	cfg, err := deps.loadConfig()
	if err != nil {
		return SettingsMutationRecord{}, wrapCLIError("cli: load current config for daemon-backed config set", err)
	}
	if err := applyProviderUsageConfigValue(&cfg.ProviderUsage, path, value); err != nil {
		return SettingsMutationRecord{}, err
	}
	profile, err := resolveConfigDisplayProfile(cmd, deps)
	if err != nil {
		return SettingsMutationRecord{}, err
	}
	return client.UpdateSettingsProviderUsage(cmd.Context(), UpdateSettingsProviderUsageRequest{
		Config: settingsProviderUsagePayloadFromConfig(cfg.ProviderUsage),
	}, profile)
}

// applyProviderUsageConfigValue sets one provider_usage key on a copy of the
// loaded config, so the daemon receives the whole section with one change.
func applyProviderUsageConfigValue(cfg *compozyconfig.ProviderUsageConfig, path []string, value any) error {
	key := strings.Join(path, ".")
	if cfg == nil || len(path) < 2 || path[0] != compozyconfig.ProviderUsageConfigKey {
		return cliErrorf(configUsagePathUnsupported, key)
	}
	switch {
	case len(path) == 2 && path[1] == configProviderUsageEnabledKey:
		return assignConfigValue(path, value, &cfg.Enabled, "boolean")
	case len(path) == 2 && path[1] == "refresh_interval":
		raw, ok := value.(string)
		if !ok {
			return cliErrorf("cli: config set %q expects a duration, got %T", key, value)
		}
		interval, err := time.ParseDuration(raw)
		if err != nil {
			return wrapCLIError("cli: config set %q", err, key)
		}
		cfg.RefreshInterval = interval
		return nil
	case len(path) == 4 && path[1] == configProviderUsageProvidersKey:
		*cfg = cfg.Clone()
		if cfg.Providers == nil {
			cfg.Providers = map[string]compozyconfig.ProviderUsageProviderConfig{}
		}
		providerName := path[2]
		provider, known := cfg.Providers[providerName]
		if !known {
			provider.Enabled = true
		}
		var err error
		switch path[3] {
		case configProviderUsageEnabledKey:
			err = assignConfigValue(path, value, &provider.Enabled, "boolean")
		case configProviderUsageKeychainKey:
			err = assignConfigValue(path, value, &provider.KeychainAccess, "boolean")
		default:
			err = cliErrorf(configUsagePathUnsupported, key)
		}
		if err != nil {
			return err
		}
		cfg.Providers[providerName] = provider
		return nil
	default:
		return cliErrorf(configUsagePathUnsupported, key)
	}
}

// settingsProviderUsagePayloadFromConfig mirrors the settings section read DTO:
// keychain_access is sent only for the Keychain providers it is valid for.
func settingsProviderUsagePayloadFromConfig(
	cfg compozyconfig.ProviderUsageConfig,
) contract.SettingsProviderUsagePayload {
	providers := make(map[string]contract.SettingsProviderUsageProviderPayload, len(cfg.Providers))
	for id, provider := range cfg.Providers {
		entry := contract.SettingsProviderUsageProviderPayload{Enabled: new(provider.Enabled)}
		if compozyconfig.ProviderUsageKeychainProvider(id) {
			entry.KeychainAccess = new(provider.KeychainAccess)
		}
		providers[id] = entry
	}
	return contract.SettingsProviderUsagePayload{
		Enabled:         cfg.Enabled,
		RefreshInterval: cfg.RefreshInterval.String(),
		Providers:       providers,
	}
}
