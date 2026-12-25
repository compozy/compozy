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

func (p *MCPProvider) discoverSource(
	ctx context.Context,
	source SourceRef,
	timeout time.Duration,
) ([]MCPToolDescriptor, error) {
	if timeout <= 0 {
		return p.exec.ListTools(ctx, source)
	}
	discoveryCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if BackgroundMCPDiscovery(ctx) {
		discoveryCtx = context.WithValue(discoveryCtx, mcpDiscoveryResponseBudgetKey{}, timeout/2)
	}
	return p.exec.ListTools(discoveryCtx, source)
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
	raw                      []MCPToolDescriptor
	descriptors              []Descriptor
	descriptorCorpus         *redact.BinaryCorpus
	availabilitySources      []SourceRef
	allValid                 bool
	hasAgentReadOnlyOverride bool

	mu sync.Mutex
	// A request can temporarily register credentials, then restore the previous material.
	safeViews                [2]mcpSafeDescriptors
	safeEffectiveRevision    [sha256.Size]byte
	safeEffectiveValid       bool
	safeEffectiveDescriptors []Descriptor
}

type mcpSafeDescriptors struct {
	revision    [sha256.Size]byte
	descriptors []Descriptor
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

func (s *mcpDiscoverySnapshot) currentDescriptors() []Descriptor {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.descriptorsAt(redact.RegisteredSecretSnapshot())
}

func (s *mcpDiscoverySnapshot) descriptorsAt(snapshot *redact.SecretSnapshot) []Descriptor {
	revision := snapshot.MaterialFingerprint()
	if cached := s.cachedSafeViewAt(revision); cached != nil {
		return cached
	}
	if s.descriptorCorpus == nil && len(s.descriptors) > 0 {
		s.descriptorCorpus = buildMCPDescriptorCorpus(s.descriptors)
	}
	effRev, effOK := snapshot.EffectiveCorpusRevision(s.descriptorCorpus)
	if effOK {
		if matched := s.reuseEffectiveDescriptors(revision, effRev); matched != nil {
			return matched
		}
	}
	safe := s.rebuildSafeDescriptors(snapshot)
	if revision != redact.RegisteredSecretSnapshot().MaterialFingerprint() {
		return filterDescriptorsAgainstCurrentSecrets(safe)
	}
	s.safeViews[1], s.safeViews[0] = s.safeViews[0], mcpSafeDescriptors{revision, safe}
	if effOK {
		s.safeEffectiveRevision = effRev
		s.safeEffectiveValid = true
		s.safeEffectiveDescriptors = safe
	}
	return safe
}

func (s *mcpDiscoverySnapshot) cachedSafeViewAt(revision [sha256.Size]byte) []Descriptor {
	if revision != redact.RegisteredSecretSnapshot().MaterialFingerprint() {
		return nil
	}
	for i, view := range s.safeViews {
		if view.descriptors != nil && view.revision == revision {
			s.safeViews[0], s.safeViews[i] = view, s.safeViews[0]
			return view.descriptors
		}
	}
	return nil
}

func (s *mcpDiscoverySnapshot) reuseEffectiveDescriptors(
	revision [sha256.Size]byte,
	effRev [sha256.Size]byte,
) []Descriptor {
	currentRev := redact.RegisteredSecretSnapshot().MaterialFingerprint()
	if effRev == [sha256.Size]byte{} {
		if revision == currentRev {
			s.safeViews[1], s.safeViews[0] = s.safeViews[0], mcpSafeDescriptors{revision, s.descriptors}
			return s.descriptors
		}
		var safe bool
		redact.WithCurrentSecretSnapshot(func(current *redact.SecretSnapshot) {
			safe = !current.MayAffectCorpus(s.descriptorCorpus)
		})
		if safe {
			return s.descriptors
		}
		return nil
	}
	if !s.safeEffectiveValid || effRev != s.safeEffectiveRevision || s.safeEffectiveDescriptors == nil {
		return nil
	}
	if revision == currentRev {
		s.safeViews[1], s.safeViews[0] = s.safeViews[0], mcpSafeDescriptors{revision, s.safeEffectiveDescriptors}
		return s.safeEffectiveDescriptors
	}
	var stillSafe bool
	redact.WithCurrentSecretSnapshot(func(current *redact.SecretSnapshot) {
		curEff, curOK := current.EffectiveCorpusRevision(s.descriptorCorpus)
		stillSafe = curOK && curEff == effRev
	})
	if stillSafe {
		return s.safeEffectiveDescriptors
	}
	return nil
}

func (s *mcpDiscoverySnapshot) rebuildSafeDescriptors(snapshot *redact.SecretSnapshot) []Descriptor {
	safe := make([]Descriptor, 0, len(s.descriptors))
	for i, descriptor := range s.descriptors {
		if safeMCPDescriptor(snapshot, descriptor) {
			safe = append(safe, descriptor)
			continue
		}
		redacted, err := RedactMCPToolDescriptor(s.raw[i], snapshot)
		if err != nil {
			continue
		}
		descriptor, err = mcpRegistryDescriptor(s.source, redacted)
		if err == nil && safeMCPDescriptor(snapshot, descriptor) {
			safe = append(safe, descriptor)
		}
	}
	return safe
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

func buildMCPDescriptorCorpus(descriptors []Descriptor) *redact.BinaryCorpus {
	var builder redact.BinaryCorpusBuilder
	for _, key := range &descriptorJSONKeys {
		builder.AddString(key)
	}
	for i := range descriptors {
		d := &descriptors[i]
		if d.ToolExecutionMetadata != nil {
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
		if p := d.ToolPresentation; p != nil {
			builder.AddString(p.DisplayTitle)
			builder.AddString(p.FriendlyVerb)
			builder.AddString(p.Preview)
		}
		builder.AddString(d.Description)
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
		if err := builder.AddJSON(d.InputSchema); err != nil {
			return nil
		}
		if err := builder.AddJSON(d.OutputSchema); err != nil {
			return nil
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
	unsafe, err := snapshot.NeedsBinaryJSONRedaction(raw)
	return err == nil && !unsafe
}

func (p *MCPProvider) normalizeDiscoveryMode(
	source SourceRef, discovered []MCPToolDescriptor, cloneResult bool,
) ([]Descriptor, error) {
	if value, ok := p.discovered.Load(source); ok {
		if cached, ok := value.(*mcpDiscoverySnapshot); ok {
			// Exact equality reuses schema digests without dropping internal read-authority metadata.
			if mcpToolDescriptorsEqual(cached.raw, discovered) {
				current := cached.currentDescriptors()
				if cloneResult {
					return cloneDescriptors(current), nil
				}
				return current, nil
			}
		}
	}
	descriptors := make([]Descriptor, 0, len(discovered))
	raw := make([]MCPToolDescriptor, len(discovered))
	var availabilitySources []SourceRef
	seen := make(map[SourceRef]struct{})
	allValid := true
	hasAgentOverride := false
	for i := range discovered {
		descriptor, err := mcpRegistryDescriptor(source, discovered[i])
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
		raw[i] = discovered[i]
		raw[i].InputSchema = cloneRawMessage(raw[i].InputSchema)
		raw[i].OutputSchema = cloneRawMessage(raw[i].OutputSchema)
	}
	content, err := FingerprintMCPToolDescriptors(discovered)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(availabilitySources, func(a, b SourceRef) int {
		return strings.Compare(sourceKey(a), sourceKey(b))
	})
	snapshot := &mcpDiscoverySnapshot{
		source:                   source,
		content:                  content,
		raw:                      raw,
		descriptors:              descriptors,
		descriptorCorpus:         buildMCPDescriptorCorpus(descriptors),
		availabilitySources:      availabilitySources,
		allValid:                 allValid,
		hasAgentReadOnlyOverride: hasAgentOverride,
	}
	p.discovered.Store(source, snapshot)
	current := snapshot.currentDescriptors()
	if cloneResult {
		return cloneDescriptors(current), nil
	}
	return current, nil
}

func mcpToolDescriptorsEqual(a, b []MCPToolDescriptor) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := &a[i], &b[i]
		if x.ID != y.ID ||
			x.RawName != y.RawName ||
			x.Title != y.Title ||
			x.FriendlyVerb != y.FriendlyVerb ||
			x.Preview != y.Preview ||
			x.Description != y.Description ||
			x.Source != y.Source ||
			x.ReadOnly != y.ReadOnly ||
			x.Destructive != y.Destructive ||
			x.ReadOnlyOverride != y.ReadOnlyOverride ||
			x.ReadOnlyOverrideOrigin != y.ReadOnlyOverrideOrigin ||
			!rawBytesEqual(x.InputSchema, y.InputSchema) ||
			!rawBytesEqual(x.OutputSchema, y.OutputSchema) {
			return false
		}
	}
	return true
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
