package config

// ProviderAdaptersConfigKey is the root of the managed ACP adapter settings.
const ProviderAdaptersConfigKey = "provider_adapters"

// ProviderAdaptersConfig controls the ACP adapters that CompozyOS installs for built-in providers.
type ProviderAdaptersConfig struct {
	// AutoUpdate installs eligible adapter releases in the background. When it is off,
	// CompozyOS still reports an available release and repairs an installed version.
	AutoUpdate bool `toml:"auto_update"`
}

func DefaultProviderAdaptersConfig() ProviderAdaptersConfig {
	return ProviderAdaptersConfig{AutoUpdate: true}
}

type providerAdaptersOverlay struct {
	AutoUpdate *bool `toml:"auto_update"`
}

func (o *providerAdaptersOverlay) Apply(dst *ProviderAdaptersConfig) {
	applyOptional(o.AutoUpdate, &dst.AutoUpdate)
}
