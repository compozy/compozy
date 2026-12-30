package tools

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/tools/toolcatalog"
)

// DeferInitialDiscovery keeps vendor MCP startup out of the hosted session handshake.
func (*MCPProvider) DeferInitialDiscovery() bool {
	return true
}

// WithMCPDiscoveryBudget bounds one catalog discovery pass without shortening tool calls.
// Sources share the remaining budget, so a slow peer cannot consume later peers' time.
func WithMCPDiscoveryBudget(budget time.Duration) MCPProviderOption {
	return func(provider *MCPProvider) {
		if budget > 0 {
			provider.discoveryBudget = budget
		}
	}
}

func (p *MCPProvider) discoverCatalog(
	ctx context.Context, source SourceRef, timeout time.Duration,
) (MCPToolListing, error) {
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
		if BackgroundMCPDiscovery(ctx) {
			ctx = context.WithValue(ctx, mcpDiscoveryResponseBudgetKey{}, timeout/2)
		}
	}
	if exec, ok := p.exec.(interface {
		ListCatalogTools(context.Context, SourceRef) ([]MCPToolDescriptor, *toolcatalog.Catalog, error)
	}); ok {
		descriptors, catalog, err := exec.ListCatalogTools(ctx, source)
		return MCPToolListing{Descriptors: descriptors, Catalog: catalog}, err
	}
	descriptors, err := p.exec.ListTools(ctx, source)
	return MCPToolListing{Descriptors: descriptors}, err
}

type mcpDiscoveryResponseBudgetKey struct{}
type mcpOwnedDiscoveryKey struct{}

// BackgroundMCPDiscovery reports whether the daemon's hosted catalog worker owns the read.
func BackgroundMCPDiscovery(ctx context.Context) bool {
	return ctx.Value(mcpOwnedDiscoveryKey{}) != nil
}

// MCPCatalogPollDeferred reports that a shared upstream attempt is still within its refresh interval.
// A deferred read can reproduce the last diagnostic, but provides no new evidence of failure.
type MCPCatalogPollDeferred struct{ Reason ReasonCode }

func (*MCPCatalogPollDeferred) Error() string { return "mcp: catalog refresh interval has not elapsed" }

// MCPDiscoveryResponseBudget reserves server response time inside the daemon's discovery budget.
func MCPDiscoveryResponseBudget(ctx context.Context) time.Duration {
	if budget, ok := ctx.Value(mcpDiscoveryResponseBudgetKey{}).(time.Duration); ok {
		return budget
	}
	return 0
}

func (p *MCPProvider) cachedSourceDescriptors(source SourceRef) []Descriptor {
	return cloneDescriptors(p.cachedSourceDescriptorsBorrowed(source))
}

func (p *MCPProvider) cachedSourceDescriptorsBorrowed(source SourceRef) []Descriptor {
	value, ok := p.discovered.Load(source)
	if !ok {
		return nil
	}
	snapshot, ok := value.(*mcpDiscoverySnapshot)
	if !ok {
		panic("invariant: discovered MCP source has an unexpected type")
	}
	return snapshot.currentDescriptors()
}

type mcpDiscoverySnapshot struct {
	source                   SourceRef
	content                  [sha256.Size]byte
	catalog                  *toolcatalog.Catalog
	descriptors              []Descriptor
	bindingCorpus            *redact.BinaryCorpus
	masked                   map[int]toolcatalog.Tool
	availabilitySources      []SourceRef
	allValid                 bool
	hasAgentReadOnlyOverride bool
	viewMu                   sync.Mutex
	views                    [2]*mcpDescriptorView
	registration             *mcpSecretRegistration
}

var descriptorJSONKeys = [...]string{
	"id", "backend", "kind", "extension_id", "handler", "mcp_server", "mcp_tool", "native_name",
	"requires_capabilities", "display_title", "friendly_verb", "preview", "description",
	"input_schema", "output_schema", "input_schema_digest", "output_schema_digest",
	"source", "owner", "raw_server_name", "raw_tool_name", "resource_id", "resource_version",
	"workspace_id", callScopeFieldProfileID, "scope", "visibility", "risk", "read_only", "destructive",
	"open_world", "requires_interaction", "concurrency_safe", "toolsets", "tags", "search_hints",
	"access", "check_in_writable",
}

