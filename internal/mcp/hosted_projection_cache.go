package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"sync"

	"github.com/compozy/compozy/internal/profiling"
	"github.com/compozy/compozy/internal/redact"

	"github.com/compozy/compozy/internal/tools"
)

const hostedProjectionGenerationRetries = 3

// hostedProjectionCache holds immutable projection snapshots. Entries and flight results are
// shared with every reader, so no path may mutate a response after it enters the cache.
type hostedProjectionCache struct {
	mu          sync.RWMutex
	entries     map[string]hostedProjectionCacheEntry
	flights     map[hostedProjectionFlightKey]*hostedProjectionFlight
	unversioned map[string]hostedUnversionedProjection
}

// hostedProjectionBuilder produces a projection when no authoritative generation can key the cache.
type hostedProjectionBuilder func(context.Context, tools.Registry, *hostedBindRecord) (HostedProjectionResponse, error)

type hostedProjectionCacheEntry struct {
	generation string
	response   HostedProjectionResponse
}

type hostedProjectionFlightKey struct {
	bindID     string
	generation string
}

type hostedProjectionFlight struct {
	done     chan struct{}
	response HostedProjectionResponse
	previous HostedProjectionResponse
	err      error
	retry    bool
}

func newHostedProjectionCache() hostedProjectionCache {
	return hostedProjectionCache{
		entries:     make(map[string]hostedProjectionCacheEntry),
		flights:     make(map[hostedProjectionFlightKey]*hostedProjectionFlight),
		unversioned: make(map[string]hostedUnversionedProjection),
	}
}

// projectionForGeneration coalesces known generations and rebuilds views whenever generation authority is absent.
// The response may be a cached snapshot shared with other readers; callers must not mutate it.
func (s *HostedService) projectionForGeneration(
	ctx context.Context,
	record *hostedBindRecord,
	registry tools.Registry,
	unversioned hostedProjectionBuilder,
) (HostedProjectionResponse, error) {
	if tools.IsHostedCatalogRead(ctx) {
		return catalogProjectionWithRedactionCheck(ctx, registry, record, s.boundedUnversionedProjection)
	}
	if runtime, ok := registry.(*tools.RuntimeRegistry); ok {
		if hostedCtx, cached := runtime.HostedProjectionContext(ctx); cached {
			return catalogProjectionWithRedactionCheck(hostedCtx, registry, record, s.boundedUnversionedProjection)
		}
	}
	if s.projectionGeneration == nil {
		return projectionWithRedactionCheck(ctx, registry, record, unversioned)
	}

	scope := record.scope()
	for range hostedProjectionGenerationRetries {
		// The authoritative MCP provider generation already includes its redaction input.
		generation, known := s.projectionGeneration(ctx, scope)
		if !known {
			return projectionWithRedactionCheck(ctx, registry, record, unversioned)
		}
		key := hostedProjectionFlightKey{bindID: record.bindID, generation: generation}
		if cached, ok := s.projectionCache.load(key); ok {
			return cached, nil
		}

		flight, leader := s.projectionCache.begin(key)
		if !leader {
			response, retry, err := waitHostedProjectionFlight(ctx, flight)
			if retry {
				continue
			}
			return response, err
		}

		response, err := buildHostedProjection(ctx, registry, record)
		if err != nil {
			s.projectionCache.finish(key, HostedProjectionResponse{}, err, false, false)
			return HostedProjectionResponse{}, err
		}
		after, stillKnown := s.projectionGeneration(ctx, scope)
		stable := stillKnown && after == generation
		stored := s.finishProjectionGeneration(key, record, response, stable)
		if stable {
			if stored {
				return response, nil
			}
			return HostedProjectionResponse{}, ErrHostedBindNotFound
		}
	}
	return projectionWithRedactionCheck(ctx, registry, record, buildHostedProjection)
}

