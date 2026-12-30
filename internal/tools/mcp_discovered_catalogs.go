package tools

import (
	"crypto/sha256"
	"encoding/binary"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/compozy/compozy/internal/redact"
)

// mcpDiscoveredCatalogs holds the last discovered catalog of each source and counts the catalogs that left it.
type mcpDiscoveredCatalogs struct {
	entries sync.Map // source identity -> *mcpDiscoverySnapshot
	// mu makes a replacement and its count one step. A reader that loads a catalog after it read the
	// count sees a different count as soon as that catalog leaves.
	mu      sync.Mutex
	retired uint64
	// changes counts each stored or deleted catalog, so a memo can name the exact set that it read.
	changes uint64
	secrets atomic.Pointer[mcpSecretRevision]
}

// mcpSecretRevision is the secret revision of one set of catalogs under one set of registrations.
type mcpSecretRevision struct {
	changes       uint64
	registrations [sha256.Size]byte
	revision      [sha256.Size]byte
}

// Load returns the last discovered catalog of source.
func (c *mcpDiscoveredCatalogs) Load(source SourceRef) (any, bool) {
	return c.entries.Load(source)
}

// Store publishes the last discovered catalog of source.
func (c *mcpDiscoveredCatalogs) Store(source SourceRef, snapshot *mcpDiscoverySnapshot) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.changes++
	if _, replaced := c.entries.Swap(source, snapshot); replaced {
		c.retired++
	}
}

// Delete retires the catalog of source.
func (c *mcpDiscoveredCatalogs) Delete(source SourceRef) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.changes++
	if _, found := c.entries.LoadAndDelete(source); found {
		c.retired++
	}
}

func (c *mcpDiscoveredCatalogs) retiredCount() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.retired
}

func (c *mcpDiscoveredCatalogs) changeCount() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.changes
}

const mcpSecretRevisionAttempts = 3

// secretRevision combines the registrations that change each catalog. Session reads ask for it far
// more often than a secret or a catalog changes, so an unchanged pair of inputs costs two compares.
func (c *mcpDiscoveredCatalogs) secretRevision() [sha256.Size]byte {
	for range mcpSecretRevisionAttempts {
		changes, secrets := c.changeCount(), redact.RegisteredSecretSnapshot()
		registrations := secrets.RegistrationFingerprint()
		if memo := c.secrets.Load(); memo != nil && memo.changes == changes && memo.registrations == registrations {
			return memo.revision
		}
		revision := c.secretRevisionAt(secrets)
		if redact.SecretFingerprint() == registrations && c.changeCount() == changes {
			c.secrets.Store(&mcpSecretRevision{changes: changes, registrations: registrations, revision: revision})
			return revision
		}
	}
	// The inputs changed during each attempt. A value that no projection can reuse is the safe answer.
	return redact.SecretFingerprint()
}

func (c *mcpDiscoveredCatalogs) secretRevisionAt(secrets *redact.SecretSnapshot) [sha256.Size]byte {
	var revision [sha256.Size]byte
	c.entries.Range(func(_, value any) bool {
		snapshot, ok := value.(*mcpDiscoverySnapshot)
		if !ok {
			panic("invariant: discovered MCP source has an unexpected type")
		}
		matches := snapshot.secretRegistration(secrets)
		if matches == (mcpSecretMatches{}) {
			return true
		}
		// The visit order is random, so the parts combine without an order.
		part := sha256.Sum256(slices.Concat([]byte(sourceKey(snapshot.source)), matches.shared[:], matches.binding[:]))
		for i := range revision {
			revision[i] ^= part[i]
		}
		return true
	})
	return revision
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
	return p.discovered.secretRevision()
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
