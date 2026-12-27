package builtin

import toolspkg "github.com/compozy/compozy/internal/tools"

const uiInputSchema = `{
	"type":"object",
	"required":["messages"],
	"properties":{
		"messages":{
			"type":"array",
			"minItems":1,
			"maxItems":16,
			"items":{"type":"object"}
		}
	},
	"additionalProperties":false
}`

const uiAckSchema = `{
	"type":"object",
	"required":["accepted","surfaces"],
	"properties":{
		"accepted":{"type":"boolean"},
		"surface_id":{"type":"string"},
		"revision":{"type":"integer","minimum":1},
		"surfaces":{
			"type":"array",
			"items":{
				"type":"object",
				"required":["surface_id","revision"],
				"properties":{
					"surface_id":{"type":"string"},
					"revision":{"type":"integer","minimum":1}
				},
				"additionalProperties":false
			}
		}
	},
	"additionalProperties":false
}`

const uiCatalogInputSchema = `{"type":"object","properties":{},"additionalProperties":false}`

const uiCatalogOutputSchema = `{"type":"object","additionalProperties":true}`

func uiDescriptors() []toolspkg.Descriptor {
	ui := nativeDescriptor(
		toolspkg.ToolIDUI,
		"ui",
		"UI Surface",
		"Publish A2UI 1.0 surfaces (createSurface, updateComponents, updateDataModel, deleteSurface) into this session. "+
			"Messages are validated against the closed compozy/ui/v1 catalog; a rejected message returns code, reason "+
			"and path so you can fix it in the same turn.",
		uiInputSchema,
		toolspkg.RiskMutating,
		false,
		false,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDUI},
		[]string{"ui", "surface", "a2ui", "render", "form", "chart", "card"},
		[]string{"show a form", "render a chart", "interactive card", "ask with buttons"},
	)
	ui.OutputSchema = []byte(uiAckSchema)
	ui.RequiresInteraction = false

	catalog := nativeDescriptor(
		toolspkg.ToolIDUICatalog,
		"ui_catalog",
		"UI Catalog",
		"Read the compact compozy/ui/v1 catalog: component names, props, enums, action rules, surfaceId rule and budgets. "+
			"Call this before publishing a surface so every component and property you use exists.",
		uiCatalogInputSchema,
		toolspkg.RiskRead,
		true,
		false,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDUI},
		[]string{"ui", "surface", "a2ui", "catalog", "components"},
		[]string{"which ui components", "surface schema", "a2ui catalog"},
	)
	catalog.OutputSchema = []byte(uiCatalogOutputSchema)
	return []toolspkg.Descriptor{ui, catalog}
}