// Cached catalogs normally validate once per secret revision; sustained churn checks the final views.
// A new secret that matches no discovered catalog checks the views without a second build.
func catalogProjectionWithRedactionCheck(
	ctx context.Context, registry tools.Registry, record *hostedBindRecord, build hostedProjectionBuilder,
) (HostedProjectionResponse, error) {
	var response HostedProjectionResponse
	for range hostedProjectionGenerationRetries {
		secrets := redact.SecretFingerprint()
		revision := projectionRedactionRevision(registry)
		built, err := build(ctx, registry, record)
		if err != nil || secrets == redact.SecretFingerprint() {
			return built, err
		}
		if revision == projectionRedactionRevision(registry) {
			return filterUnsafeMCPMetadata(built, record), nil
		}
		response = built
		// A retry must list against the new secrets, even when the caller pinned a read context.
		if runtime, ok := registry.(*tools.RuntimeRegistry); ok {
			ctx = runtime.FreshReadContext(ctx)
		}
	}
	return filterUnsafeMCPMetadata(response, record), nil
}

func projectionWithRedactionCheck(
	ctx context.Context, registry tools.Registry, record *hostedBindRecord, build hostedProjectionBuilder,
) (HostedProjectionResponse, error) {
	redaction := projectionRedactionRevision(registry)
	response, err := build(ctx, registry, record)
	if err == nil && redaction != projectionRedactionRevision(registry) {
		response = filterUnsafeMCPMetadata(response, record)
	}
	return response, err
}

var toolViewJSONKeysCorpus = buildToolViewJSONKeysCorpus()

func buildToolViewJSONKeysCorpus() *redact.BinaryCorpus {
	var builder redact.BinaryCorpusBuilder
	for _, token := range []string{
		"descriptor", "availability", "decision",
		"id", "backend", "kind", "extension_id", "handler", "mcp_server", "mcp_tool", "native_name",
		"requires_capabilities", "display_title", "friendly_verb", "preview", "description",
		"input_schema", "output_schema", "input_schema_digest", "output_schema_digest",
		"source", "owner", "raw_server_name", "raw_tool_name", "resource_id", "resource_version",
		"workspace_id", "profile_id", "scope", "visibility", "risk", "read_only", "destructive",
		"open_world", "requires_interaction", "concurrency_safe", "toolsets", "tags", "search_hints",
		"access", "check_in_writable",
		"registered", "enabled", "available", "authorized", "executable", "conflicted", "reason_codes",
		"visible_to_operator", "visible_to_session", "callable", "approval_required",
		"system_permission_mode", "session_policy_result", "agent_policy_result",
		"registry_policy_result", "source_policy_result", "availability_result", "hook_result",
		"read", "write",
	} {
		builder.AddString(token)
	}
	return builder.Build()
}

// A changing redaction registry can invalidate individual tools without blocking the whole bind.
func filterUnsafeMCPMetadata(response HostedProjectionResponse, record *hostedBindRecord) HostedProjectionResponse {
	hasMCP := false
	for i := range response.Tools {
		if response.Tools[i].Descriptor.Source.Kind == tools.SourceMCP {
			hasMCP = true
			break
		}
	}
	if !hasMCP {
		return response
	}
	safe := make([]bool, len(response.Tools))
	var encoded [][]byte
	redact.WithCurrentSecretSnapshot(func(snapshot *redact.SecretSnapshot) {
		keysSafe := !snapshot.MayAffectCorpus(toolViewJSONKeysCorpus)
		for i := range response.Tools {
			view := &response.Tools[i]
			if view.Descriptor.Source.Kind != tools.SourceMCP {
				continue
			}
			if keysSafe && view.Descriptor.ToolExecutionMetadata == nil {
				safe[i] = mcpToolViewMetadataSafe(snapshot, view)
				continue
			}
			if encoded == nil {
				encoded = make([][]byte, len(response.Tools))
			}
			raw := encoded[i]
			if raw == nil {
				var err error
				raw, err = json.Marshal(view)
				if err != nil {
					safe[i] = false
					continue
				}
				encoded[i] = raw
			}
			unsafe, err := snapshot.NeedsBinaryJSONRedaction(raw)
			safe[i] = err == nil && !unsafe
		}
	})
	views := make([]tools.ToolView, 0, len(response.Tools))
	for i := range response.Tools {
		view := &response.Tools[i]
		if view.Descriptor.Source.Kind != tools.SourceMCP || safe[i] {
			views = append(views, *view)
		}
	}
	if len(views) == len(response.Tools) {
		return response
	}
	return hostedProjectionResponse(views, record.digestMemo)
}

