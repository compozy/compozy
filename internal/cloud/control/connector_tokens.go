// SPDX-License-Identifier: FSL-1.1-MIT

package control

import (
	"maps"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/cloud/store"
)

// connectorTokenAge limits how long a token that was replaced at Cloudflare stays in use here.
const connectorTokenAge = 30 * time.Minute

// connectorTokens keeps the connector tokens of active routes in memory. Each computer asks for its token many
// times, and Cloudflare limits the requests of the complete account. The caller reads the row first, so a token
// of a removed or a changed route is never served.
type connectorTokens struct {
	mu      sync.Mutex
	entries map[connectorTokenKey]connectorTokenEntry
}

type connectorTokenKey struct {
	store.TunnelRef
	cloudflareID, origin string
}

type connectorTokenEntry struct {
	token   string
	expires time.Time
}

func tokenKey(tunnel store.HostedTunnel) connectorTokenKey {
	return connectorTokenKey{TunnelRef: tunnel.TunnelRef, cloudflareID: tunnel.CloudflareID, origin: tunnel.Origin}
}

func (c *connectorTokens) get(tunnel store.HostedTunnel, now time.Time) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry := c.entries[tokenKey(tunnel)]
	if !now.Before(entry.expires) {
		return ""
	}
	return entry.token
}

func (c *connectorTokens) put(tunnel store.HostedTunnel, token string, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[connectorTokenKey]connectorTokenEntry)
	}
	maps.DeleteFunc(c.entries, func(_ connectorTokenKey, entry connectorTokenEntry) bool {
		return !now.Before(entry.expires)
	})
	c.entries[tokenKey(tunnel)] = connectorTokenEntry{token: token, expires: now.Add(connectorTokenAge)}
}
