package config

import (
	"bytes"
	"context"
	"errors"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/compozy/compozy/internal/filesnap"
)

const (
	maxConfigLoadCacheEntries = 256
	maxMCPJSONCacheEntries    = 256
)

type cachedFileState struct {
	path   string
	exists bool
	snap   filesnap.Snapshot
}

func captureRegularFileState(path string) (cachedFileState, bool) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return cachedFileState{}, false
	}
	info, err := os.Lstat(trimmed)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cachedFileState{path: trimmed, exists: false}, true
		}
		return cachedFileState{}, false
	}
	if !info.Mode().IsRegular() {
		return cachedFileState{}, false
	}
	snap := filesnap.FromInfo(trimmed, info)
	if !snap.Reusable() {
		return cachedFileState{}, false
	}
	return cachedFileState{path: trimmed, exists: true, snap: snap}, true
}

func (s cachedFileState) matches() bool {
	info, err := os.Lstat(s.path)
	if !s.exists {
		return errors.Is(err, os.ErrNotExist)
	}
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	return s.snap.Equal(filesnap.FromInfo(s.path, info))
}

type observedEnvVar struct {
	key     string
	value   string
	present bool
}

type envRecorder struct {
	mu       sync.Mutex
	seen     map[string]struct{}
	observed []observedEnvVar
}

const windowsGOOS = "windows"

func newEnvRecorder() *envRecorder {
	r := &envRecorder{
		seen: make(map[string]struct{}, 16),
	}
	// Record ambient process variables read directly outside the lookup callback.
	r.lookup("HOME")
	r.lookup("TZ")
	if runtime.GOOS == windowsGOOS {
		r.lookup("USERPROFILE")
	}
	return r
}

func (r *envRecorder) lookup(key string) (string, bool) {
	value, ok := os.LookupEnv(key)
	r.mu.Lock()
	if _, exists := r.seen[key]; !exists {
		r.seen[key] = struct{}{}
		r.observed = append(r.observed, observedEnvVar{
			key:     key,
			value:   value,
			present: ok,
		})
	}
	r.mu.Unlock()
	return value, ok
}

func (r *envRecorder) snapshot() []observedEnvVar {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.observed)
}

type configLoadCacheKey struct {
	homePaths                 HomePaths
	workspaceRoot             string
	profileName               string
	skipWorkspaceOverlayFiles bool
	skipValidate              bool
	skipDotEnv                bool
	// allowPendingProviderDefault marks the relaxed load that keeps a disabled default
	// provider. It never shares a cache entry with a strict load: the same file must
	// pass or fail the same way on every read.
	allowPendingProviderDefault bool
}

// servesProfileLayer reports whether the key names a profile whose config layer must exist.
//
// A profile layer lives in the profile's directory. When that directory is absent the load
// produces the global-only view, which is indistinguishable from a profile that declares
// nothing — so the cache must neither store nor serve it. Otherwise a read that lands in the
// window between a rename's database update and its filesystem move would keep serving the
// global settings after the rename completed.
//
// The presence check is I/O, so the caller's context owns it.
func (k *configLoadCacheKey) servesProfileLayer(ctx context.Context) bool {
	trimmed := strings.TrimSpace(k.profileName)
	if trimmed == "" {
		return true
	}
	return ProfileLayerPresent(ctx, k.homePaths, trimmed)
}

type configLoadCacheEntry struct {
	files       []cachedFileState
	envObserved []observedEnvVar
	cfg         Config
	accessSeq   atomic.Uint64
}

func (e *configLoadCacheEntry) matches() bool {
	for _, ev := range e.envObserved {
		val, ok := os.LookupEnv(ev.key)
		if ok != ev.present || val != ev.value {
			return false
		}
	}
	for _, f := range e.files {
		if !f.matches() {
			return false
		}
	}
	return true
}

type configLoadCache struct {
	mu      sync.RWMutex
	entries map[configLoadCacheKey]*configLoadCacheEntry
	seq     atomic.Uint64
}

var defaultConfigLoadCache = &configLoadCache{
	entries: make(map[configLoadCacheKey]*configLoadCacheEntry),
}

