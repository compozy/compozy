package settings

import (
	"maps"
	"slices"

	compozyconfig "github.com/compozy/compozy/internal/config"

	"github.com/compozy/compozy/internal/resources"
)

func cloneProviderSettings(value ProviderSettings) ProviderSettings {
	value.Models = cloneProviderModelsConfig(value.Models)
	value.CredentialSlots = append([]compozyconfig.ProviderCredentialSlot(nil), value.CredentialSlots...)
	value.SessionEnv = compozyconfig.MergeSessionEnv(nil, value.SessionEnv)
	return value
}

func cloneBoolPtr(value *bool) *bool {
	if value == nil {
		return nil
	}
	return new(*value)
}

func cloneProviderItem(value *ProviderItem) ProviderItem {
	if value == nil {
		return ProviderItem{}
	}
	cloned := *value
	cloned.Settings = cloneProviderSettings(value.Settings)
	cloned.Credentials = append([]ProviderCredentialStatus(nil), value.Credentials...)
	cloned.SessionEnvStatus = append([]ProviderCredentialStatus(nil), value.SessionEnvStatus...)
	cloned.SourceMetadata = cloneSourceMetadata(value.SourceMetadata)
	if value.Fallback != nil {
		fallback := *value.Fallback
		fallback.Settings = cloneProviderSettings(fallback.Settings)
		cloned.Fallback = &fallback
	}
	return cloned
}

func cloneHookItem(value *HookItem) HookItem {
	cloned := *value
	cloned.SourceMetadata = cloneSourceMetadata(cloned.SourceMetadata)
	cloned.Declaration = cloned.Declaration.Clone()
	return cloned
}

func cloneStringMap(values map[string]string) map[string]string {
	if len(values) == 0 {
		return nil
	}
	return maps.Clone(values)
}

func cloneAllowedKinds(values []resources.ResourceKind) []resources.ResourceKind {
	if len(values) == 0 {
		return nil
	}
	return slices.Clone(values)
}
