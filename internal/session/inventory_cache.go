package session

import (
	"container/list"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
)

const (
	// defaultMetadataCacheMaxEntries caps retained inventory metadata entries so large
	// historical session directories never pin hundreds of megabytes of live heap.
	defaultMetadataCacheMaxEntries = 1024
	// defaultStatusMetaCacheMaxEntries caps compact status-only metadata summaries.
	defaultStatusMetaCacheMaxEntries = 8192
	// statusSummaryCacheTTL bounds how long durable status counts are reused without
	// re-scanning all session directories when no Manager mutation or dir change occurred.
	statusSummaryCacheTTL = 5 * time.Second
)

type cachedStatusSummary struct {
	valid        bool
	generation   uint64
	dirIdentity  metaFileIdentity
	dirMissing   bool
	liveIDs      []string
	pendingCount int
	computedAt   time.Time
	durable      store.SessionStatusSummary
}

type cachedSessionMetadata struct {
	file metaFileIdentity
	meta store.SessionMeta
	elem *list.Element
}

// cachedStatusMeta holds only the scalar metadata fields needed by StatusSummary,
// avoiding full SessionMeta retention and copy overhead during status polling.
type cachedStatusMeta struct {
	file                   metaFileIdentity
	state                  State
	profileID              string
	workspaceID            string
	dbWorkspaceID          string
	creationProfileRef     string
	policySpecDigest       string
	creationDigest         string
	stopVerificationFailed bool
	failureKind            store.FailureKind
	stalled                bool
	activePrompt           bool
	providerAuthRecovery   bool
}

func (m *Manager) metadataCacheLimit() int {
	if m.metadataCacheMaxEntries > 0 {
		return m.metadataCacheMaxEntries
	}
	return defaultMetadataCacheMaxEntries
}

func (m *Manager) statusMetaCacheLimit() int {
	if m.statusMetaCacheMaxEntries > 0 {
		return m.statusMetaCacheMaxEntries
	}
	return defaultStatusMetaCacheMaxEntries
}

// compactInventoryMetadata drops heavy fields that inventory hydration never reads
// so cached entries retain minimal heap and GC pointer graph.
func compactInventoryMetadata(meta *store.SessionMeta) store.SessionMeta {
	if meta == nil {
		return store.SessionMeta{}
	}
	out := *meta
	out.CreationOptions = nil
	out.ImportedContext = nil
	out.RestartBoundary = nil
	out.AcceptedRoute = nil
	out.WorktreeTransition = nil
	out.CompletedProfileMove = nil
	out.SetPendingResumeReplay("")
	// File restore needs the original binding even when only the creation profile has a CWD.
	out.SetCWD(deriveSourceCWD(meta))
	out.SetEffectiveProviderAuthMode("")
	if out.State == string(StateStopped) {
		out.SessionAdvertisedCommandState = nil
	}
	if cp := out.CreationProfile; cp != nil {
		workspaceID := ""
		if strings.TrimSpace(out.WorkspaceID) == "" {
			workspaceID = cp.WorkspaceID
		}
		if cp.RuntimeMode != "" || workspaceID != "" {
			out.CreationProfile = &store.SessionCreationProfile{
				RuntimeMode: cp.RuntimeMode,
				WorkspaceID: workspaceID,
			}
		} else {
			out.CreationProfile = nil
		}
	}
	return out
}

func extractStatusMeta(file metaFileIdentity, meta *store.SessionMeta) cachedStatusMeta {
	wsID := strings.TrimSpace(meta.WorkspaceID)
	dbWorkspaceID := wsID
	if dbWorkspaceID == "" && meta.CreationProfile != nil {
		dbWorkspaceID = strings.TrimSpace(meta.CreationProfile.WorkspaceID)
	}
	var failureKind store.FailureKind
	if meta.Failure != nil {
		failureKind = store.FailureKind(strings.TrimSpace(string(meta.Failure.Kind)))
	}
	stalled := meta.Liveness != nil &&
		strings.TrimSpace(meta.Liveness.StallState) == store.SessionStallStateDetected
	activePrompt := meta.Liveness != nil &&
		meta.Liveness.Activity != nil &&
		strings.TrimSpace(meta.Liveness.Activity.TurnID) != ""
	providerAuthRecovery := meta.SessionRuntimeDetails != nil &&
		meta.RuntimeRecovery != nil &&
		meta.RuntimeRecovery.Reason == store.SessionRuntimeRecoveryProviderAuth
	return cachedStatusMeta{
		file:                   file,
		state:                  State(meta.State),
		profileID:              meta.ProfileID,
		workspaceID:            wsID,
		dbWorkspaceID:          dbWorkspaceID,
		creationProfileRef:     meta.CreationProfileRef,
		policySpecDigest:       meta.PolicySpecDigest,
		creationDigest:         meta.CreationDigest,
		stopVerificationFailed: meta.StopVerificationFailed,
		failureKind:            failureKind,
		stalled:                stalled,
		activePrompt:           activePrompt,
		providerAuthRecovery:   providerAuthRecovery,
	}
}

func (m *Manager) lookupInventoryMetadataLocked(id string, observed metaFileIdentity) (store.SessionMeta, bool) {
	cached, found := m.metadataCache[id]
	if !found {
		return store.SessionMeta{}, false
	}
	if cached.file.equal(observed) {
		if cached.elem != nil && m.metadataCacheOrder != nil {
			m.metadataCacheOrder.MoveToFront(cached.elem)
		}
		return cached.meta, true
	}
	m.deleteInventoryMetadataLocked(id)
	return store.SessionMeta{}, false
}

