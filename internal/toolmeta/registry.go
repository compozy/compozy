package toolmeta

import (
	"slices"
	"strings"
)

// HostedServerName is the MCP server name Compozy injects into every ACP
// session for its hosted native tools.
const HostedServerName = "compozy-hosted-tools"

// HostedBindNonceFlag marks the daemon-minted launch of the hosted MCP server;
// a configured server that only reuses the name never carries it.
const HostedBindNonceFlag = "--bind-nonce"

// HostedToolListThresholdFlag carries the daemon-selected listing budget to the private proxy command.
const HostedToolListThresholdFlag = "--tool-list-threshold"

// HostedDeferBuiltinsFlag instructs the private proxy to expose only the curated core
// builtin tools eagerly and defer remaining compozy__* tools behind compozy__tool_search.
const HostedDeferBuiltinsFlag = "--defer-builtins"

// NativeEntry returns curated progress metadata for Compozy's native tool namespace.
func NativeEntry(toolID string) (Entry, bool) {
	entry, ok := nativeEntries[NormalizeHostedToolName(toolID)]
	return entry, ok
}

// NormalizeHostedToolName removes provider wrappers for the Compozy hosted MCP server.
func NormalizeHostedToolName(name string) string {
	name = strings.TrimSpace(name)
	for _, prefix := range []string{"Run mcp_" + HostedServerName + "_", "mcp_" + HostedServerName + "_"} {
		if trimmed, ok := strings.CutPrefix(name, prefix); ok && strings.HasPrefix(trimmed, "compozy__") {
			return strings.TrimSuffix(trimmed, "?")
		}
	}
	prefixes := []string{"mcp__" + HostedServerName + "__", "mcp." + HostedServerName + ".", HostedServerName + "."}
	for _, prefix := range prefixes {
		if trimmed, ok := strings.CutPrefix(name, prefix); ok {
			return trimmed
		}
	}
	return name
}

// NativeToolIDs lists every native tool ID in sorted order.
func NativeToolIDs() []string {
	ids := make([]string, 0, len(nativeEntries))
	for id := range nativeEntries {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}
