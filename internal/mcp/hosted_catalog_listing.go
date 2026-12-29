package mcp

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/tools"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	hostedToolLimit     = 2048
	hostedBuiltinSource = "compozy"
)

var hostedCoreBuiltinTools = map[tools.ToolID]struct{}{
	tools.ToolIDToolSearch:           {},
	tools.ToolIDToolInfo:             {},
	"compozy__tool_artifact_read":    {},
	"compozy__subagent_capabilities": {},
	"compozy__subagent_delegate":     {},
	"compozy__subagent_status":       {},
	"compozy__subagent_cancel":       {},
	"compozy__skill_list":            {},
	"compozy__skill_view":            {},
	"compozy__monitor_create":        {},
	"compozy__monitor_list":          {},
	"compozy__monitor_cancel":        {},
	"compozy__terminal_exec":         {},
	"compozy__terminal_list":         {},
	"compozy__terminal_read":         {},
	"compozy__session_status":        {},
	"compozy__session_list":          {},
	"compozy__session_create":        {},
	"compozy__session_prompt":        {},
	"compozy__session_history":       {},
	"compozy__clarify":               {},
	"compozy__notify":                {},
	"compozy__worktree_create":       {},
	"compozy__worktree_list":         {},
}

func isHostedCoreBuiltinTool(id tools.ToolID) bool {
	_, ok := hostedCoreBuiltinTools[id]
	return ok
}

// CatalogRouterListed uses the same session projection as the proxy.
func CatalogRouterListed(views []tools.ToolView) bool {
	router, other := false, false
	for i := range views {
		id := views[i].Descriptor.ID
		if id == tools.ToolIDToolCall {
			router = true
		} else if !isHostedCoreBuiltinTool(id) {
			other = true
		}
		if router && other {
			return true
		}
	}
	return false
}

func hostedPriority(name string) int {
	switch tools.ToolID(name) {
	case tools.ToolIDToolList:
		return 0
	case tools.ToolIDToolSearch:
		return 1
	case tools.ToolIDToolInfo:
		return 2
	case tools.ToolIDToolCall:
		return 3
	case tools.ToolIDTerminalExec:
		return 4
	case tools.ToolIDMonitorCreate:
		return 5
	default:
		return 6
	}
}

func compareHostedNames(a, b string) int {
	return cmp.Or(cmp.Compare(hostedPriority(a), hostedPriority(b)), strings.Compare(a, b))
}

// catalogListing receives only callable session views. A hidden router requires direct registration.
func catalogListing(views []tools.ToolView) ([]tools.ToolView, map[string]int, []tools.ToolView) {
	routed := CatalogRouterListed(views)
	listed := make([]tools.ToolView, 0, min(len(views), hostedToolLimit))
	counts := make(map[string]int)
	for i := range views {
		d := &views[i].Descriptor
		if d.ID == tools.ToolIDToolCall && !routed {
			continue
		}
		if !routed || d.ID == tools.ToolIDToolCall || isHostedCoreBuiltinTool(d.ID) {
			listed = append(listed, views[i])
			continue
		}
		source := hostedBuiltinSource
		if d.Source.Kind == tools.SourceMCP {
			source = cmp.Or(d.Source.RawServerName, d.Source.Owner)
		}
		counts[source]++
	}
	var overflow []tools.ToolView
	if len(listed) > hostedToolLimit {
		slices.SortFunc(listed, func(a, b tools.ToolView) int {
			return compareHostedNames(a.Descriptor.ID.String(), b.Descriptor.ID.String())
		})
		overflow = listed[hostedToolLimit:]
		listed = listed[:hostedToolLimit:hostedToolLimit]
	}
	return listed, counts, overflow
}

func hostedDirectLimitNotice(listed []tools.ToolView) string {
	return fmt.Sprintf(
		"The server reached its limit of %d tools. The last listed ID is %s. "+
			"Check tools/list for required tools before use and after each update.",
		len(listed), listed[len(listed)-1].Descriptor.ID,
	)
}

// Explain a direct miss only if the refreshed session projection still permits the tool.
func catalogMiss(name string, overflow []tools.ToolView) *tools.ToolError {
	for i := range overflow {
		id := overflow[i].Descriptor.ID
		if id.String() == name {
			return tools.NewToolError(
				tools.ErrorCodeNotFound,
				id,
				"The server's tool limit excludes this tool. Ask the operator to narrow the tool list.",
				tools.ErrToolNotFound,
				tools.ReasonToolUnknown,
			)
		}
	}
	return tools.NewToolError(
		tools.ErrorCodeNotFound,
		"",
		"Tool not found.",
		tools.ErrToolNotFound,
		tools.ReasonToolUnknown,
	)
}

