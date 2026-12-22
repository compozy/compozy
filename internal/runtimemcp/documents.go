package runtimemcp

import (
	"os"
	"path/filepath"
	"sync"
	"time"
	"weak"

	"github.com/compozy/compozy/internal/filesnap"
	"github.com/compozy/compozy/internal/fileutil"
)

const documentCacheLimit = 256

// documentSettleTime exceeds the kernel clock tick, so a later write always gets a different stamp.
const documentSettleTime = 20 * time.Millisecond

// document boxes one decoded configuration file. Readers must not mutate its value.
type document struct{ value any }

type cachedDocument struct {
	stamp    filesnap.Snapshot
	document weak.Pointer[document]
}

// documentCache shares a decoded file between contexts that read the same file revision.
// Entries are weak. Each reader holds the documents that it loaded until its read ends. After that,
// an entry serves later reads only until the next garbage collection, which frees the decoded file.
type documentCache struct {
	mu      sync.Mutex
	entries map[string]cachedDocument
}

// lookup returns the decoded file only when the path still resolves to the exact revision that was read.
func (c *documentCache) lookup(path string) (*document, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.Lock()
	cached, found := c.entries[path]
	c.mu.Unlock()
	if !found {
		return nil, false
	}
	value := cached.document.Value()
	if value == nil {
		return nil, false
	}
	stamp, err := runtimeFileStamp(path)
	if err != nil || !cached.stamp.Equal(stamp) {
		return nil, false
	}
	return value, true
}

func (c *documentCache) store(path string, stamp filesnap.Snapshot, value *document) {
	if c == nil || !stamp.Reusable() || time.Since(stamp.ModTime) < documentSettleTime {
		return
	}
	// A file that changed while it was read has no single revision to share.
	if after, err := runtimeFileStamp(path); err != nil || !stamp.Equal(after) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.entries[path]; !exists && len(c.entries) >= documentCacheLimit {
		clear(c.entries)
	}
	if c.entries == nil {
		c.entries = make(map[string]cachedDocument)
	}
	c.entries[path] = cachedDocument{stamp: stamp, document: weak.Make(value)}
}

func runtimeFileStamp(path string) (filesnap.Snapshot, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return filesnap.Snapshot{}, err
	}
	info, err := os.Lstat(resolved)
	if err != nil {
		return filesnap.Snapshot{}, err
	}
	return filesnap.FromInfo(resolved, info), nil
}

func readRuntimeFile(path string) ([]byte, error) {
	data, _, err := readStampedRuntimeFile(path)
	return data, err
}

// readStampedRuntimeFile returns the content with the metadata of the same open file.
func readStampedRuntimeFile(path string) ([]byte, os.FileInfo, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, nil, err
	}
	return fileutil.ReadRegularFile(resolved, maxFileBytes)
}