func mcpToolViewMetadataSafe(snapshot *redact.SecretSnapshot, view *tools.ToolView) bool {
	d := &view.Descriptor
	scalarFields := [...]string{
		string(d.ID), string(d.Backend.Kind), d.Backend.ExtensionID, d.Backend.Handler,
		d.Backend.MCPServer, d.Backend.MCPTool, d.Backend.NativeName,
		d.Description, d.InputSchemaDigest, d.OutputSchemaDigest,
		string(d.Source.Kind), d.Source.Owner, d.Source.RawServerName, d.Source.RawToolName,
		d.Source.ResourceID, d.Source.ResourceVersion, d.Source.WorkspaceID, d.Source.ProfileID, d.Source.Scope,
		string(d.Visibility), string(d.Risk),
		view.Decision.SystemPermissionMode, view.Decision.SessionPolicyResult, view.Decision.AgentPolicyResult,
		view.Decision.RegistryPolicyResult, view.Decision.SourcePolicyResult,
		view.Decision.AvailabilityResult, view.Decision.HookResult,
	}
	if !allStringsMetadataSafe(snapshot, scalarFields[:]) {
		return false
	}
	if p := d.ToolPresentation; p != nil {
		pres := [...]string{p.DisplayTitle, p.FriendlyVerb, p.Preview}
		if !allStringsMetadataSafe(snapshot, pres[:]) {
			return false
		}
	}
	if !allStringsMetadataSafe(snapshot, d.Backend.RequiresCapabilities) ||
		!allStringsMetadataSafe(snapshot, d.Tags) ||
		!allStringsMetadataSafe(snapshot, d.SearchHints) ||
		!allToolsetsMetadataSafe(snapshot, d.Toolsets) ||
		!allReasonCodesMetadataSafe(snapshot, view.Availability.ReasonCodes) ||
		!allReasonCodesMetadataSafe(snapshot, view.Decision.ReasonCodes) {
		return false
	}
	return rawJSONSchemaMetadataSafe(snapshot, d.InputSchema) &&
		rawJSONSchemaMetadataSafe(snapshot, d.OutputSchema)
}

func allStringsMetadataSafe(snapshot *redact.SecretSnapshot, values []string) bool {
	for _, v := range values {
		if v != "" && snapshot.ExactBinaryString(v) != v {
			return false
		}
	}
	return true
}

func allToolsetsMetadataSafe(snapshot *redact.SecretSnapshot, values []tools.ToolsetID) bool {
	for _, ts := range values {
		if s := string(ts); s != "" && snapshot.ExactBinaryString(s) != s {
			return false
		}
	}
	return true
}

func allReasonCodesMetadataSafe(snapshot *redact.SecretSnapshot, values []tools.ReasonCode) bool {
	for _, code := range values {
		if s := string(code); s != "" && snapshot.ExactBinaryString(s) != s {
			return false
		}
	}
	return true
}

func rawJSONSchemaMetadataSafe(snapshot *redact.SecretSnapshot, raw json.RawMessage) bool {
	if len(raw) == 0 {
		return true
	}
	unsafe, err := snapshot.NeedsBinaryJSONRedaction(raw)
	return err == nil && !unsafe
}

func projectionRedactionRevision(registry tools.Registry) [sha256.Size]byte {
	if guarded, ok := registry.(interface{ ProjectionRedactionRevision() [sha256.Size]byte }); ok {
		return guarded.ProjectionRedactionRevision()
	}
	return [sha256.Size]byte{}
}

func (s *HostedService) finishProjectionGeneration(
	key hostedProjectionFlightKey,
	record *hostedBindRecord,
	response HostedProjectionResponse,
	stable bool,
) bool {
	if !stable {
		s.projectionCache.finish(key, response, nil, true, false)
		return false
	}
	s.mu.Lock()
	owned := record != nil && s.ownsBindRecord(record)
	s.projectionCache.finish(key, response, nil, false, owned)
	s.mu.Unlock()
	return owned
}