func filterDescriptorsAgainstCurrentSecrets(safe []Descriptor) []Descriptor {
	// Preserve descriptors proven safe against the current material without caching this mixed view.
	encoded := make([][]byte, len(safe))
	for i := range safe {
		if raw, err := json.Marshal(safe[i]); err == nil {
			encoded[i] = raw
		}
	}
	keep := make([]bool, len(safe))
	redact.WithCurrentSecretSnapshot(func(current *redact.SecretSnapshot) {
		for i, raw := range encoded {
			keep[i] = raw != nil && safeMCPMetadata(current, raw)
		}
	})
	kept := 0
	for i, ok := range keep {
		if ok {
			safe[kept] = safe[i]
			kept++
		}
	}
	clear(safe[kept:])
	return safe[:kept]
}

// buildMCPBindingCorpus indexes the published text that the shared catalog does not index. A mask makes
// the shared raw text an unusable witness for all tools, so a masked catalog indexes each of them here.
func buildMCPBindingCorpus(descriptors []Descriptor, masked map[int]toolcatalog.Tool) *redact.BinaryCorpus {
	builder := redact.NewMCPMetadataCorpusBuilder()
	for _, key := range &descriptorJSONKeys {
		builder.AddString(key)
	}
	for i := range descriptors {
		d := &descriptors[i]
		if d.ToolExecutionMetadata != nil || len(masked) > 0 {
			raw, err := json.Marshal(d)
			if err != nil || builder.AddJSON(raw) != nil {
				return nil
			}
			continue
		}
		builder.AddString(string(d.ID))
		builder.AddString(string(d.Backend.Kind))
		builder.AddString(d.Backend.ExtensionID)
		builder.AddString(d.Backend.Handler)
		builder.AddString(d.Backend.MCPServer)
		builder.AddString(d.Backend.MCPTool)
		builder.AddString(d.Backend.NativeName)
		for _, capName := range d.Backend.RequiresCapabilities {
			builder.AddString(capName)
		}
		builder.AddString(d.InputSchemaDigest)
		builder.AddString(d.OutputSchemaDigest)
		builder.AddString(string(d.Source.Kind))
		builder.AddString(d.Source.Owner)
		builder.AddString(d.Source.RawServerName)
		builder.AddString(d.Source.RawToolName)
		builder.AddString(d.Source.ResourceID)
		builder.AddString(d.Source.ResourceVersion)
		builder.AddString(d.Source.WorkspaceID)
		builder.AddString(d.Source.ProfileID)
		builder.AddString(d.Source.Scope)
		builder.AddString(string(d.Visibility))
		builder.AddString(string(d.Risk))
		builder.AddString(string(AccessOf(*d)))
		for _, ts := range d.Toolsets {
			builder.AddString(string(ts))
		}
		for _, tag := range d.Tags {
			builder.AddString(tag)
		}
		for _, hint := range d.SearchHints {
			builder.AddString(hint)
		}
	}
	return builder.Build()
}

func safeMCPDescriptor(snapshot *redact.SecretSnapshot, descriptor Descriptor) bool {
	raw, err := json.Marshal(descriptor)
	if err != nil {
		return false
	}
	return safeMCPMetadata(snapshot, raw)
}

func safeMCPMetadata(snapshot *redact.SecretSnapshot, raw []byte) bool {
	rule, err := snapshot.MCPMetadataRule(raw)
	return err == nil && rule == ""
}

func (p *MCPProvider) normalizeDiscoveryMode(
	source SourceRef, discovered []MCPToolDescriptor, cloneResult bool,
) ([]Descriptor, error) {
	return p.normalizeDiscoveredCatalog(source, MCPToolListing{Descriptors: discovered}, cloneResult)
}