func (m *Manager) storeInventoryMetadataLocked(id string, observed metaFileIdentity, meta *store.SessionMeta) {
	if meta == nil {
		return
	}
	if m.metadataCache == nil {
		m.metadataCache = make(map[string]cachedSessionMetadata)
	}
	if m.metadataCacheOrder == nil {
		m.metadataCacheOrder = list.New()
	}
	if existing, ok := m.metadataCache[id]; ok {
		existing.file = observed
		existing.meta = *meta
		if existing.elem != nil {
			m.metadataCacheOrder.MoveToFront(existing.elem)
		} else {
			existing.elem = m.metadataCacheOrder.PushFront(id)
		}
		m.metadataCache[id] = existing
		return
	}
	elem := m.metadataCacheOrder.PushFront(id)
	m.metadataCache[id] = cachedSessionMetadata{file: observed, meta: *meta, elem: elem}
	limit := m.metadataCacheLimit()
	for len(m.metadataCache) > limit {
		oldest := m.metadataCacheOrder.Back()
		if oldest == nil {
			break
		}
		m.metadataCacheOrder.Remove(oldest)
		if key, ok := oldest.Value.(string); ok {
			delete(m.metadataCache, key)
		}
	}
}

func (m *Manager) deleteInventoryMetadataLocked(id string) {
	if cached, ok := m.metadataCache[id]; ok {
		if cached.elem != nil && m.metadataCacheOrder != nil {
			m.metadataCacheOrder.Remove(cached.elem)
		}
		delete(m.metadataCache, id)
	}
}

func (m *Manager) storeStatusMeta(id string, generation uint64, entry cachedStatusMeta) {
	m.statusMetaCacheMu.Lock()
	defer m.statusMetaCacheMu.Unlock()
	if m.statusMetaCacheGen != generation {
		return
	}
	if m.statusMetaCache == nil {
		m.statusMetaCache = make(map[string]cachedStatusMeta)
	}
	if _, exists := m.statusMetaCache[id]; !exists && len(m.statusMetaCache) >= m.statusMetaCacheLimit() {
		// Evict one existing entry to keep the map strictly bounded.
		for victim := range m.statusMetaCache {
			delete(m.statusMetaCache, victim)
			break
		}
	}
	m.statusMetaCache[id] = entry
}

func (m *Manager) readStatusMetadata(id string) (cachedStatusMeta, error) {
	target, err := normalizeStoredSessionID(id)
	if err != nil {
		return cachedStatusMeta{}, err
	}
	path := store.SessionMetaFile(filepath.Join(m.homePaths.SessionsDir, target))
	observed, err := statMetaFileIdentity(path)
	if err != nil {
		m.forgetInventoryMetadata(target)
		if errors.Is(err, os.ErrNotExist) {
			return cachedStatusMeta{}, fmt.Errorf("%w: %s", ErrSessionNotFound, target)
		}
		return cachedStatusMeta{}, err
	}

	m.statusMetaCacheMu.RLock()
	cached, found := m.statusMetaCache[target]
	generation := m.statusMetaCacheGen
	m.statusMetaCacheMu.RUnlock()
	if found && cached.file.equal(observed) {
		return cached, nil
	}
	if found {
		m.statusMetaCacheMu.Lock()
		if current, still := m.statusMetaCache[target]; still && !current.file.equal(observed) {
			delete(m.statusMetaCache, target)
		}
		generation = m.statusMetaCacheGen
		m.statusMetaCacheMu.Unlock()
	}

	// Reuse a warm inventory metadata entry if already present without reading disk again.
	m.metadataCacheMu.Lock()
	if invMeta, ok := m.lookupInventoryMetadataLocked(target, observed); ok {
		m.metadataCacheMu.Unlock()
		entry := extractStatusMeta(observed, &invMeta)
		m.storeStatusMeta(target, generation, entry)
		return entry, nil
	}
	m.metadataCacheMu.Unlock()

	reader := m.readSessionMeta
	if reader == nil {
		reader = store.ReadSessionMeta
	}
	meta, err := reader(path)
	if err != nil {
		return cachedStatusMeta{}, err
	}
	if meta.ID != target {
		return cachedStatusMeta{}, fmt.Errorf("%w: metadata identity does not match %q", ErrSessionNotFound, target)
	}
	entry := extractStatusMeta(observed, &meta)
	after, err := statMetaFileIdentity(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cachedStatusMeta{}, fmt.Errorf("%w: %s", ErrSessionNotFound, target)
		}
		return cachedStatusMeta{}, err
	}
	if observed.equal(after) {
		m.storeStatusMeta(target, generation, entry)
	}
	return entry, nil
}

func (m *Manager) pruneStatusMetaCache(ids []string) {
	m.statusMetaCacheMu.RLock()
	cacheLen := len(m.statusMetaCache)
	m.statusMetaCacheMu.RUnlock()
	if cacheLen == 0 || cacheLen <= len(ids) {
		return
	}
	present := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		present[id] = struct{}{}
	}
	m.statusMetaCacheMu.Lock()
	defer m.statusMetaCacheMu.Unlock()
	for id := range m.statusMetaCache {
		if _, exists := present[id]; !exists {
			delete(m.statusMetaCache, id)
		}
	}
}
