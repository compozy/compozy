package tools

import (
	"crypto/sha256"
	"encoding/json"
	"slices"

	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/toolmeta"
	"github.com/compozy/compozy/internal/tools/toolcatalog"
)

// MCPToolListing binds observable descriptors to the complete, immutable catalog.
type MCPToolListing struct {
	Descriptors []MCPToolDescriptor
	Catalog     *toolcatalog.Catalog
}

// InternMCPCatalog excludes binding identity from shared metadata.
func InternMCPCatalog(digest toolcatalog.Digest, descriptors []MCPToolDescriptor) (*toolcatalog.Catalog, error) {
	if digest == (toolcatalog.Digest{}) {
		// Custom executors have no SDK listing. Use the ordered content that they supply.
		inputs := make([]toolcatalog.Tool, len(descriptors))
		for i := range descriptors {
			inputs[i] = mcpToolContent(&descriptors[i])
		}
		raw, err := json.Marshal(inputs)
		if err != nil {
			return nil, err
		}
		digest = sha256.Sum256(raw)
	}
	return toolcatalog.Shared.Intern(digest, func() (*toolcatalog.Catalog, error) {
		shared := make([]toolcatalog.Tool, len(descriptors))
		for i := range descriptors {
			shared[i] = mcpToolContent(&descriptors[i])
			shared[i].InputSchema = slices.Clone(shared[i].InputSchema)
			shared[i].OutputSchema = slices.Clone(shared[i].OutputSchema)
		}
		return toolcatalog.New(digest, shared)
	})
}

func mcpToolContent(d *MCPToolDescriptor) toolcatalog.Tool {
	return toolcatalog.Tool{
		ID: string(d.ID), RawName: d.RawName, Title: d.Title, FriendlyVerb: d.FriendlyVerb, Preview: d.Preview,
		Description: d.Description, InputSchema: d.InputSchema, OutputSchema: d.OutputSchema,
		ReadOnly: d.ReadOnly, Destructive: d.Destructive, Payment: d.Payment,
		Editable:               slices.Clone(d.Editable),
		IdempotencyKey:         d.IdempotencyKey,
		IdempotentHint:         d.IdempotentHint,
		ReadOnlyOverride:       d.ReadOnlyOverride,
		ReadOnlyOverrideOrigin: string(d.ReadOnlyOverrideOrigin),
	}
}

// BindMCPTool borrows the immutable schemas of a shared tool.
func BindMCPTool(t *toolcatalog.Tool, source SourceRef) MCPToolDescriptor {
	return MCPToolDescriptor{
		ID: ToolID(t.ID), RawName: t.RawName, Title: t.Title, FriendlyVerb: t.FriendlyVerb, Preview: t.Preview,
		Description: t.Description, InputSchema: t.InputSchema, OutputSchema: t.OutputSchema, Source: source,
		ReadOnly: t.ReadOnly, Destructive: t.Destructive, Payment: t.Payment,
		Editable:               slices.Clone(t.Editable),
		IdempotencyKey:         t.IdempotencyKey,
		IdempotentHint:         t.IdempotentHint,
		ReadOnlyOverride:       t.ReadOnlyOverride,
		ReadOnlyOverrideOrigin: MCPReadOnlyOverrideOrigin(t.ReadOnlyOverrideOrigin),
	}
}

