package tools

import (
	"crypto/sha256"
	"encoding/binary"
	"sync"

	"github.com/compozy/compozy/internal/redact"
)

// mcpDiscoveredCatalogs holds the last discovered catalog of each source and counts the catalogs that left it.
type mcpDiscoveredCatalogs struct {
	entries sync.Map // source identity -> *mcpDiscoverySnapshot
	// mu makes a replacement and its count one step. A reader that loads a catalog after it read the
	// count sees a different count as soon as that catalog leaves.
	mu      sync.Mutex
	retired uint64
}

// Load returns the last discovered catalog of source.
func (c *mcpDiscoveredCatalogs) Load(source SourceRef) (any, bool) {
	return c.entries.Load(source)
}

// Store publishes the last discovered catalog of source.
func (c *mcpDiscoveredCatalogs) Store(source SourceRef, snapshot *mcpDiscoverySnapshot) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, replaced := c.entries.Swap(source, snapshot); replaced {
		c.retired++
	}
}

// Delete retires the catalog of source.
func (c *mcpDiscoveredCatalogs) Delete(source SourceRef) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, found := c.entries.LoadAndDelete(source); found {
		c.retired++
	}
}

func (c *mcpDiscoveredCatalogs) retiredCount() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.retired
}

// A view filtered against a newer registration cannot describe the captured
// snapshot alone. In that case, check both corpora against the captured secrets.
func (s *mcpDiscoverySnapshot) changedBySecrets(secrets *redact.SecretSnapshot) bool {
	if view, exact := s.descriptorViewAt(secrets); exact {
		return !sameDescriptorSlice(view.descriptors, s.descriptors)
	}
	return secrets.MayAffectCorpus(s.identityCorpus) || s.catalog.AffectedBy(secrets)
}

// SecretRevision identifies the registered secrets that can change a discovered tool. It stays zero
// while no registered secret matches a discovered catalog, so an unrelated credential keeps cached
// projections. A match reports the registrations and not the values: a secret that is released and
// registered again is a new revision.
func (p *MCPProvider) SecretRevision() [sha256.Size]byte {
	if p == nil {
		return [sha256.Size]byte{}
	}
	if p.catalog == nil {
		// Reads discover upstream tools themselves, so a catalog can still be unknown here.
		return redact.SecretFingerprint()
	}
	secrets := redact.RegisteredSecretSnapshot()
	changed := false
	p.discovered.entries.Range(func(_, value any) bool {
		snapshot, ok := value.(*mcpDiscoverySnapshot)
		changed = !ok || snapshot.changedBySecrets(secrets)
		return !changed
	})
	current := redact.SecretFingerprint()
	if !changed && current == secrets.RegistrationFingerprint() {
		return [sha256.Size]byte{}
	}
	return current
}

// projectionSecretRevision extends previous with the secrets that can change a cached projection.
// A projection can keep the text of a catalog that is no longer discovered, where a new secret has
// nothing to match. The count of retired catalogs invalidates that projection.
func (p *MCPProvider) projectionSecretRevision(previous [sha256.Size]byte) [sha256.Size]byte {
	hasher := sha256.New()
	_, _ = hasher.Write(previous[:])
	secrets := p.SecretRevision()
	_, _ = hasher.Write(secrets[:])
	if p.catalog != nil {
		var retired [8]byte
		binary.LittleEndian.PutUint64(retired[:], p.discovered.retiredCount())
		_, _ = hasher.Write(retired[:])
	}
	var sum [sha256.Size]byte
	hasher.Sum(sum[:0])
	return sum
}
