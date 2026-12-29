package mcp

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"slices"
	"time"
	"weak"

	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/toolmeta"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/tools/toolcatalog"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpToolNormalization struct {
	fingerprint       [sha256.Size]byte
	revision          [sha256.Size]byte
	effectiveRevision toolcatalog.Digest
	hasEffective      bool
	source            tools.SourceRef
	owner             string
	catalogEntry      string
	transport         string
	readOnly          []string
	origin            tools.MCPReadOnlyOverrideOrigin
	first             weak.Pointer[*mcpsdk.Tool]
	count             int
	discovery         ToolDiscovery
	usedAt            time.Time
}

func (cached *mcpToolNormalization) noteInput(raw []*mcpsdk.Tool) {
	cached.count = len(raw)
	if len(raw) != 0 {
		cached.first = weak.Make(&raw[0])
	}
}

func (cached *mcpToolNormalization) matchesInputs(
	source tools.SourceRef, resolved *ResolvedServer, protocolVersion string, raw []*mcpsdk.Tool,
) bool {
	return cached.source == source && cached.count == len(raw) && (len(raw) == 0 || cached.first.Value() == &raw[0]) &&
		cached.discovery.ProtocolVersion == protocolVersion &&
		slices.Equal(cached.readOnly, resolved.Server.ReadOnlyTools) && cached.origin == resolved.overrideOrigin() &&
		cached.discovery.serverName == resolved.Server.EffectiveRuntimeName() && cached.owner == resolved.Server.Owner &&
		cached.catalogEntry == resolved.Server.CatalogEntry &&
		cached.transport == string(resolved.Server.EffectiveTransport())
}

func (cached *mcpToolNormalization) matchesSnapshot(snapshot *redact.SecretSnapshot) bool {
	if cached.revision == snapshot.MaterialFingerprint() {
		return true
	}
	effective, ok := cached.discovery.catalog.EffectiveRevision(snapshot)
	return cached.hasEffective && ok && effective == cached.effectiveRevision
}

func toolListingSafeAtCurrentRevision(discovery *ToolDiscovery, normalizedAt *redact.SecretSnapshot) bool {
	if normalizedAt.MaterialFingerprint() == redact.RegisteredSecretSnapshot().MaterialFingerprint() {
		return true
	}
	raw, err := json.Marshal(discovery)
	if err != nil {
		return false
	}
	var safe bool
	redact.WithCurrentSecretSnapshot(func(latest *redact.SecretSnapshot) {
		unsafe, err := latest.NeedsBinaryJSONRedaction(raw)
		safe = err == nil && !unsafe
	})
	return safe
}

// A cache hit still binds the source of the authorized request and checks its own metadata.
func (d ToolDiscovery) forSource(source tools.SourceRef) (ToolDiscovery, error) {
	source = tools.MCPDeclarationSource(source)
	for range 2 {
		snapshot := redact.RegisteredSecretSnapshot()
		listing, err := d.bindAt(source, snapshot)
		if err != nil || toolListingSafeAtCurrentRevision(&listing, snapshot) {
			return listing, err
		}
	}
	return ToolDiscovery{}, unsafeListingError()
}

func unsafeListingError() error {
	return tools.NewValidationError("listing", tools.ReasonSecretMetadata, "mcp tool metadata changed during redaction")
}

func (d ToolDiscovery) bindAt(source tools.SourceRef, snapshot *redact.SecretSnapshot) (ToolDiscovery, error) {
	items := d.catalog.SafeTools(snapshot)
	if len(items) != len(d.catalog.Tools()) {
		return ToolDiscovery{}, unsafeListingError()
	}
	d.Diagnostic = snapshot.ExactBinaryString(d.Diagnostic)
	d.Descriptors = make([]tools.MCPToolDescriptor, len(items))
	if len(items) == 0 {
		return d, nil
	}
	owner, err := tools.MCPToolOwner(tools.ToolID(items[0].ID))
	if err != nil {
		return ToolDiscovery{}, err
	}
	binding := tools.SourceRef{
		Kind:            tools.SourceMCP,
		Owner:           owner,
		RawServerName:   d.serverName,
		ResourceID:      source.ResourceID,
		ResourceVersion: source.ResourceVersion,
		WorkspaceID:     source.WorkspaceID,
		ProfileID:       tools.MCPDeclarationSource(source).ProfileID,
		Scope:           source.Scope,
	}
	for _, value := range []string{string(binding.Kind), binding.Owner, binding.RawServerName, binding.ResourceID,
		binding.ResourceVersion, binding.WorkspaceID, binding.Scope, binding.ProfileID, d.ProtocolVersion} {
		if snapshot.ExactBinaryString(value) != value {
			return ToolDiscovery{}, unsafeListingError()
		}
	}
	for i := range items {
		item := &items[i]
		if err := toolmeta.ValidateDescriptorMetadata(item.FriendlyVerb, item.Preview); err != nil {
			return ToolDiscovery{}, err
		}
		binding.RawToolName = item.RawName
		d.Descriptors[i] = tools.BindMCPTool(item, binding)
	}
	return d.clone(), nil
}

func mcpToolDescriptorChanged(before, after *tools.MCPToolDescriptor) bool {
	return !slices.Equal(before.Editable, after.Editable) || before.IdempotencyKey != after.IdempotencyKey ||
		before.Title != after.Title ||
		before.FriendlyVerb != after.FriendlyVerb ||
		before.Preview != after.Preview ||
		before.Description != after.Description ||
		!bytes.Equal(before.InputSchema, after.InputSchema) ||
		!bytes.Equal(before.OutputSchema, after.OutputSchema)
}

func cloneMCPToolDescriptors(descriptors []tools.MCPToolDescriptor) []tools.MCPToolDescriptor {
	if descriptors == nil {
		return nil
	}
	cloned := make([]tools.MCPToolDescriptor, len(descriptors))
	copy(cloned, descriptors)
	totalBytes := 0
	for i := range cloned {
		cloned[i].Editable = slices.Clone(descriptors[i].Editable)
		totalBytes += len(cloned[i].InputSchema) + len(cloned[i].OutputSchema)
	}
	var slab []byte
	if totalBytes > 0 {
		slab = make([]byte, totalBytes)
	}
	offset := 0
	for i := range cloned {
		if n := len(cloned[i].InputSchema); n > 0 {
			copy(slab[offset:offset+n], cloned[i].InputSchema)
			cloned[i].InputSchema = slab[offset : offset+n : offset+n]
			offset += n
		} else {
			cloned[i].InputSchema = nil
		}
		if n := len(cloned[i].OutputSchema); n > 0 {
			copy(slab[offset:offset+n], cloned[i].OutputSchema)
			cloned[i].OutputSchema = slab[offset : offset+n : offset+n]
			offset += n
		} else {
			cloned[i].OutputSchema = nil
		}
	}
	return cloned
}
