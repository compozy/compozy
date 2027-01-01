package session

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	loggerpkg "github.com/compozy/compozy/internal/logger"
	"github.com/compozy/compozy/internal/store"
)

var errInventoryHydration = errors.New("session: hydrate inventory")

// sessionInventory owns row snapshots while hydration borrows them without copying.
type sessionInventory map[string]*store.SessionInfo

func (m *Manager) readSessionInventory(ctx context.Context) (sessionInventory, error) {
	if m.sessionCatalog == nil {
		return nil, nil
	}
	rows, err := m.sessionCatalog.ListSessions(ctx, store.SessionListQuery{
		ReadScope: store.ReadScope{AllProfiles: true}, Archive: store.SessionArchiveInclude,
	})
	if err != nil {
		return nil, fmt.Errorf("session: read inventory catalog: %w", err)
	}
	result := make(sessionInventory, len(rows))
	for index := range rows {
		row := &rows[index]
		result[row.ID] = row
	}
	return result, nil
}

func (m *Manager) readInventoryMetadata(id string) (store.SessionMeta, error) {
	target, err := normalizeStoredSessionID(id)
	if err != nil {
		return store.SessionMeta{}, err
	}
	path := store.SessionMetaFile(filepath.Join(m.homePaths.SessionsDir, target))
	observed, err := statMetaFileIdentity(path)
	if err != nil {
		m.forgetInventoryMetadata(target)
		if errors.Is(err, os.ErrNotExist) {
			return store.SessionMeta{}, fmt.Errorf("%w: %s", ErrSessionNotFound, target)
		}
		return store.SessionMeta{}, err
	}
	m.metadataCacheMu.Lock()
	if cached, found := m.lookupInventoryMetadataLocked(target, observed); found {
		m.metadataCacheMu.Unlock()
		return cached, nil
	}
	generation := m.metadataCacheGeneration
	m.metadataCacheMu.Unlock()
	m.statusMetaCacheMu.RLock()
	statusGeneration := m.statusMetaCacheGen
	m.statusMetaCacheMu.RUnlock()
	reader := m.readSessionMeta
	if reader == nil {
		reader = store.ReadSessionMeta
	}
	meta, err := reader(path)
	if err != nil {
		return meta, err
	}
	metaID, idErr := normalizeStoredSessionID(meta.ID)
	if idErr != nil || metaID != target {
		return store.SessionMeta{}, fmt.Errorf(
			"%w: %w: %q does not match directory %q",
			ErrSessionNotFound,
			errSessionMetaIdentityMismatch,
			meta.ID,
			target,
		)
	}
	statusEntry := extractStatusMeta(observed, &meta)
	compacted := compactInventoryMetadata(&meta)
	// Cache only stable files; atomic replacements must never inherit the previous identity.
	after, err := statMetaFileIdentity(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return store.SessionMeta{}, fmt.Errorf("%w: %s", ErrSessionNotFound, target)
		}
		return store.SessionMeta{}, err
	}
	if observed.equal(after) {
		m.metadataCacheMu.Lock()
		// An invalidation must also fence readers that already checked the file.
		if m.metadataCacheGeneration == generation {
			m.storeInventoryMetadataLocked(target, observed, &compacted)
		}
		m.metadataCacheMu.Unlock()
		m.storeStatusMeta(target, statusGeneration, statusEntry)
	}
	return compacted, nil
}

func (m *Manager) inventorySessionInfo(
	ctx context.Context, id string, rows sessionInventory, roots map[string]string,
) (*Info, error) {
	meta, err := m.readInventoryMetadata(id)
	if err != nil {
		return nil, err
	}
	if rows != nil && !m.isPending(id) {
		if err := rows[id].BindCatalogMetadata(ctx, m.creationStore, &meta); err != nil {
			return nil, err
		}
	}
	if rows == nil && !m.isPending(id) {
		if _, err := meta.DatabaseOwner(); err != nil {
			return nil, err
		}
	}
	info := sessionInfoFromMeta(&meta)
	if row, ok := rows[id]; ok {
		info.catalogQuotaWait = row.WaitingForQuota
		info.Restart = restartProjection(info, row.Interruption)
		info.InstanceID = row.InstanceID
		info.TranscriptEpoch = row.TranscriptEpoch
		// The archive time and the annotation live only in the catalog.
		info.ArchivedAt = cloneTimePointer(row.ArchivedAt)
		info.Annotation = row.Annotation
		if row.Attention != nil {
			applyAttentionToInfo(info, *row.Attention)
		} else if err := m.hydrateSessionInfoAttention(ctx, info); err != nil {
			return nil, errors.Join(errInventoryHydration, err)
		}
	} else {
		m.hydrateMetadataTranscriptEpoch(ctx, info)
		if err := m.hydrateSessionInfoAttention(ctx, info); err != nil {
			return nil, errors.Join(errInventoryHydration, err)
		}
	}
	if meta.WorkspaceID != "" {
		root, found := roots[meta.WorkspaceID]
		if !found {
			var err error
			root, err = m.resolveWorkspaceRoot(ctx, meta.WorkspaceID)
			if err != nil {
				m.logger.Log(
					ctx, loggerpkg.ErrorLevel(err, slog.LevelWarn),
					"session: resolve workspace root for metadata failed", "session_id", id, "error", err,
				)
			}
			roots[meta.WorkspaceID] = root
		}
		info.Workspace = root
	}

	return info, nil
}

