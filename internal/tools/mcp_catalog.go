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

type mcpDescriptorView struct {
	material    [sha256.Size]byte
	effective   mcpSecretMatches
	known       bool
	descriptors []Descriptor
}

// mcpSecretMatches identifies the secrets that match the shared text and the text of one binding.
type mcpSecretMatches struct{ shared, binding [sha256.Size]byte }

const mcpDescriptorViewAttempts = 3

// currentDescriptors retries a read that a secret registration overtook. The result equals a read that
// starts after the last registration or release. Each attempt leaves its view in the cache, so concurrent
// readers do not repeat the build.
func (s *mcpDiscoverySnapshot) currentDescriptors() []Descriptor {
	for range mcpDescriptorViewAttempts - 1 {
		view := s.viewAt(redact.RegisteredSecretSnapshot)
		if view.material == redact.RegisteredSecretSnapshot().MaterialFingerprint() {
			return view.descriptors
		}
	}
	return s.descriptorsAt(redact.RegisteredSecretSnapshot())
}

// descriptorsAt checks the view of snapshot against the current secrets before publication.
func (s *mcpDiscoverySnapshot) descriptorsAt(snapshot *redact.SecretSnapshot) []Descriptor {
	view := s.viewAt(func() *redact.SecretSnapshot { return snapshot })
	if view.material == redact.RegisteredSecretSnapshot().MaterialFingerprint() {
		return view.descriptors
	}
	var unchanged bool
	redact.WithCurrentSecretSnapshot(func(current *redact.SecretSnapshot) {
		effective, known := s.secretMatches(current.EffectiveCorpusRevision)
		unchanged = known && view.known && effective == view.effective
	})
	if unchanged {
		return view.descriptors
	}
	return filterDescriptorsAgainstCurrentSecrets(slices.Clone(view.descriptors))
}

// viewAt returns the view of exactly one snapshot. It selects the snapshot after it has the lock, so
// a reader that waited for a build does not build again for older secrets.
func (s *mcpDiscoverySnapshot) viewAt(selectSnapshot func() *redact.SecretSnapshot) *mcpDescriptorView {
	s.viewMu.Lock()
	defer s.viewMu.Unlock()
	return s.viewLocked(selectSnapshot())
}

func (s *mcpDiscoverySnapshot) viewLocked(snapshot *redact.SecretSnapshot) *mcpDescriptorView {
	material := snapshot.MaterialFingerprint()
	for i, view := range s.views {
		if view != nil && view.material == material {
			s.views[0], s.views[i] = view, s.views[0]
			return view
		}
	}
	view := &mcpDescriptorView{material: material}
	view.effective, view.known = s.secretMatches(snapshot.EffectiveCorpusRevision)
	switch {
	case view.known && view.effective == (mcpSecretMatches{}):
		view.descriptors = s.descriptors
	case view.known:
		for _, old := range s.views {
			if old != nil && old.known && old.effective == view.effective {
				view.descriptors = old.descriptors
				break
			}
		}
	}
	if view.descriptors == nil {
		view.descriptors = s.buildDescriptorView(snapshot)
	}
	s.views[1], s.views[0] = s.views[0], view
	return view
}

// secretMatches applies one corpus revision to all published text. A mask in a schema gives a new schema
// digest that no corpus holds. A match with that digest is a coincidence and reveals no secret.
// Discovery masks can hide unsafe raw text, so a masked catalog indexes its complete published text in
// the binding corpus instead.
func (s *mcpDiscoverySnapshot) secretMatches(
	revision func(*redact.BinaryCorpus) ([sha256.Size]byte, bool),
) (mcpSecretMatches, bool) {
	var matches mcpSecretMatches
	known := true
	if len(s.masked) == 0 {
		matches.shared, known = revision(s.catalog.Corpus())
	}
	if known {
		matches.binding, known = revision(s.bindingCorpus)
	}
	return matches, known
}

type mcpSecretRegistration struct {
	registrations [sha256.Size]byte
	matches       mcpSecretMatches
}

// secretRegistration identifies the registrations that can change the published text. It is zero when
// none can. An index that cannot answer depends on all registrations.
func (s *mcpDiscoverySnapshot) secretRegistration(secrets *redact.SecretSnapshot) mcpSecretMatches {
	registrations := secrets.RegistrationFingerprint()
	s.viewMu.Lock()
	defer s.viewMu.Unlock()
	if memo := s.registration; memo != nil && memo.registrations == registrations {
		return memo.matches
	}
	matches, known := s.secretMatches(secrets.EffectiveCorpusRegistration)
	if !known {
		matches = mcpSecretMatches{shared: registrations}
		if sameDescriptorSlice(s.viewLocked(secrets).descriptors, s.descriptors) {
			matches = mcpSecretMatches{}
		}
	}
	s.registration = &mcpSecretRegistration{registrations: registrations, matches: matches}
	return matches
}

// toolsAt returns the tools that snapshot permits. A masked tool depends only on its published text. The
// shared view can omit it for raw text that the mask hides, and that text is not in the binding corpus.
func (s *mcpDiscoverySnapshot) toolsAt(snapshot *redact.SecretSnapshot) []toolcatalog.Tool {
	shared, raw := s.catalog.ToolsAt(snapshot), s.catalog.Tools()
	if len(s.masked) == 0 {
		return shared
	}
	tools := make([]toolcatalog.Tool, 0, len(raw))
	for i := range raw {
		var tool toolcatalog.Tool
		permitted := len(shared) > 0 && shared[0].Index == i
		if permitted {
			tool, shared = shared[0], shared[1:]
		}
		if protected, ok := s.masked[i]; ok {
			tool, permitted = protected.Redacted(snapshot)
		}
		if permitted {
			tools = append(tools, tool)
		}
	}
	return tools
}

func (s *mcpDiscoverySnapshot) buildDescriptorView(snapshot *redact.SecretSnapshot) []Descriptor {
	shared, raw := s.toolsAt(snapshot), s.catalog.Tools()
	same := len(shared) == len(raw) && (len(raw) == 0 || &shared[0] == &raw[0])
	safe := make([]Descriptor, 0, len(shared))
	for i := range shared {
		item := &shared[i]
		d := s.descriptors[item.Index]
		if !same {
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
	// Equal content keeps the published slice, so its readers see a change only for a secret match.
	if DescriptorsEqual(safe, s.descriptors) {
		return s.descriptors
	}
	return safe
}
