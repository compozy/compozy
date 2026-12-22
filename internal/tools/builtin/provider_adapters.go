package builtin

import toolspkg "github.com/compozy/compozy/internal/tools"

func providerAdapterDescriptors() []toolspkg.Descriptor {
	return []toolspkg.Descriptor{
		nativeDescriptor(
			toolspkg.ToolIDProviderAdapterStatus,
			"provider_adapter_status",
			"Provider Adapter Status",
			"Read the installed, previous, and available version of the ACP adapter that CompozyOS manages "+
				"for a built-in provider. Never contacts the npm registry.",
			`{"type":"object","properties":{"provider_id":{"type":"string","minLength":1}},"required":["provider_id"],"additionalProperties":false}`,
			toolspkg.RiskRead,
			true,
			false,
			false,
			[]toolspkg.ToolsetID{toolspkg.ToolsetIDProviderAdapters},
			[]string{providerModelsProvidersKey, "adapter"},
			[]string{"provider adapter", "ACP adapter version", "adapter update"},
		),
		nativeDescriptor(
			toolspkg.ToolIDProviderAdapterManage,
			"provider_adapter_manage",
			"Provider Adapter Manage",
			"Change the managed ACP adapter of a built-in provider. check reads the npm registry. "+
				"update starts an install and returns before it ends. rollback selects the previous version. "+
				"Only new sessions use the changed version.",
			`{"type":"object","properties":{"provider_id":{"type":"string","minLength":1},"action":{"type":"string","enum":["check","update","rollback"]}},"required":["provider_id","action"],"additionalProperties":false}`,
			toolspkg.RiskMutating,
			false,
			false,
			true,
			[]toolspkg.ToolsetID{toolspkg.ToolsetIDProviderAdapters},
			[]string{providerModelsProvidersKey, "adapter", "update"},
			[]string{"update provider adapter", "roll back provider adapter", "check adapter update"},
		),
	}
}