// buildHostedProjection lists current policy-filtered views before applying binding-local digest reuse.
func buildHostedProjection(
	ctx context.Context,
	registry tools.Registry,
	record *hostedBindRecord,
) (HostedProjectionResponse, error) {
	var response HostedProjectionResponse
	var err error
	profiling.Do(ctx, func(ctx context.Context) {
		var views []tools.ToolView
		immutable := false
		ctx = tools.EnsureProjectionListings(ctx)
		if runtime, ok := registry.(*tools.RuntimeRegistry); ok {
			// The memo owns a detached snapshot of the selected descriptors.
			views, err = runtime.HostedSessionProjection(tools.WithImmutableProjection(ctx), record.scope())
			immutable = true
		} else {
			views, err = registry.List(ctx, record.scope())
		}
		if err == nil {
			if immutable {
				response = record.digestMemo.snapshotImmutable(views)
			} else {
				response = record.digestMemo.snapshot(views)
			}
		}
	}, "operation", "hosted_mcp_projection", "session_id", record.sessionID)
	return response, err
}

// load returns the shared immutable snapshot cached for the exact bind generation.
func (c *hostedProjectionCache) load(key hostedProjectionFlightKey) (HostedProjectionResponse, bool) {
	if c == nil {
		return HostedProjectionResponse{}, false
	}
	c.mu.RLock()
	entry, ok := c.entries[key.bindID]
	c.mu.RUnlock()
	if !ok || entry.generation != key.generation {
		return HostedProjectionResponse{}, false
	}
	return entry.response, true
}

func (c *hostedProjectionCache) begin(key hostedProjectionFlightKey) (*hostedProjectionFlight, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// A builder can publish between the caller's cache lookup and acquiring this lock.
	if entry, ok := c.entries[key.bindID]; ok && entry.generation == key.generation {
		flight := &hostedProjectionFlight{done: make(chan struct{}), response: entry.response}
		close(flight.done)
		return flight, false
	}
	if flight := c.flights[key]; flight != nil {
		return flight, false
	}
	flight := &hostedProjectionFlight{done: make(chan struct{})}
	c.flights[key] = flight
	return flight, true
}

func (c *hostedProjectionCache) finish(
	key hostedProjectionFlightKey,
	response HostedProjectionResponse,
	err error,
	retry bool,
	store bool,
) {
	c.mu.Lock()
	flight := c.flights[key]
	if store {
		c.entries[key.bindID] = hostedProjectionCacheEntry{
			generation: key.generation,
			response:   response,
		}
	}
	if flight != nil {
		flight.response = response
		flight.err = err
		flight.retry = retry
		delete(c.flights, key)
		close(flight.done)
	}
	c.mu.Unlock()
}

func (c *hostedProjectionCache) remove(bindID string) {
	if c == nil || bindID == "" {
		return
	}
	c.mu.Lock()
	delete(c.entries, bindID)
	delete(c.unversioned, bindID)
	c.mu.Unlock()
}

func (c *hostedProjectionCache) size() int {
	if c == nil {
		return 0
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.entries) + len(c.unversioned)
}

func waitHostedProjectionFlight(
	ctx context.Context,
	flight *hostedProjectionFlight,
) (HostedProjectionResponse, bool, error) {
	select {
	case <-ctx.Done():
		return HostedProjectionResponse{}, false, ctx.Err()
	case <-flight.done:
		return flight.response, flight.retry, flight.err
	}
}

// cloneHostedProjectionResponse detaches a shared snapshot before it reaches a caller that may mutate it.
func cloneHostedProjectionResponse(response HostedProjectionResponse) HostedProjectionResponse {
	return HostedProjectionResponse{
		Catalog: cloneHostedCatalog(response.Catalog),
		Tools:   cloneToolViews(response.Tools),
		Digest:  response.Digest,
	}
}

func (s *HostedService) projectionCacheSize() int {
	if s == nil {
		return 0
	}
	return s.projectionCache.size()
}
