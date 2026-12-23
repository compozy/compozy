package core

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"sync"
	"time"

	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/projectfiles"
)

const (
	filePreviewTTL        = time.Hour
	filePreviewMaxGrants  = 256
	filePreviewTokenBytes = 32
)

// filePreviewKey identifies what one authorized request may preview, so a repeat renews its grant.
type filePreviewKey struct {
	scope       profilepkg.ReadScope
	kind        projectfiles.RootKind
	workspaceID string
	worktreeID  string
	rootPath    string
	entry       string
}

type filePreviewGrant struct {
	key  filePreviewKey
	root projectfiles.Root
	// target is the entry behind any symlink; confinement to the entry folder compares real paths.
	target    string
	expiresAt time.Time
}

// filePreviewGrants is the in-memory set of live preview capabilities. It is safe for concurrent use.
type filePreviewGrants struct {
	now func() time.Time

	mu      sync.Mutex
	byToken map[string]filePreviewGrant
	tokens  map[filePreviewKey]string
}

func newFilePreviewGrants(now func() time.Time) *filePreviewGrants {
	return &filePreviewGrants{
		now:     now,
		byToken: make(map[string]filePreviewGrant),
		tokens:  make(map[filePreviewKey]string),
	}
}

// issue renews the live grant of an equal request or creates one, evicting the oldest at the cap.
func (g *filePreviewGrants) issue(
	scope profilepkg.ReadScope, root projectfiles.Root, entry, target string,
) (string, time.Time, error) {
	key := filePreviewKey{
		scope: scope, kind: root.Kind, workspaceID: root.WorkspaceID, worktreeID: root.WorktreeID,
		rootPath: root.AbsPath, entry: entry,
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	g.dropExpired(now)
	token, live := g.tokens[key]
	if !live {
		raw := make([]byte, filePreviewTokenBytes)
		if _, err := rand.Read(raw); err != nil {
			return "", time.Time{}, fmt.Errorf("api: create file preview token: %w", err)
		}
		token = base64.RawURLEncoding.EncodeToString(raw)
		for len(g.byToken) >= filePreviewMaxGrants {
			g.dropOldest()
		}
	}
	grant := filePreviewGrant{key: key, root: root, target: target, expiresAt: now.Add(filePreviewTTL)}
	g.byToken[token], g.tokens[key] = grant, token
	return token, grant.expiresAt, nil
}

func (g *filePreviewGrants) lookup(token string) (filePreviewGrant, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	grant, ok := g.byToken[token]
	if !ok {
		return filePreviewGrant{}, false
	}
	if !g.now().Before(grant.expiresAt) {
		g.drop(token, grant.key)
		return filePreviewGrant{}, false
	}
	return grant, true
}

func (g *filePreviewGrants) revoke(token string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if grant, ok := g.byToken[token]; ok {
		g.drop(token, grant.key)
	}
}

func (g *filePreviewGrants) drop(token string, key filePreviewKey) {
	delete(g.byToken, token)
	delete(g.tokens, key)
}

func (g *filePreviewGrants) dropExpired(now time.Time) {
	for token, grant := range g.byToken {
		if !now.Before(grant.expiresAt) {
			g.drop(token, grant.key)
		}
	}
}

func (g *filePreviewGrants) dropOldest() {
	var oldest string
	var found filePreviewGrant
	for token, grant := range g.byToken {
		if oldest == "" || grant.expiresAt.Before(found.expiresAt) {
			oldest, found = token, grant
		}
	}
	g.drop(oldest, found.key)
}