// ListLive includes retained live sessions whose runtimes have not been rebound after restart.
// The spawn reaper calls it every few seconds, so it does not resolve the effective MCP servers.
func (m *Manager) ListLive(ctx context.Context) ([]*Info, error) {
	if ctx == nil {
		return nil, errors.New("session: live inventory context is required")
	}
	active := m.List()
	if m.sessionCatalog == nil {
		return active, nil
	}
	activeByID := make(map[string]*Info, len(active))
	for _, info := range active {
		activeByID[info.ID] = info
	}
	rows := make(sessionInventory)
	var ids []string
	for _, state := range []State{StateStarting, StateActive, StateStopping} {
		stored, err := m.sessionCatalog.ListSessions(ctx, store.SessionListQuery{
			ReadScope: store.ReadScope{AllProfiles: true}, State: string(state), Archive: store.SessionArchiveInclude,
		})
		if err != nil {
			return nil, fmt.Errorf("session: read live catalog: %w", err)
		}
		for index := range stored {
			row := &stored[index]
			if _, exists := rows[row.ID]; !exists {
				ids = append(ids, row.ID)
			}
			rows[row.ID] = row
		}
	}
	infos, err := m.mergeUndecoratedSessionInfos(ctx, ids, activeByID, rows)
	if err != nil {
		return nil, err
	}
	return sortSessionInfos(infos), nil
}

// listTriageInventory is ListAll narrowed to triage sessions: only catalog rows of the triage
// type and their metadata are read, so periodic sweeps do not hydrate the whole catalog.
func (m *Manager) listTriageInventory(ctx context.Context) ([]*Info, error) {
	if m.sessionCatalog == nil {
		return m.ListAll(ctx)
	}
	activeByID := make(map[string]*Info)
	for _, info := range m.List() {
		if info != nil && info.Type == SessionTypeTriage {
			activeByID[info.ID] = info
		}
	}
	stored, err := m.sessionCatalog.ListSessions(ctx, store.SessionListQuery{
		ReadScope: store.ReadScope{AllProfiles: true}, SessionType: string(SessionTypeTriage),
		Archive: store.SessionArchiveInclude,
	})
	if err != nil {
		return nil, fmt.Errorf("session: read triage catalog: %w", err)
	}
	ids := make([]string, 0, len(stored))
	rows := make(sessionInventory, len(stored))
	for index := range stored {
		row := &stored[index]
		ids = append(ids, row.ID)
		rows[row.ID] = row
	}
	return m.mergePersistedSessionInfos(ctx, ids, activeByID, rows)
}

// forgetInventoryMetadata drops a removed session from the metadata cache. Narrowed inventory
// reads never prune the whole cache, so removal must not wait for the next full ListAll.
func (m *Manager) forgetInventoryMetadata(id string) {
	m.metadataCacheMu.Lock()
	m.metadataCacheGeneration++
	m.deleteInventoryMetadataLocked(id)
	m.metadataCacheMu.Unlock()
	m.statusMetaCacheMu.Lock()
	m.statusMetaCacheGen++
	delete(m.statusMetaCache, id)
	m.statusMetaCacheMu.Unlock()
	m.statusSummaryGen.Add(1)
	m.forgetExtensionTurn(id)
	m.settledStatus.forget(id)
}

func (m *Manager) pruneMetadataCache(ids []string) {
	m.metadataCacheMu.Lock()
	if len(m.metadataCache) == 0 {
		m.metadataCacheMu.Unlock()
		return
	}
	if len(ids) == 0 {
		clear(m.metadataCache)
		if m.metadataCacheOrder != nil {
			m.metadataCacheOrder.Init()
		}
		m.metadataCacheMu.Unlock()
		return
	}
	m.metadataCacheMu.Unlock()

	present := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		present[id] = struct{}{}
	}
	m.metadataCacheMu.Lock()
	defer m.metadataCacheMu.Unlock()
	for id := range m.metadataCache {
		if _, exists := present[id]; !exists {
			m.deleteInventoryMetadataLocked(id)
		}
	}
}
