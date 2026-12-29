package toolcatalog

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"slices"
	"sync"

	"github.com/compozy/compozy/internal/redact"
)

type Digest [sha256.Size]byte

type EditableField struct {
	Path  string `toml:"path"  json:"path"`
	Label string `toml:"label" json:"label"`
	Kind  string `toml:"kind"  json:"kind"`
}

// Tool excludes the workspace, profile and credential target of its caller.
type Tool struct {
	ID                     string          `json:"id"`
	RawName                string          `json:"raw_name"`
	Title                  string          `json:"title,omitempty"`
	FriendlyVerb           string          `json:"friendly_verb,omitempty"`
	Preview                string          `json:"preview,omitempty"`
	Description            string          `json:"description,omitempty"`
	InputSchema            json.RawMessage `json:"input_schema"`
	OutputSchema           json.RawMessage `json:"output_schema,omitempty"`
	ReadOnlyOverrideOrigin string          `json:"read_only_override_origin"`
	ReadOnlyOverride       bool            `json:"read_only_override"`
	Destructive            bool            `json:"destructive"`
	Editable               []EditableField `json:"editable,omitempty"`
	IdempotencyKey         string          `json:"idempotency_key,omitempty"`
	IdempotentHint         bool            `json:"idempotent_hint,omitzero"`
	Payment                bool            `json:"payment,omitzero"`
	ReadOnly               bool            `json:"read_only"`
	Index                  int             `json:"-"`
}

type Catalog struct {
	digest  Digest
	content Digest
	tools   []Tool
	corpus  *redact.BinaryCorpus
	bytes   int64
	mu      sync.Mutex
	views   [2]safeView
}

type safeView struct {
	revision  Digest
	effective Digest
	known     bool
	tools     []Tool
}

type Store struct {
	catalogs Interner[Digest, Catalog]
}

// Shared covers the executor and the registry in this process.
var Shared Store

func (s *Store) Intern(digest Digest, build func() (*Catalog, error)) (*Catalog, error) {
	return s.catalogs.Intern(digest, build)
}

type Stats struct {
	Catalogs int
	Bytes    int64
}

func (s *Store) Stats() Stats {
	s.catalogs.mu.Lock()
	defer s.catalogs.mu.Unlock()
	var stats Stats
	for _, entry := range s.catalogs.entries {
		if live := entry.Value(); live != nil {
			stats.Catalogs++
			stats.Bytes += live.bytes
		}
	}
	return stats
}

func Memory() (count, bytes int64) {
	stats := Shared.Stats()
	return int64(stats.Catalogs), stats.Bytes
}

// New takes ownership of the tools and their complete schema bytes.
func New(digest Digest, tools []Tool) (*Catalog, error) {
	for i := range tools {
		tools[i].Index = i
	}
	raw, err := json.Marshal(tools)
	if err != nil {
		return nil, err
	}
	var builder redact.BinaryCorpusBuilder
	if err := builder.AddJSON(raw); err != nil {
		return nil, err
	}
	return &Catalog{
		digest:  digest,
		content: contentDigest(raw, tools),
		tools:   tools,
		corpus:  builder.Build(),
		bytes:   int64(len(raw)),
	}, nil
}

func (c *Catalog) Digest() Digest { return c.digest }

// Tools returns a borrowed slice. Callers must not change it or its schemas.
func (c *Catalog) Tools() []Tool { return c.tools }

// JSON compacts raw schemas. Include the exact bytes to detect in-place writes.
func contentDigest(raw []byte, tools []Tool) Digest {
	h := sha256.New()
	_, _ = h.Write(raw)
	var frame [16]byte
	for i := range tools {
		tool := &tools[i]
		binary.LittleEndian.PutUint64(frame[:8], uint64(len(tool.InputSchema)))
		binary.LittleEndian.PutUint64(frame[8:], uint64(len(tool.OutputSchema)))
		_, _ = h.Write(frame[:])
		_, _ = h.Write(tool.InputSchema)
		_, _ = h.Write(tool.OutputSchema)
	}
	var digest Digest
	h.Sum(digest[:0])
	return digest
}

