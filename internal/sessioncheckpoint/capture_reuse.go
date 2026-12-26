package sessioncheckpoint

import (
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/fileutil"
)

// Retain one complete tree per checkout. A cache miss always uses the private index.
type capturedTrees struct {
	mu     sync.Mutex
	recent map[string]capturedTree
}

type capturedTree struct {
	oid   string
	index [sha256.Size]byte
}

func (trees *capturedTrees) remember(dir string, tree capturedTree) {
	trees.mu.Lock()
	defer trees.mu.Unlock()
	if trees.recent == nil {
		trees.recent = make(map[string]capturedTree)
	}
	const capacity = 128
	if len(trees.recent) >= capacity {
		for key := range trees.recent {
			delete(trees.recent, key)
			break
		}
	}
	trees.recent[dir] = tree
}

// Compare the full index that writeTree would build. Git status alone misses edits
// to already dirty files. Verify each such file by mode, size and original bytes.
func (trees *capturedTrees) reuse(ctx context.Context, c *checkout, files inventory) string {
	trees.mu.Lock()
	last, ok := trees.recent[c.shadow.dir]
	trees.mu.Unlock()
	if !ok {
		return ""
	}
	root, err := os.OpenRoot(c.source.dir)
	if err != nil {
		return ""
	}
	same := files.matchesIndex(ctx, root, last)
	if root.Close() != nil || !same || !c.shadow.hasTree(ctx, last.oid) {
		return ""
	}
	return last.oid
}

func (files inventory) matchesIndex(ctx context.Context, root *os.Root, last capturedTree) bool {
	taken := time.Now()
	index := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(files.entries)) {
		if ctx.Err() != nil {
			return false
		}
		entry := files.entries[name]
		if entry.oid == "" {
			local := filepath.FromSlash(name)
			info, err := root.Lstat(local)
			if err != nil || !info.Mode().IsRegular() || gitMode(info) != entry.mode {
				return false
			}
			_, changed := fileutil.ChangeIdentity(info)
			if !fileutil.SettledBefore(changed, taken) {
				return false
			}
			if maxBytes := files.copyLimits[name]; maxBytes > 0 && info.Size() > maxBytes {
				return false
			}
			entry, err = workingEntry(ctx, root, local, len(last.oid))
			if err != nil || entry.oid == "" {
				return false
			}
			after, err := root.Lstat(local)
			if err != nil || !os.SameFile(info, after) {
				return false
			}
			if _, current := fileutil.ChangeIdentity(after); !changed.Equal(current) {
				return false
			}
		}
		fmt.Fprintf(index, "%s %s\t%s\x00", entry.mode, entry.oid, name)
	}
	return [sha256.Size]byte(index.Sum(nil)) == last.index
}
