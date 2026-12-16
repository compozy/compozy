package mcp

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/tools"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpToolNormalization struct {
	fingerprint       [sha256.Size]byte
	revision          [sha256.Size]byte
	altRevision       [sha256.Size]byte
	hasAltRevision    bool
	effectiveRevision [sha256.Size]byte
	hasEffective      bool
	rawCorpus         *redact.BinaryCorpus
	outputCorpus      *redact.BinaryCorpus
	source            tools.SourceRef
	runtimeName       string
	owner             string
	catalog           string
	readOnly          []string
	origin            tools.MCPReadOnlyOverrideOrigin
	raw               []*mcpsdk.Tool
	discovery         ToolDiscovery
	usedAt            time.Time
}

// toolDiscoveryJSONKeys lists every constant JSON object key produced by json.Marshal(ToolDiscovery).
// Indexing them once lets corpus checks match NeedsBinaryJSONRedaction(json.Marshal(discovery))
// without marshaling the entire catalog on every secret rotation.
var toolDiscoveryJSONKeys = [...]string{
	"Descriptors", "ToolCount", "ProtocolVersion", "Diagnostic",
	"read_only_override_origin", "read_only_override", "destructive",
	"id", "raw_name", "title", "friendly_verb", "preview", "description",
	"input_schema", "output_schema", "source", "read_only",
	"kind", "owner", "raw_server_name", "raw_tool_name",
	"resource_id", "resource_version", "workspace_id", "profile_id", "scope",
}

func (cached *mcpToolNormalization) matchesInputs(
	source tools.SourceRef, resolved *ResolvedServer, protocolVersion string, raw []*mcpsdk.Tool,
) bool {
	return cached.source == source && slices.Equal(cached.raw, raw) &&
		cached.discovery.ProtocolVersion == protocolVersion &&
		slices.Equal(cached.readOnly, resolved.Server.ReadOnlyTools) && cached.origin == resolved.overrideOrigin() &&
		cached.runtimeName == resolved.Server.EffectiveRuntimeName() && cached.owner == resolved.Server.Owner &&
		cached.catalog == resolved.Server.CatalogEntry
}

func (cached *mcpToolNormalization) matchesSnapshot(
	snapshot *redact.SecretSnapshot, revision [sha256.Size]byte,
) bool {
	if cached.revision == revision || (cached.hasAltRevision && cached.altRevision == revision) {
		return true
	}
	if !cached.hasEffective || cached.rawCorpus == nil {
		return false
	}
	effective, ok := snapshot.EffectiveCorpusRevision(cached.rawCorpus)
	if !ok || effective != cached.effectiveRevision {
		return false
	}
	cached.altRevision = revision
	cached.hasAltRevision = true
	return true
}

func toolListingSafeAtCurrentRevision(
	discovery *ToolDiscovery, normalizedAt *redact.SecretSnapshot, outputCorpus *redact.BinaryCorpus,
) bool {
	current := redact.RegisteredSecretSnapshot()
	if normalizedAt.MaterialFingerprint() == current.MaterialFingerprint() {
		return true
	}
	if outputCorpus != nil {
		var corpusSafe bool
		redact.WithCurrentSecretSnapshot(func(latest *redact.SecretSnapshot) {
			corpusSafe = !latest.MayAffectCorpus(outputCorpus)
		})
		if corpusSafe {
			return true
		}
	}
	// Recheck the published metadata when credentials change during normalization.
	// The cache still records the original revision so later reads can re-normalize if needed.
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

func buildToolDiscoveryCorpus(discovery *ToolDiscovery) *redact.BinaryCorpus {
	var builder redact.BinaryCorpusBuilder
	for _, key := range toolDiscoveryJSONKeys {
		builder.AddString(key)
	}
	builder.AddString(discovery.ProtocolVersion)
	builder.AddString(discovery.Diagnostic)
	if !addMCPToolDescriptorsToCorpus(&builder, discovery.Descriptors) {
		return nil
	}
	return builder.Build()
}

func buildRawToolDescriptorsCorpus(
	protocolVersion string, descriptors []tools.MCPToolDescriptor,
) *redact.BinaryCorpus {
	var builder redact.BinaryCorpusBuilder
	builder.AddString(protocolVersion)
	if !addMCPToolDescriptorsToCorpus(&builder, descriptors) {
		return nil
	}
	return builder.Build()
}

func addMCPToolDescriptorsToCorpus(
	builder *redact.BinaryCorpusBuilder, descriptors []tools.MCPToolDescriptor,
) bool {
	for i := range descriptors {
		d := &descriptors[i]
		builder.AddString(string(d.ReadOnlyOverrideOrigin))
		builder.AddString(string(d.ID))
		builder.AddString(d.RawName)
		builder.AddString(d.Title)
		builder.AddString(d.FriendlyVerb)
		builder.AddString(d.Preview)
		builder.AddString(d.Description)
		builder.AddString(string(d.Source.Kind))
		builder.AddString(d.Source.Owner)
		builder.AddString(d.Source.RawServerName)
		builder.AddString(d.Source.RawToolName)
		builder.AddString(d.Source.ResourceID)
		builder.AddString(d.Source.ResourceVersion)
		builder.AddString(d.Source.WorkspaceID)
		builder.AddString(d.Source.ProfileID)
		builder.AddString(d.Source.Scope)
		if err := builder.AddJSON(d.InputSchema); err != nil {
			return false
		}
		if err := builder.AddJSON(d.OutputSchema); err != nil {
			return false
		}
	}
	return true
}

func mcpToolDescriptorChanged(before, after *tools.MCPToolDescriptor) bool {
	return before.Title != after.Title ||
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