func (c *Catalog) Verify() error {
	for i := range c.tools {
		if c.tools[i].Index != i {
			return errors.New("tool catalog: shared index changed")
		}
	}
	raw, err := json.Marshal(c.tools)
	if err != nil {
		return err
	}
	if contentDigest(raw, c.tools) != c.content {
		return errors.New("tool catalog: shared metadata changed")
	}
	return nil
}

func (c *Catalog) EffectiveRevision(snapshot *redact.SecretSnapshot) (Digest, bool) {
	return snapshot.EffectiveCorpusRevision(c.corpus)
}

// AffectedBy checks the cached redaction dependency for one snapshot. SafeTools
// must still check the current registrations before it publishes metadata.
func (c *Catalog) AffectedBy(snapshot *redact.SecretSnapshot) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	view := c.viewAt(snapshot)
	return !view.known || view.effective != (Digest{})
}

// SafeTools checks both the supplied snapshot and the current secrets before publication.
func (c *Catalog) SafeTools(snapshot *redact.SecretSnapshot) []Tool {
	tools, _ := c.CheckedTools(snapshot)
	return tools
}

// CheckedTools reports whether the view uses only the supplied snapshot.
func (c *Catalog) CheckedTools(snapshot *redact.SecretSnapshot) ([]Tool, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	view := c.viewAt(snapshot)
	if view.revision == redact.RegisteredSecretSnapshot().MaterialFingerprint() {
		return view.tools, true
	}
	var safe []Tool
	redact.WithCurrentSecretSnapshot(func(current *redact.SecretSnapshot) {
		if effective, ok := c.EffectiveRevision(current); ok && view.known && effective == view.effective {
			safe = view.tools
			return
		}
		safe = slices.DeleteFunc(slices.Clone(view.tools), func(tool Tool) bool {
			return !safeMetadata(current, &tool)
		})
	})
	return safe, false
}

func (c *Catalog) viewAt(snapshot *redact.SecretSnapshot) safeView {
	revision := snapshot.MaterialFingerprint()
	for i, view := range c.views {
		if view.tools != nil && view.revision == revision {
			c.views[0], c.views[i] = view, c.views[0]
			return view
		}
	}
	effective, known := c.EffectiveRevision(snapshot)
	view := safeView{revision: revision, effective: effective, known: known}
	if known && effective == (Digest{}) {
		view.tools = c.tools
	} else {
		for _, old := range c.views {
			if known && old.known && old.effective == effective {
				view.tools = old.tools
				break
			}
		}
		if view.tools == nil {
			view.tools = c.redact(snapshot)
		}
	}
	c.views[1], c.views[0] = c.views[0], view
	return view
}

func safeMetadata(snapshot *redact.SecretSnapshot, t *Tool) bool {
	raw, err := json.Marshal(t)
	if err != nil {
		return false
	}
	unsafe, err := snapshot.NeedsBinaryJSONRedaction(raw)
	return err == nil && !unsafe
}

func (c *Catalog) redact(snapshot *redact.SecretSnapshot) []Tool {
	out := make([]Tool, 0, len(c.tools))
	for i := range c.tools {
		if tool, ok := c.tools[i].Redacted(snapshot); ok {
			out = append(out, tool)
		}
	}
	return out
}

// Redacted preserves identity. It withholds tools whose names contain a secret.
func (t *Tool) Redacted(snapshot *redact.SecretSnapshot) (Tool, bool) {
	if safeMetadata(snapshot, t) {
		return *t, true
	}
	tool := *t
	tool.Editable = slices.Clone(t.Editable)
	for i := range tool.Editable {
		tool.Editable[i].Label = snapshot.ExactBinaryString(tool.Editable[i].Label)
	}
	tool.Description = snapshot.ExactBinaryString(tool.Description)
	tool.Title = snapshot.ExactBinaryString(tool.Title)
	tool.FriendlyVerb = snapshot.ExactBinaryString(tool.FriendlyVerb)
	tool.Preview = snapshot.ExactBinaryString(tool.Preview)
	var err error
	tool.InputSchema, err = snapshot.ExactBinaryJSON(tool.InputSchema)
	if err != nil {
		return Tool{}, false
	}
	tool.OutputSchema, err = snapshot.ExactBinaryJSON(tool.OutputSchema)
	return tool, err == nil && safeMetadata(snapshot, &tool)
}