func (p *MCPProvider) normalizeDiscoveredCatalog(
	source SourceRef, input MCPToolListing, cloneResult bool,
) ([]Descriptor, error) {
	discovered := input.Descriptors
	content, err := FingerprintMCPToolDescriptors(discovered)
	if err != nil {
		return nil, err
	}
	catalog := input.Catalog
	if catalog == nil {
		catalog, err = InternMCPCatalog(toolcatalog.Digest{}, discovered)
		if err != nil {
			return nil, err
		}
	}
	if value, ok := p.discovered.Load(source); ok {
		if cached, ok := value.(*mcpDiscoverySnapshot); ok && cached.catalog == catalog && cached.content == content {
			return cached.readDescriptors(cloneResult), nil
		}
	}
	descriptors := make([]Descriptor, 0, len(discovered))
	if len(catalog.Tools()) != len(discovered) {
		return nil, NewValidationError("mcp_tools", ReasonSecretMetadata, "MCP tool identity changed during discovery")
	}
	var masked map[int]toolcatalog.Tool
	var availabilitySources []SourceRef
	seen := make(map[SourceRef]struct{})
	allValid := true
	hasAgentOverride := false
	for i := range discovered {
		tool := &catalog.Tools()[i]
		if tool.RawName != discovered[i].RawName || tool.ID != string(discovered[i].ID) {
			return nil, NewValidationError(
				"mcp_tools",
				ReasonConflictedID,
				"MCP tool identity changed during discovery",
			)
		}
		descriptor, err := mcpRegistryDescriptor(source, bindDiscoveredTool(tool, &discovered[i], &masked))
		if err != nil {
			return nil, wrapField(err, fmt.Sprintf("mcp_tools[%d]", i))
		}
		if allValid && descriptor.Validate() != nil {
			allValid = false
		}
		if descriptor.mcpReadOnlyOverride && !descriptor.mcpReadOnlyOperatorOverride && !descriptor.Destructive {
			hasAgentOverride = true
		}
		descriptors = append(descriptors, descriptor)
		healthSource := descriptor.Source
		healthSource.RawToolName = ""
		if _, found := seen[healthSource]; !found {
			seen[healthSource] = struct{}{}
			availabilitySources = append(availabilitySources, healthSource)
		}
	}
	slices.SortFunc(availabilitySources, func(a, b SourceRef) int {
		return strings.Compare(sourceKey(a), sourceKey(b))
	})
	snapshot := &mcpDiscoverySnapshot{
		source:                   source,
		content:                  content,
		catalog:                  catalog,
		descriptors:              descriptors,
		bindingCorpus:            buildMCPBindingCorpus(descriptors, masked),
		masked:                   masked,
		availabilitySources:      availabilitySources,
		allValid:                 allValid,
		hasAgentReadOnlyOverride: hasAgentOverride,
	}
	p.discovered.Store(source, snapshot)
	return snapshot.readDescriptors(cloneResult), nil
}

func (s *mcpDiscoverySnapshot) readDescriptors(cloneResult bool) []Descriptor {
	current := s.currentDescriptors()
	if cloneResult {
		return cloneDescriptors(current)
	}
	return current
}

// FingerprintMCPToolDescriptors identifies the contents of one normalized listing.
func FingerprintMCPToolDescriptors(descriptors []MCPToolDescriptor) ([sha256.Size]byte, error) {
	canonical := make([]json.RawMessage, 0, len(descriptors))
	for index := range descriptors {
		// Providers may leave ID empty and let the registry derive it from the upstream name.
		descriptor := &descriptors[index]
		encoded, err := json.Marshal(struct {
			*MCPToolDescriptor
			ID string `json:"id"`
		}{descriptor, string(descriptor.ID)})
		if err != nil {
			return [sha256.Size]byte{}, fmt.Errorf("mcp: encode tool projection descriptor: %w", err)
		}
		canonical = append(canonical, encoded)
	}
	slices.SortFunc(canonical, func(left, right json.RawMessage) int {
		return bytes.Compare(left, right)
	})
	hasher := sha256.New()
	_, _ = hasher.Write([]byte{'['})
	comma := []byte{','}
	for i, item := range canonical {
		if i > 0 {
			_, _ = hasher.Write(comma)
		}
		_, _ = hasher.Write(item)
	}
	_, _ = hasher.Write([]byte{']'})
	var sum [sha256.Size]byte
	hasher.Sum(sum[:0])
	return sum, nil
}

func cloneDescriptors(descriptors []Descriptor) []Descriptor {
	result := make([]Descriptor, len(descriptors))
	for i := range descriptors {
		result[i] = cloneDescriptor(descriptors[i])
	}
	return result
}

func (p *MCPProvider) forgetDiscovered(retire func(SourceRef) bool) {
	p.discoveryMu.Lock()
	defer p.discoveryMu.Unlock()
	for source := range p.discoveryGenerations {
		if retire(source) {
			delete(p.discoveryGenerations, source)
			p.savedCatalogs.Delete(source)
			p.discovered.Delete(source)
			p.discoveryFailures.Delete(source)
		}
	}
}

func (p *MCPProvider) retainDiscoveredSources(sources []SourceRef) {
	active := make(map[SourceRef]bool, len(sources))
	for _, source := range sources {
		active[source] = true
	}
	// Prune against the full source inventory: a workspace override must not evict
	// a global source's last discovery used by another workspace.
	p.forgetDiscovered(func(source SourceRef) bool {
		return !active[MCPDeclarationSource(source)]
	})
}

// MCPDeclarationSource removes the caller's profile from inherited declaration identities.
func MCPDeclarationSource(source SourceRef) SourceRef {
	switch source.Scope {
	case "", mcpSourceScopeUser, mcpSourceScopeWorkspace:
		source.ProfileID = ""
	}
	return source
}
