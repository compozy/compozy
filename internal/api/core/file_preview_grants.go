package core

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"maps"
	"path"
	"strconv"
	"sync"
	"time"

	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/projectfiles"
)

const (
	filePreviewTTL        = time.Hour
	filePreviewMaxGrants  = 256
	filePreviewTokenBytes = 32
	// filePreviewMaxFiles bounds the files whose changes one grant reports. A page loads its own
	// markup, styles and scripts first, so files above the limit stay untracked instead of evicting them.
	filePreviewMaxFiles = 256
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
	// Its folder never changes, because a page that already runs holds the token.
	target    string
	expiresAt time.Time
	// revision starts at the creation time, so a later grant of the same page never repeats a value.
	revision int64
	// files holds the last reported facts of each path that the page asked for. Only the store
	// reads it, under its lock.
	files map[string]projectfiles.FileFacts
}

// filePreviewGrants is the in-memory set of live preview capabilities. It is safe for concurrent use.
type filePreviewGrants struct {
	now func() time.Time

	mu      sync.Mutex
	byToken map[string]*filePreviewGrant
	tokens  map[filePreviewKey]string
}

func newFilePreviewGrants(now func() time.Time) *filePreviewGrants {
	return &filePreviewGrants{
		now:     now,
		byToken: make(map[string]*filePreviewGrant),
		tokens:  make(map[filePreviewKey]string),
	}
}

// filePreviewIssue is one granted request. files is a copy of what the grant tracks, for refresh.
type filePreviewIssue struct {
	token     string
	expiresAt time.Time
	files     map[string]projectfiles.FileFacts
}

// issue renews the live grant of an equal request or creates one, evicting the oldest at the cap. It
// replaces a grant whose entry now resolves to another folder.
func (g *filePreviewGrants) issue(
	scope profilepkg.ReadScope, root projectfiles.Root, entry string, facts projectfiles.FileFacts,
) (filePreviewIssue, error) {
	key := filePreviewKey{
		scope: scope, kind: root.Kind, workspaceID: root.WorkspaceID, worktreeID: root.WorktreeID,
		rootPath: root.AbsPath, entry: entry,
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	g.dropExpired(now)
	token, live := g.tokens[key]
	if live && path.Dir(g.byToken[token].target) != path.Dir(facts.ResolvedPath) {
		g.drop(token, key)
		live = false
	}
	if !live {
		raw := make([]byte, filePreviewTokenBytes)
		if _, err := rand.Read(raw); err != nil {
			return filePreviewIssue{}, fmt.Errorf("api: create file preview token: %w", err)
		}
		token = base64.RawURLEncoding.EncodeToString(raw)
		for len(g.byToken) >= filePreviewMaxGrants {
			g.dropOldest()
		}
		g.byToken[token] = &filePreviewGrant{
			key: key, revision: now.UnixNano(), files: map[string]projectfiles.FileFacts{entry: facts},
		}
		g.tokens[key] = token
	}
	grant := g.byToken[token]
	grant.root, grant.target, grant.expiresAt = root, facts.ResolvedPath, now.Add(filePreviewTTL)
	return filePreviewIssue{token: token, expiresAt: grant.expiresAt, files: maps.Clone(grant.files)}, nil
}

// record stores the state in which the page got a file. Zero facts mean that the file was missing.
func (g *filePreviewGrants) record(token, name string, facts projectfiles.FileFacts) {
	g.mu.Lock()
	defer g.mu.Unlock()
	grant, ok := g.byToken[token]
	if !ok {
		return
	}
	known, tracked := grant.files[name]
	switch {
	case tracked && known != facts:
		// Another view of the page can still hold the earlier state.
		grant.files[name] = facts
		grant.revision++
	case !tracked && len(grant.files) < filePreviewMaxFiles:
		grant.files[name] = facts
	}
}

// refresh moves the revision once when current differs from the facts that known holds, and returns
// it. It skips a file whose facts moved after known was copied: that change is already reported.
func (g *filePreviewGrants) refresh(token string, known, current map[string]projectfiles.FileFacts) (string, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	grant, ok := g.byToken[token]
	if !ok {
		return "", false
	}
	changed := false
	for name, facts := range current {
		if facts != known[name] && grant.files[name] == known[name] {
			grant.files[name] = facts
			changed = true
		}
	}
	if changed {
		grant.revision++
	}
	return strconv.FormatInt(grant.revision, 36), true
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
	return *grant, true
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
	var found *filePreviewGrant
	for token, grant := range g.byToken {
		if oldest == "" || grant.expiresAt.Before(found.expiresAt) {
			oldest, found = token, grant
		}
	}
	g.drop(oldest, found.key)
}
