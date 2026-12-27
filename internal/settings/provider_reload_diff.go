package settings

import (
	"maps"
	"reflect"
	"slices"

	compozyconfig "github.com/compozy/compozy/internal/config"
)

func diffProviderSettings(
	current map[string]compozyconfig.ProviderConfig,
	desired map[string]compozyconfig.ProviderConfig,
) []string {
	if reflect.DeepEqual(current, desired) {
		return nil
	}
	providerIDs := make(map[string]struct{}, len(current)+len(desired))
	for providerID := range current {
		providerIDs[providerID] = struct{}{}
	}
	for providerID := range desired {
		providerIDs[providerID] = struct{}{}
	}
	orderedIDs := slices.Sorted(maps.Keys(providerIDs))

	changed := make([]string, 0, len(orderedIDs))
	for _, providerID := range orderedIDs {
		currentProvider := current[providerID]
		desiredProvider := desired[providerID]
		if reflect.DeepEqual(currentProvider, desiredProvider) {
			continue
		}

		// The effective MCP value decides, and it is read before the fields are cleared:
		// the cleared copies always report the "load" default.
		currentRuntimeMCP := currentProvider.EffectiveRuntimeMCP()
		desiredRuntimeMCP := desiredProvider.EffectiveRuntimeMCP()
		// The authored value decides: the effective value also carries the default, and a
		// profile overlay must not look like a global change.
		currentProvider.RuntimeMCP = ""
		desiredProvider.RuntimeMCP = ""
		currentModels := currentProvider.Models
		desiredModels := desiredProvider.Models
		currentEnabled := currentProvider.Enabled
		desiredEnabled := desiredProvider.Enabled
		currentProvider.Models = compozyconfig.ProviderModelsConfig{}
		desiredProvider.Models = compozyconfig.ProviderModelsConfig{}
		currentProvider.Enabled = nil
		desiredProvider.Enabled = nil
		if !reflect.DeepEqual(currentProvider, desiredProvider) {
			changed = append(changed, "providers."+providerID)
		}
		// The effective value decides: an unwritten choice and the "load" default are the
		// same behavior, so materializing the default is not a change of the MCP choice.
		if currentRuntimeMCP != desiredRuntimeMCP {
			changed = append(changed, "providers."+providerID+".runtime_mcp")
		}
		if !reflect.DeepEqual(currentModels, desiredModels) {
			changed = append(changed, "providers."+providerID+".models")
		}
		if !reflect.DeepEqual(currentEnabled, desiredEnabled) {
			changed = append(changed, "providers."+providerID+".enabled")
		}
	}
	return changed
}