func hostedServerOptions(catalog bool, views []tools.ToolView) *sdkmcp.ServerOptions {
	opts := &sdkmcp.ServerOptions{
		Capabilities: &sdkmcp.ServerCapabilities{Tools: &sdkmcp.ToolCapabilities{ListChanged: true}},
	}
	if catalog {
		opts.PageSize = hostedToolLimit
		listed, counts, overflow := catalogListing(views)
		opts.Instructions = catalogInstructions(counts)
		if len(overflow) > 0 {
			opts.Instructions = hostedDirectLimitNotice(listed)
		}
	}
	return opts
}

func catalogInstructions(counts map[string]int) string {
	if len(counts) == 0 {
		return ""
	}
	return catalogSourceDirectory(counts) +
		"\nTo use one: call compozy__tool_search, read the input schema with compozy__tool_info, " +
		"then call compozy__tool_call with tool_id and arguments."
}

func catalogSourceDirectory(counts map[string]int) string {
	names := slices.SortedFunc(maps.Keys(counts), func(a, b string) int {
		return cmp.Or(cmp.Compare(counts[b], counts[a]), strings.Compare(a, b))
	})
	// Writes to strings.Builder never fail.
	var directory strings.Builder
	directory.WriteString("CompozyOS lists core tools only. Other tools exist in these sources:")
	for _, name := range names[:min(len(names), hostedDirectoryMaxServers)] {
		label := diagnostics.RedactAndBound(strings.Join(strings.Fields(name), " "), hostedDirectoryMaxNameBytes)
		more := ""
		if name == hostedBuiltinSource {
			more = " more"
		}
		fmt.Fprintf(&directory, "\n- %s: %d%s tool%s", label, counts[name], more, pluralSuffix(counts[name]))
	}
	if more := len(names) - hostedDirectoryMaxServers; more > 0 {
		fmt.Fprintf(&directory, "\n... %d more source%s", more, pluralSuffix(more))
	}
	return directory.String()
}

func pluralSuffix(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// The SDK sorts by name before pagination. Read the bounded registration in one page,
// then apply the hosted order before cutting the wire pages.
func pageCatalog(req sdkmcp.Request, result sdkmcp.Result, catalog tools.AdvertisedCatalog) error {
	list, ok := result.(*sdkmcp.ListToolsResult)
	if !ok || list == nil {
		return fmt.Errorf("mcp: invalid list result %T", result)
	}
	request, ok := req.(*sdkmcp.ListToolsRequest)
	if !ok || request == nil {
		return fmt.Errorf("mcp: invalid list request %T", req)
	}
	start := 0
	if request.Params != nil && request.Params.Cursor != "" {
		for offset := sdkmcp.DefaultPageSize; offset < hostedToolLimit; offset += sdkmcp.DefaultPageSize {
			if request.Params.Cursor == catalogCursor(catalog, offset) {
				start = offset
			}
		}
		if start == 0 || start >= len(list.Tools) {
			return errors.New("invalid tool list cursor")
		}
	}
	slices.SortFunc(list.Tools, func(a, b *sdkmcp.Tool) int { return compareHostedNames(a.Name, b.Name) })
	end := min(start+sdkmcp.DefaultPageSize, len(list.Tools))
	if end < len(list.Tools) {
		list.NextCursor = catalogCursor(catalog, end)
	}
	list.Tools = list.Tools[start:end]
	return nil
}

func catalogCursor(catalog tools.AdvertisedCatalog, offset int) string {
	return fmt.Sprintf("%s.%s.%d", catalog.Digest, catalog.NativeDigest, offset)
}

func hostedToolMeta(descriptor tools.Descriptor) sdkmcp.Meta {
	fields := map[string]any{
		"anthropic/searchHint": hostedSearchHint(descriptor),
	}
	if descriptor.Payment {
		fields[paymentMetadataKey] = true
	}
	if descriptor.ToolExecutionMetadata != nil && len(descriptor.Editable) > 0 {
		fields[editableMetadataKey] = slices.Clone(descriptor.Editable)
	}
	if descriptor.ToolExecutionMetadata != nil && descriptor.IdempotencyKey != "" {
		fields[idempotencyMetadataKey] = descriptor.IdempotencyKey
	}
	switch descriptor.ID {
	// The wait path stays loaded so a monitor is never costlier than a shell loop.
	case tools.ToolIDToolList, tools.ToolIDToolSearch, tools.ToolIDToolInfo,
		tools.ToolIDTerminalExec, tools.ToolIDMonitorCreate:
		fields["anthropic/alwaysLoad"] = true
	}
	return fields
}
