package builtin

import (
	"sync"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

const (
	providerModelsProvidersKey = "providers"
)

const (
	providerModelsModelsKey = "models"
)

var providerModelTools = sync.OnceValue(func() []toolspkg.Descriptor {
	return []toolspkg.Descriptor{
		withResultViews(nativeDescriptor(
			toolspkg.ToolIDProviderModelsList,
			"provider_models_list",
			"Provider Models List",
			"List models discovered with the daemon provider route. A workspace session can override that route.",
			providerModelsListInputSchema,
			toolspkg.RiskRead,
			true,
			false,
			false,
			[]toolspkg.ToolsetID{toolspkg.ToolsetIDProviderModels},
			[]string{providerModelsProvidersKey, providerModelsModelsKey, descriptorKeywordCatalog},
			[]string{"provider models", "model catalog", "list models"},
		), providerListCompactOutputSchema, `{"type":"object"}`),
		nativeDescriptor(
			toolspkg.ToolIDProviderModelsRefresh,
			"provider_models_refresh",
			"Provider Models Refresh",
			"Refresh models on the daemon provider route. Workspace session overrides do not retarget discovery.",
			providerModelsRefreshInputSchema,
			toolspkg.RiskMutating,
			false,
			false,
			false,
			[]toolspkg.ToolsetID{toolspkg.ToolsetIDProviderModels},
			[]string{providerModelsProvidersKey, providerModelsModelsKey, descriptorKeywordCatalog, "refresh"},
			[]string{"refresh provider models", "refresh model catalog"},
		),
		nativeDescriptor(
			toolspkg.ToolIDProviderModelsStatus,
			"provider_models_status",
			"Provider Models Status",
			"Read provider model catalog source status.",
			providerModelsStatusInputSchema,
			toolspkg.RiskRead,
			true,
			false,
			false,
			[]toolspkg.ToolsetID{toolspkg.ToolsetIDProviderModels},
			[]string{
				providerModelsProvidersKey,
				providerModelsModelsKey,
				descriptorKeywordCatalog,
				descriptorKeywordStatus,
			},
			[]string{"provider model status", "model catalog status"},
		),
		withRequiredCapabilities(
			withResultViews(nativeDescriptor(
				toolspkg.ToolIDProviderModelsCurate,
				"provider_models_curate",
				"Provider Models Curate",
				"Curate one provider model through the validated live settings lifecycle.",
				providerModelsCurateInputSchema,
				toolspkg.RiskMutating,
				false,
				false,
				false,
				[]toolspkg.ToolsetID{toolspkg.ToolsetIDProviderModels},
				[]string{providerModelsProvidersKey, providerModelsModelsKey, descriptorKeywordCatalog, "curate"},
				[]string{"curate provider model", "hide model", "feature model", "set model reasoning default"},
			), providerCurateCompactOutputSchema, `{"type":"object"}`),
			"providers.models.write",
		),
	}
})

func providerModelsDescriptors() []toolspkg.Descriptor {
	return providerModelTools()
}

const providerModelsListInputSchema = `{
	"type":"object",
		"properties":{
			"provider_id":{"type":"string"},
			"source_id":{"type":"string"},
			"view":{"type":"string","enum":["curated","all"]},
			"include_stale":{"type":"boolean"}
		},
	"additionalProperties":false
}`

const providerModelsRefreshInputSchema = `{
	"type":"object",
	"properties":{
		"provider_id":{"type":"string"},
		"source_id":{"type":"string"},
		"force":{"type":"boolean"},
		"request_id":{"type":"string"}
	},
	"additionalProperties":false
}`

const providerModelsStatusInputSchema = `{
	"type":"object",
	"properties":{
		"provider_id":{"type":"string"}
	},
	"additionalProperties":false
}`

const providerModelsCurateInputSchema = `{
	"type":"object",
	"required":["provider_id","model_id"],
	"properties":{
		"provider_id":{"type":"string"},
		"model_id":{"type":"string"},
		"hidden":{"type":"boolean"},
		"featured":{"type":"boolean"},
		"deprecated":{"type":"boolean"},
		"default_effort":{"type":"string","enum":["none","minimal","low","medium","high","xhigh","max","ultra"]},
		"default_speed":{"type":"string","enum":["normal","fast"]}
	},
	"additionalProperties":false
}`
