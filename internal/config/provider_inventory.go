package config

import (
	"maps"
	"slices"
)

// ProviderInventoryNames lists built-in and configured provider names, sorted and canonical.
func ProviderInventoryNames(cfg *Config) []string {
	return providerInventory(cfg, true)
}

// ProviderInventoryIDs preserves raw configured keys for per-alias usage and
// unresolved-provider warnings, including keys that fail resolution.
func ProviderInventoryIDs(cfg *Config) []string {
	return providerInventory(cfg, false)
}

func providerInventory(cfg *Config, canonical bool) []string {
	var configured map[string]ProviderConfig
	if cfg != nil {
		configured = cfg.Providers
	}
	names := make([]string, 0, len(builtinProviders)+len(configured))
	names = slices.AppendSeq(names, maps.Keys(builtinProviders))
	for name := range configured {
		if canonical {
			name = CanonicalProviderName(name)
			if name == "" {
				continue
			}
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return slices.Compact(names)
}