// get returns the cached snapshot of one key.
//
// The entry point predates the context-aware loaders and carries no context of its own, so
// it is the compatibility boundary that owns the context of this read. A caller that owns a
// request must use getWithContext so the profile-presence check stops with it.
func (c *configLoadCache) get(key *configLoadCacheKey) (Config, bool) {
	return c.getWithContext(context.Background(), key)
}

// getWithContext returns the cached snapshot of one key and honors the caller's context
// while it checks that the profile layer still exists.
func (c *configLoadCache) getWithContext(ctx context.Context, key *configLoadCacheKey) (Config, bool) {
	c.mu.RLock()
	entry := c.entries[*key]
	c.mu.RUnlock()
	if entry == nil || !entry.matches() {
		return Config{}, false
	}
	if !key.servesProfileLayer(ctx) {
		return Config{}, false
	}
	entry.accessSeq.Store(c.seq.Add(1))
	return CloneConfig(&entry.cfg), true
}

func (c *configLoadCache) getSkills(ctx context.Context, key *configLoadCacheKey) (SkillsConfig, bool) {
	c.mu.RLock()
	entry := c.entries[*key]
	c.mu.RUnlock()
	if entry == nil || !entry.matches() {
		return SkillsConfig{}, false
	}
	if !key.servesProfileLayer(ctx) {
		return SkillsConfig{}, false
	}
	entry.accessSeq.Store(c.seq.Add(1))
	return cloneSkillsConfig(entry.cfg.Skills), true
}

// LoadSkillsForHome returns only the Skills section of the effective global config,
// avoiding a full Config deep-clone on cache hits in workspace scanning hot paths.
//
// The entry point predates the context-aware loaders and carries no context of its own, so
// it is the compatibility boundary that owns the context of this read.
func LoadSkillsForHome(homePaths HomePaths) (SkillsConfig, error) {
	ctx := context.Background()
	key := &configLoadCacheKey{homePaths: homePaths}
	if cached, ok := defaultConfigLoadCache.getSkills(ctx, key); ok {
		return cached, nil
	}
	cfg, err := LoadForHome(homePaths)
	if err != nil {
		return SkillsConfig{}, err
	}
	return cfg.Skills, nil
}

func cloneSkillsConfig(src SkillsConfig) SkillsConfig {
	cloned := src
	cloned.Sources = slices.Clone(src.Sources)
	cloned.CustomSources = slices.Clone(src.CustomSources)
	cloned.DisabledSkills = slices.Clone(src.DisabledSkills)
	cloned.AllowedMarketplaceHooks = slices.Clone(src.AllowedMarketplaceHooks)
	return cloned
}

func allCachedFilesMatch(files []cachedFileState) bool {
	for _, f := range files {
		if !f.matches() {
			return false
		}
	}
	return true
}

func (c *configLoadCache) put(
	key *configLoadCacheKey,
	files []cachedFileState,
	envObserved []observedEnvVar,
	cfg *Config,
) {
	entry := &configLoadCacheEntry{
		files:       files,
		envObserved: envObserved,
		cfg:         CloneConfig(cfg),
	}
	// The sink belongs to one caller. Each hit attaches the sink of its own caller.
	entry.cfg.WindowManager.retiredKeyWarning = nil
	entry.accessSeq.Store(c.seq.Add(1))

	c.mu.Lock()
	if _, exists := c.entries[*key]; !exists && len(c.entries) >= maxConfigLoadCacheEntries {
		c.evictOldestLocked()
	}
	c.entries[*key] = entry
	c.mu.Unlock()
}

func (c *configLoadCache) evictOldestLocked() {
	var oldestKey configLoadCacheKey
	var oldestSeq uint64
	first := true
	for k, e := range c.entries {
		seq := e.accessSeq.Load()
		if first || seq < oldestSeq {
			first = false
			oldestKey = k
			oldestSeq = seq
		}
	}
	if !first {
		delete(c.entries, oldestKey)
	}
}

