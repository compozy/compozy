package builtin

import (
	"sync"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

const (
	catalogToolsKey = "tools"
)

const (
	catalogRegistryKey = "registry"
)

const (
	catalogCatalogKey            = "catalog"
	toolListMaxResultBytes int64 = 1 << 20
)

var catalogTools = sync.OnceValue(func() []toolspkg.Descriptor {
	return []toolspkg.Descriptor{
		toolListDescriptor(),
		routerDescriptor(),
		nativeDescriptor(
			toolspkg.ToolIDToolSearch,
			"tool_search",
			"Tool Search",
			"Search the caller's tool catalog with diagnostics; defaults to 20 results, continued with next_offset.",
			toolSearchInputSchema,
			toolspkg.RiskRead,
			true,
			false,
			false,
			[]toolspkg.ToolsetID{toolspkg.ToolsetIDBootstrap, toolspkg.ToolsetIDCatalog},
			[]string{catalogToolsKey, catalogRegistryKey, catalogCatalogKey},
			[]string{"find tools", "tool registry search"},
		),
		nativeDescriptor(
			toolspkg.ToolIDToolInfo,
			"tool_info",
			"Tool Info",
			"Read one known tool descriptor and effective callable or denied diagnostics view.",
			toolInfoInputSchema,
			toolspkg.RiskRead,
			true,
			false,
			false,
			[]toolspkg.ToolsetID{toolspkg.ToolsetIDBootstrap, toolspkg.ToolsetIDCatalog},
			[]string{catalogToolsKey, catalogRegistryKey, descriptorKeywordDiagnostics},
			[]string{"tool descriptor", "tool policy diagnostics"},
		),
	}
})

func routerDescriptor() toolspkg.Descriptor {
	const input = `{"type":"object","required":["tool_id"],"properties":{"tool_id":{"type":"string"},"arguments":{"type":"object"}},"additionalProperties":false}`
	d := nativeDescriptor(toolspkg.ToolIDToolCall, "tool_call", "Tool Call",
		"Call one visible session tool by canonical tool ID. "+
			"Use compozy__tool_search to find the ID and compozy__tool_info to read its input schema. "+
			"Policy, approval and hooks apply to the called tool.",
		input, toolspkg.RiskOpenWorld, false, false, true,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDBootstrap, toolspkg.ToolsetIDCatalog},
		[]string{catalogToolsKey, catalogCatalogKey}, []string{"call tool"})
	d.InputSchema = []byte(input)
	d.OutputSchema = nil
	return d
}

func toolListDescriptor() toolspkg.Descriptor {
	descriptor := nativeDescriptor(
		toolspkg.ToolIDToolList,
		"tool_list",
		"Tool List",
		"List tools currently callable in the caller's effective registry projection.",
		toolListInputSchema,
		toolspkg.RiskRead,
		true,
		false,
		false,
		[]toolspkg.ToolsetID{toolspkg.ToolsetIDBootstrap, toolspkg.ToolsetIDCatalog},
		[]string{catalogToolsKey, catalogRegistryKey, catalogCatalogKey},
		[]string{"available tools", "tool registry"},
	)
	descriptor.SetMaxResultBytes(toolListMaxResultBytes)
	return descriptor
}

func catalogDescriptors() []toolspkg.Descriptor {
	descriptors := make([]toolspkg.Descriptor, len(catalogTools()))
	for i, d := range catalogTools() {
		switch d.ID {
		case toolspkg.ToolIDToolList:
			d = withResultViews(d, toolListCompactSchema, string(d.OutputSchema))
		case toolspkg.ToolIDToolSearch:
			d = withResultViews(d, toolSearchCompactSchema, string(d.OutputSchema))
		}
		descriptors[i] = d
	}
	return descriptors
}

const toolListInputSchema = `{
	"type":"object",
	"properties":{
		"offset":{"type":"integer","minimum":0},
		"limit":{"type":"integer","minimum":0,"maximum":100}
	},
	"additionalProperties":false
}`

const toolSearchInputSchema = `{
	"type":"object",
	"required":["query"],
	"properties":{
		"query":{"type":"string"},
		"offset":{"type":"integer","minimum":0},
		"limit":{"type":"integer","minimum":0,"maximum":100,"description":"Page size; omitted or zero uses 20."}
	},
	"additionalProperties":false
}`

const toolInfoInputSchema = `{
	"type":"object",
	"required":["tool_id"],
	"properties":{
		"tool_id":{"type":"string"}
	},
	"additionalProperties":false
}`