// The executor can register credentials only for the duration of discovery.
// Preserve its masks after it releases those credentials. All other fields remain shared.
func bindDiscoveredTool(
	raw *toolcatalog.Tool,
	listed *MCPToolDescriptor,
	masked *map[int]toolcatalog.Tool,
) MCPToolDescriptor {
	item := *raw
	if slices.Equal(raw.Editable, listed.Editable) && raw.IdempotencyKey == listed.IdempotencyKey &&
		raw.Title == listed.Title &&
		raw.Description == listed.Description &&
		raw.FriendlyVerb == listed.FriendlyVerb &&
		raw.Preview == listed.Preview &&
		slices.Equal(raw.InputSchema, listed.InputSchema) &&
		slices.Equal(raw.OutputSchema, listed.OutputSchema) {
		return BindMCPTool(raw, listed.Source)
	}
	item.Title, item.Description = listed.Title, listed.Description
	item.Editable = slices.Clone(listed.Editable)
	item.IdempotencyKey = listed.IdempotencyKey
	item.FriendlyVerb, item.Preview = listed.FriendlyVerb, listed.Preview
	if !slices.Equal(raw.InputSchema, listed.InputSchema) {
		item.InputSchema = slices.Clone(listed.InputSchema)
	}
	if !slices.Equal(raw.OutputSchema, listed.OutputSchema) {
		item.OutputSchema = slices.Clone(listed.OutputSchema)
	}
	if *masked == nil {
		*masked = make(map[int]toolcatalog.Tool)
	}
	(*masked)[item.Index] = item
	return BindMCPTool(&item, listed.Source)
}

func (s *mcpDiscoverySnapshot) currentDescriptors() []Descriptor {
	return s.descriptorsAt(redact.RegisteredSecretSnapshot())
}

type mcpDescriptorView struct {
	material    [sha256.Size]byte
	descriptors []Descriptor
}

func (s *mcpDiscoverySnapshot) descriptorsAt(snapshot *redact.SecretSnapshot) []Descriptor {
	view, _ := s.descriptorViewAt(snapshot)
	if view.material != redact.RegisteredSecretSnapshot().MaterialFingerprint() {
		return filterDescriptorsAgainstCurrentSecrets(slices.Clone(view.descriptors))
	}
	return view.descriptors
}

func (s *mcpDiscoverySnapshot) descriptorViewAt(snapshot *redact.SecretSnapshot) (*mcpDescriptorView, bool) {
	material := snapshot.MaterialFingerprint()
	s.viewMu.Lock()
	defer s.viewMu.Unlock()
	if view := s.secretView; view != nil && view.material == material {
		return view, true
	}
	shared, exact := s.catalog.CheckedTools(snapshot)
	view := &mcpDescriptorView{material: material, descriptors: s.buildDescriptorView(snapshot, shared)}
	// A view filtered against two registrations cannot be reused for either registration.
	if exact && material == redact.RegisteredSecretSnapshot().MaterialFingerprint() {
		s.secretView = view
	}
	return view, exact
}

func (s *mcpDiscoverySnapshot) buildDescriptorView(
	snapshot *redact.SecretSnapshot,
	shared []toolcatalog.Tool,
) []Descriptor {
	raw := s.catalog.Tools()
	same := len(shared) == len(raw) && (len(raw) == 0 || &shared[0] == &raw[0])
	if same && !snapshot.MayAffectCorpus(s.identityCorpus) {
		return s.descriptors
	}
	safe := make([]Descriptor, 0, len(shared))
	for i := range shared {
		item := &shared[i]
		d := s.descriptors[item.Index]
		if protected, ok := s.masked[item.Index]; ok {
			current, valid := protected.Redacted(snapshot)
			if !valid {
				continue
			}
			item = &current
		}
		if !same || len(s.masked) > 0 {
			if toolmeta.ValidateDescriptorMetadata(item.FriendlyVerb, item.Preview) != nil {
				continue
			}
			var err error
			d, err = mcpRegistryDescriptor(s.source, BindMCPTool(item, d.Source))
			if err != nil {
				continue
			}
		}
		if safeMCPDescriptor(snapshot, d) {
			safe = append(safe, d)
		}
	}
	// Discovery already applied masks that no registered secret causes, such as credential-shaped text.
	// Equal content keeps the published slice, so changedBySecrets reports only secret matches.
	if DescriptorsEqual(safe, s.descriptors) {
		return s.descriptors
	}
	return safe
}