func captureConfigLoadFiles(
	ctx context.Context,
	homePaths HomePaths,
	workspaceRoot string,
	profileName string,
	skipWorkspaceOverlayFiles bool,
	skipDotEnv bool,
	preloadedDotEnv preloadedDotEnvState,
) ([]cachedFileState, bool) {
	paths := make([]string, 0, 9)
	paths = append(paths, homePaths.ConfigFile, globalMCPJSONFile(homePaths))
	trimmedProfile := strings.TrimSpace(profileName)
	if trimmedProfile != "" {
		// A profile whose layer directory does not exist owns no layer to apply. That is a
		// transient state — a rename updates the database before it moves the directory — and
		// the view it produces looks exactly like a profile that declares nothing. Caching
		// that view would keep serving the global settings after the rename completed, so a
		// load in that window stays uncacheable and the next read resolves the real layer.
		if !ProfileLayerPresent(ctx, homePaths, trimmedProfile) {
			return nil, false
		}
		paths = append(
			paths,
			profileConfigFile(homePaths, trimmedProfile),
			profileMCPJSONFile(homePaths, trimmedProfile),
		)
	}
	if !skipDotEnv && strings.TrimSpace(workspaceRoot) != "" && !preloadedDotEnv.present {
		paths = append(paths, WorkspaceDotEnvFile(workspaceRoot))
	}
	if !skipWorkspaceOverlayFiles && hasDistinctWorkspaceOverlay(homePaths, workspaceRoot) {
		paths = append(
			paths,
			workspaceConfigFile(workspaceRoot),
			workspaceMCPJSONFile(workspaceRoot),
		)
		if trimmedProfile != "" {
			paths = append(
				paths,
				workspaceProfileConfigFile(workspaceRoot, trimmedProfile),
				workspaceProfileMCPJSONFile(workspaceRoot, trimmedProfile),
			)
		}
	}
	states := make([]cachedFileState, 0, len(paths)+1)
	if preloadedDotEnv.present {
		if !preloadedDotEnv.cacheable {
			return nil, false
		}
		states = append(states, preloadedDotEnv.state)
	}
	for _, path := range paths {
		state, ok := captureRegularFileState(path)
		if !ok {
			return nil, false
		}
		states = append(states, state)
	}
	return states, true
}

type mcpJSONCacheEntry struct {
	state     cachedFileState
	servers   []MCPServer
	accessSeq atomic.Uint64
}

type mcpJSONCache struct {
	mu      sync.RWMutex
	entries map[string]*mcpJSONCacheEntry
	seq     atomic.Uint64
}

var defaultMCPJSONCache = &mcpJSONCache{
	entries: make(map[string]*mcpJSONCacheEntry),
}

func (c *mcpJSONCache) get(path string) ([]MCPServer, bool) {
	c.mu.RLock()
	entry := c.entries[path]
	c.mu.RUnlock()
	if entry == nil || !entry.state.matches() {
		return nil, false
	}
	entry.accessSeq.Store(c.seq.Add(1))
	return cloneMCPServers(entry.servers), true
}

func (c *mcpJSONCache) put(path string, state cachedFileState, servers []MCPServer) {
	entry := &mcpJSONCacheEntry{
		state:   state,
		servers: cloneMCPServers(servers),
	}
	entry.accessSeq.Store(c.seq.Add(1))

	c.mu.Lock()
	if _, exists := c.entries[path]; !exists && len(c.entries) >= maxMCPJSONCacheEntries {
		var oldestKey string
		var oldestSeq uint64
		first := true
		for k, e := range c.entries {
			seq := e.accessSeq.Load()
			if first || seq < oldestSeq {
				first = false
				oldestKey = k
				oldestSeq = seq
			}
		}
		if !first {
			delete(c.entries, oldestKey)
		}
	}
	c.entries[path] = entry
	c.mu.Unlock()
}

// bytesContainsAny reports whether contents contains any needle (or a TOML unicode escape).
func bytesContainsAny(contents []byte, needles ...[]byte) bool {
	for _, needle := range needles {
		if bytes.Contains(contents, needle) {
			return true
		}
	}
	return bytes.Contains(contents, tomlUnicodeEscapeLower) || bytes.Contains(contents, tomlUnicodeEscapeUpper)
}

var (
	tomlUnicodeEscapeLower = []byte(`\u`)
	tomlUnicodeEscapeUpper = []byte(`\U`)
)
