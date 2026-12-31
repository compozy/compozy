package mcp

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/redact"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/tools/toolcatalog"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const maxMCPToolListPages = 1_000
const maxDiscoveryDiagnosticExamples = 3

// ToolDiscovery is a successful listing, including any nonfatal discovery diagnostic.
type ToolDiscovery struct {
	Descriptors     []toolspkg.MCPToolDescriptor
	ToolCount       int
	ProtocolVersion string
	Diagnostic      string
	content         [sha256.Size]byte
	catalog         *toolcatalog.Catalog
	serverName      string
}

// ListCatalogTools gives the registry the same immutable listing that the executor retains.
func (e *CallExecutor) ListCatalogTools(
	ctx context.Context, source toolspkg.SourceRef,
) ([]toolspkg.MCPToolDescriptor, *toolcatalog.Catalog, error) {
	discovery, err := e.DiscoverTools(ctx, source)
	return discovery.Descriptors, discovery.catalog, err
}

// Listing preserves the catalog when the settings check publishes this discovery to the registry.
func (d ToolDiscovery) Listing() toolspkg.MCPToolListing {
	return toolspkg.MCPToolListing{Descriptors: d.Descriptors, Catalog: d.catalog}
}

func (d ToolDiscovery) clone() ToolDiscovery {
	d.Descriptors = cloneMCPToolDescriptors(d.Descriptors)
	return d
}

func (e *CallExecutor) descriptorsFromTools(
	source toolspkg.SourceRef,
	resolved *ResolvedServer,
	protocolVersion string,
	tools []*mcpsdk.Tool,
	snapshot *redact.SecretSnapshot,
) (ToolDiscovery, error) {
	result, _, _, err := e.descriptorsFromToolsTracked(source, resolved, protocolVersion, tools, snapshot)
	return result, err
}

func (e *CallExecutor) descriptorsFromToolsTracked(
	source toolspkg.SourceRef,
	resolved *ResolvedServer,
	protocolVersion string,
	tools []*mcpsdk.Tool,
	snapshot *redact.SecretSnapshot,
) (ToolDiscovery, []toolspkg.MCPToolDescriptor, bool, error) {
	server := resolved.Server
	descriptors := make([]toolspkg.MCPToolDescriptor, 0, len(tools))
	var preRedaction []toolspkg.MCPToolDescriptor
	anyRedacted := false
	counts := make(map[toolspkg.ToolID]int, len(tools))
	var skipped int
	var examples []string
	for index, tool := range tools {
		if tool == nil {
			return ToolDiscovery{}, nil, false, toolspkg.NewValidationError(
				"tools", toolspkg.ReasonSchemaInvalid, "mcp server returned an empty tool descriptor",
			)
		}
		var descriptor, rawDescriptor toolspkg.MCPToolDescriptor
		var redacted bool
		err := validateMCPTransportToolName(server, protocolVersion, tool.Name)
		if err == nil {
			descriptor, rawDescriptor, redacted, err = e.descriptorFromToolTracked(source, server, *tool, snapshot)
		}
		if err != nil {
			masked := snapshot.MCPMetadataString(tool.Name)
			name := mcpDiagnosticToolName(masked)
			detail, skip := mcpToolSkipDetail(err, len(tools), tool.Name, masked, snapshot)
			if !skip {
				return ToolDiscovery{}, nil, false, fmt.Errorf(
					"mcp: normalize tool %s: %w", name, err,
				)
			}
			skipped++
			if len(examples) < maxDiscoveryDiagnosticExamples {
				examples = append(examples, fmt.Sprintf(
					"Entry %d (%s): %s", index+1, name, detail,
				))
			}
			continue
		}
		if descriptor.ReadOnlyOverride &&
			resolved.overrideOrigin() == toolspkg.MCPReadOnlyOverrideOperatorConfig {
			descriptor.ReadOnlyOverrideOrigin = resolved.overrideOrigin()
			rawDescriptor.ReadOnlyOverrideOrigin = resolved.overrideOrigin()
		}
		if redacted && !anyRedacted {
			anyRedacted = true
			preRedaction = make([]toolspkg.MCPToolDescriptor, len(descriptors), len(tools))
			copy(preRedaction, descriptors)
		}
		if anyRedacted {
			preRedaction = append(preRedaction, rawDescriptor)
		}
		descriptors = append(descriptors, descriptor)
		counts[descriptor.ID]++
	}
	toolCount, skipped, examples := finalizeMCPToolDiscoveryCounts(descriptors, counts, skipped, examples)
	warnUnknownMCPReadOnlyOverrides(server, tools)
	result := ToolDiscovery{Descriptors: descriptors, ToolCount: toolCount, ProtocolVersion: protocolVersion}
	if skipped > 0 {
		result.Diagnostic = redactMCPDiagnosticString(fmt.Sprintf(
			"Skipped %d MCP tool entries. %s.", skipped, strings.Join(examples, ". "),
		))
	}
	return result, preRedaction, anyRedacted, nil
}

// Keep provider matches local to one tool in mixed lists. Strict identity and schema errors
// still reject the listing when a registered secret or a shared binding is involved.
func mcpToolSkipDetail(
	err error, count int, name, masked string, snapshot *redact.SecretSnapshot,
) (string, bool) {
	if count > 1 && errors.Is(err, redact.ErrMCPProviderSchemaKey) {
		return redact.ErrMCPProviderSchemaKey.Error(), true
	}
	validation, ok := errors.AsType[*toolspkg.ValidationError](err)
	if !ok {
		return "", false
	}
	refusedName := count > 1 && validation.Reason == toolspkg.ReasonSecretMetadata &&
		masked != name && snapshot.ExactBinaryString(name) == name
	return validation.Detail, refusedName || validation.Field == "mcp.tool" ||
		validation.Reason == toolspkg.ReasonIDTooLong
}

