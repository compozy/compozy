package daemon

import (
	"crypto/sha256"
	"encoding/binary"
	"hash"
	"slices"
	"sync"

	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

const scopeToolsCacheCapacity = 64

type scopeToolsCacheKey struct {
	snapshotID uint64
	hash       [sha256.Size]byte
}

type scopeToolsCacheEntry struct {
	normalizedTools  []string
	validatedToolIDs []toolspkg.ToolID
	toolsValid       bool
}

var (
	scopeToolsCacheMu sync.RWMutex
	scopeToolsCache   = make(map[scopeToolsCacheKey]*scopeToolsCacheEntry, scopeToolsCacheCapacity)
)

func lookupScopeToolsCache(key scopeToolsCacheKey) *scopeToolsCacheEntry {
	scopeToolsCacheMu.RLock()
	entry := scopeToolsCache[key]
	scopeToolsCacheMu.RUnlock()
	return entry
}

func storeScopeToolsCache(key scopeToolsCacheKey, entry *scopeToolsCacheEntry) {
	scopeToolsCacheMu.Lock()
	defer scopeToolsCacheMu.Unlock()
	if len(scopeToolsCache) >= scopeToolsCacheCapacity {
		clear(scopeToolsCache)
	}
	scopeToolsCache[key] = entry
}

func buildScopeToolsCacheEntry(normalizedTools []string) *scopeToolsCacheEntry {
	ids := make([]toolspkg.ToolID, 0, len(normalizedTools))
	valid := true
	for _, raw := range normalizedTools {
		id := toolspkg.ToolID(raw)
		if err := id.Validate(); err != nil {
			valid = false
			break
		}
		ids = append(ids, id)
	}
	if !valid {
		ids = nil
	}
	return &scopeToolsCacheEntry{
		normalizedTools:  normalizedTools,
		validatedToolIDs: ids,
		toolsValid:       valid,
	}
}

func writeHashLen(hasher hash.Hash, buf *[256]byte, n int) {
	if n < 0 {
		n = 0
	}
	binary.LittleEndian.PutUint64(buf[:8], uint64(n))
	_, _ = hasher.Write(buf[:8])
}

func writeHashString(hasher hash.Hash, buf *[256]byte, s string) {
	writeHashLen(hasher, buf, len(s))
	for s != "" {
		n := copy(buf[:], s)
		_, _ = hasher.Write(buf[:n])
		s = s[n:]
	}
}

func hashScopeToolsKey(
	root bool,
	policy store.SessionPermissionPolicy,
	names map[string]string,
) [sha256.Size]byte {
	hasher := sha256.New()
	var buf [256]byte
	if root {
		buf[0] = 1
	} else {
		buf[0] = 0
	}
	_, _ = hasher.Write(buf[:1])
	writeHashString(hasher, &buf, string(policy.ToolsMode))
	writeHashLen(hasher, &buf, len(policy.MCPServers))
	for _, s := range policy.MCPServers {
		writeHashString(hasher, &buf, s)
	}
	if policy.ToolsMode == store.PermissionList || !root {
		writeHashLen(hasher, &buf, len(policy.Tools))
		for _, t := range policy.Tools {
			writeHashString(hasher, &buf, t)
		}
	} else {
		writeHashLen(hasher, &buf, 0)
	}
	if len(names) == 0 {
		writeHashLen(hasher, &buf, 0)
	} else {
		keys := make([]string, 0, len(names))
		for k := range names {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		writeHashLen(hasher, &buf, len(keys))
		for _, k := range keys {
			writeHashString(hasher, &buf, k)
			writeHashString(hasher, &buf, names[k])
		}
	}
	var sum [sha256.Size]byte
	hasher.Sum(sum[:0])
	return sum
}