func finalizeMCPToolDiscoveryCounts(
	descriptors []toolspkg.MCPToolDescriptor,
	counts map[toolspkg.ToolID]int,
	skipped int,
	examples []string,
) (int, int, []string) {
	toolCount := 0
	// The registry needs ambiguous entries to quarantine their IDs across all visible sources.
	for _, descriptor := range descriptors {
		if counts[descriptor.ID] == 1 {
			toolCount++
			continue
		}
		skipped++
		if len(examples) < maxDiscoveryDiagnosticExamples {
			examples = append(examples, fmt.Sprintf(
				"Tool %s shares canonical ID %q with another entry",
				mcpDiagnosticToolName(descriptor.RawName), descriptor.ID,
			))
		}
	}
	return toolCount, skipped, examples
}

func warnUnknownMCPReadOnlyOverrides(server compozyconfig.MCPServer, tools []*mcpsdk.Tool) {
	for _, name := range server.ReadOnlyTools {
		found := false
		for _, tool := range tools {
			if tool != nil && tool.Name == name {
				found = true
				break
			}
		}
		if !found {
			slog.Warn("mcp_read_only_override_unknown_tool", "server", server.Name, "tool", name)
		}
	}
}

func validateMCPTransportToolName(server compozyconfig.MCPServer, protocolVersion, name string) error {
	if protocolVersion != protocolVersionModern || server.EffectiveTransport() != compozyconfig.MCPServerTransportHTTP {
		return nil
	}
	if name == strings.Trim(name, " \t") && !strings.ContainsFunc(name, invalidMCPNameHeaderRune) {
		return nil
	}
	return toolspkg.NewValidationError(
		"mcp.tool", toolspkg.ReasonIDInvalidFormat, "tool name cannot be sent unchanged in the Mcp-Name header",
	)
}

func invalidMCPNameHeaderRune(r rune) bool {
	return (r < ' ' && r != '\t') || r == 0x7f
}

func mcpDiagnosticToolName(name string) string {
	return fmt.Sprintf("%.128q", redactMCPDiagnosticString(name))
}

type toolListTTLKey struct{}

// executorToolListCache delegates list freshness to the executor so explicit checks always send an RPC.
func executorToolListCache(next mcpsdk.MethodHandler) mcpsdk.MethodHandler {
	return func(ctx context.Context, method string, req mcpsdk.Request) (mcpsdk.Result, error) {
		result, err := next(ctx, method, req)
		if err != nil || method != mcpToolsListMethod {
			return result, err
		}
		list, ok := result.(*mcpsdk.ListToolsResult)
		if !ok || list == nil || list.TTLMs <= 0 {
			return result, nil
		}
		if ttl, ok := ctx.Value(toolListTTLKey{}).(*int); ok && (*ttl == 0 || list.TTLMs < *ttl) {
			*ttl = list.TTLMs
		}
		uncached := *list
		uncached.TTLMs = 0
		return &uncached, nil
	}
}

func listMCPTools(ctx context.Context, client *mcpsdk.ClientSession) ([]*mcpsdk.Tool, int, error) {
	tools := make([]*mcpsdk.Tool, 0)
	cursor := ""
	seen := map[string]struct{}{}
	ttlMs := 0
	ctx = context.WithValue(ctx, toolListTTLKey{}, &ttlMs)
	for range maxMCPToolListPages {
		result, err := client.ListTools(ctx, &mcpsdk.ListToolsParams{Cursor: cursor})
		if err != nil {
			return nil, 0, err
		}
		if result == nil {
			return nil, 0, errors.New("mcp: tools/list returned an empty result")
		}
		compact, err := compactMCPTools(result.Tools)
		if err != nil {
			return nil, 0, err
		}
		tools = append(tools, compact...)
		if ttl := result.GetTTLMs(); ttl > 0 && (ttlMs == 0 || ttl < ttlMs) {
			ttlMs = ttl
		}
		next := strings.TrimSpace(result.NextCursor)
		if next == "" {
			return tools, ttlMs, nil
		}
		if _, duplicate := seen[next]; duplicate {
			return nil, 0, errors.New("mcp: tools/list returned a repeated cursor")
		}
		seen[next] = struct{}{}
		cursor = next
	}
	return nil, 0, errors.New("mcp: tools/list exceeded maximum page count")
}

// compactMCPTools replaces the decoded schemas of a listing with their canonical JSON.
// The listing caches keep every tool, and a decoded schema is a tree of heap objects that
// each garbage collection scans. The SDK session keeps the original tools for its own
// calls, so this function changes only copies.
func compactMCPTools(listed []*mcpsdk.Tool) ([]*mcpsdk.Tool, error) {
	compact := make([]*mcpsdk.Tool, len(listed))
	for i, tool := range listed {
		if tool == nil {
			continue
		}
		copied := *tool
		if tool.InputSchema != nil {
			schema, err := inputSchemaBytes(copied)
			if err != nil {
				return nil, err
			}
			copied.InputSchema = schema
		}
		if tool.OutputSchema != nil {
			schema, err := outputSchemaBytes(copied)
			if err != nil {
				return nil, err
			}
			copied.OutputSchema = schema
		}
		compact[i] = &copied
	}
	return compact, nil
}
