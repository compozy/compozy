package session

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/store"
)

const SessionNameMaxRunes = 64

// Rename changes the durable display name of a user session or a delegated subagent without altering
// its runtime lifecycle or transcript identity.
func (m *Manager) Rename(
	ctx context.Context,
	workspaceID string,
	sessionID string,
	name string,
) (*Info, error) {
	if m == nil {
		return nil, errors.New("session: manager is required")
	}
	if ctx == nil {
		return nil, errors.New("session: rename context is required")
	}
	workspaceID = strings.TrimSpace(workspaceID)
	target, err := normalizeStoredSessionID(sessionID)
	if err != nil {
		return nil, err
	}
	ctx, releaseMove, err := m.guardMove(ctx, target, moveMetadata)
	if err != nil {
		return nil, err
	}
	defer releaseMove()
	normalizedName, err := normalizeManualSessionName(name)
	if err != nil {
		return nil, err
	}
	ctx, unlock, err := m.lockConversationOperation(ctx, target)
	if err != nil {
		return nil, err
	}
	defer unlock()

	if active, ok := m.Get(target); ok {
		return m.renameActiveSession(ctx, active, workspaceID, normalizedName)
	}
	return m.renameInactiveSession(ctx, target, workspaceID, normalizedName)
}

func normalizeManualSessionName(name string) (string, error) {
	normalized := strings.Join(strings.Fields(name), " ")
	if normalized == "" {
		return "", fmt.Errorf("%w: session name is required", ErrValidation)
	}
	if utf8.RuneCountInString(normalized) > SessionNameMaxRunes {
		return "", fmt.Errorf(
			"%w: session name must be at most %d characters",
			ErrValidation,
			SessionNameMaxRunes,
		)
	}
	return normalized, nil
}

func validateManualSessionRename(
	workspaceID string, sessionType Type, expectedWorkspaceID string, lineage *store.SessionLineage,
) error {
	if strings.TrimSpace(workspaceID) != strings.TrimSpace(expectedWorkspaceID) {
		return ErrSessionNotFound
	}
	if normalizeSessionType(sessionType) != SessionTypeUser && !isSubagentLineage(lineage) {
		return fmt.Errorf("%w: managed sessions cannot be renamed", ErrValidation)
	}
	return nil
}

func (m *Manager) renameActiveSession(
	ctx context.Context,
	active *Session,
	workspaceID string,
	name string,
) (*Info, error) {
	active.persistMu.Lock()
	defer active.persistMu.Unlock()

	active.mu.Lock()
	if err := validateManualSessionRename(workspaceID, active.Type, active.WorkspaceID, active.Lineage); err != nil {
		active.mu.Unlock()
		return nil, err
	}
	if err := m.refuseReplacedSession(ctx, active.ID, false); err != nil {
		active.mu.Unlock()
		return nil, err
	}
	if active.Name == name && !isSubagentLineage(active.Lineage) {
		info := active.infoLocked()
		active.mu.Unlock()
		return info, nil
	}

	previousMeta := active.metaLocked()
	active.Name = name
	active.UpdatedAt = m.now()
	meta := active.metaLocked()
	info := active.infoLocked()
	persist := m.persistSessionIdentitySnapshot
	if hasSubagentRoster(info) {
		persist = m.persistSubagentRename
	}
	if err := persist(ctx, active.metaPath, &meta, info); err != nil {
		active.Name = previousMeta.Name
		active.UpdatedAt = previousMeta.UpdatedAt
		if rollbackErr := store.WriteSessionMeta(active.metaPath, &previousMeta); rollbackErr != nil {
			active.mu.Unlock()
			return nil, errors.Join(err, fmt.Errorf("session: roll back rename: %w", rollbackErr))
		}
		active.mu.Unlock()
		return nil, err
	}
	active.mu.Unlock()
	m.publishSessionRename(ctx, info)
	return info, nil
}

func (m *Manager) renameInactiveSession(
	ctx context.Context,
	target string,
	workspaceID string,
	name string,
) (*Info, error) {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()

	if active, ok := m.Get(target); ok {
		return m.renameActiveSession(ctx, active, workspaceID, name)
	}
	if m.isPending(target) {
		return nil, fmt.Errorf("%w: %s", ErrSessionNotActive, target)
	}
	meta, err := m.readMetaWithContext(ctx, target)
	if err != nil {
		return nil, err
	}
	if err := validateManualSessionRename(
		workspaceID,
		Type(meta.SessionType),
		meta.WorkspaceID,
		meta.Lineage,
	); err != nil {
		return nil, err
	}
	if err := m.refuseReplacedSession(ctx, target, false); err != nil {
		return nil, err
	}
	return m.renameStoredSession(ctx, &meta, name, meta.AgentName)
}

// renameStoredSession changes the name and the agent of a session without a live process in the metadata and the
// catalog. The caller holds lifecycleMu and read meta under it.
func (m *Manager) renameStoredSession(
	ctx context.Context, meta *store.SessionMeta, name, agent string,
) (*Info, error) {
	info := m.sessionInfoFromMeta(ctx, meta)
	if err := m.populateCatalogMetadata(ctx, info); err != nil {
		return nil, err
	}
	if hasSubagentRoster(info) {
		if err := m.hydrateSessionInfoAttention(ctx, info); err != nil {
			return nil, err
		}
	}
	agentChanged := meta.AgentName != agent
	if meta.Name == name && !agentChanged && !isSubagentLineage(meta.Lineage) {
		return info, nil
	}

	previousMeta := *meta
	meta.Name, meta.AgentName = name, agent
	meta.UpdatedAt = m.now()
	info.Name, info.AgentName = name, agent
	info.UpdatedAt = meta.UpdatedAt
	metaPath := store.SessionMetaFile(filepath.Join(m.homePaths.SessionsDir, meta.ID))
	err := m.persistInactiveRename(ctx, metaPath, meta, info)
	if err == nil && agentChanged && hasSubagentRoster(info) {
		err = m.persistSessionCatalogSnapshot(ctx, meta, info)
	}
	if err != nil {
		if rollbackErr := store.WriteSessionMeta(metaPath, &previousMeta); rollbackErr != nil {
			return nil, errors.Join(err, fmt.Errorf("session: roll back rename: %w", rollbackErr))
		}
		return nil, err
	}
	m.publishSessionRename(ctx, info)
	return info, nil
}

func (m *Manager) persistInactiveRename(ctx context.Context, path string, meta *store.SessionMeta, info *Info) error {
	if hasSubagentRoster(info) {
		return m.persistSubagentRename(ctx, path, meta, info)
	}
	if err := store.WriteSessionMeta(path, meta); err != nil {
		return fmt.Errorf("session: persist rename for %q: %w", meta.ID, err)
	}
	return m.persistSessionCatalogSnapshot(ctx, meta, info)
}

func (m *Manager) persistSubagentRename(ctx context.Context, path string, meta *store.SessionMeta, info *Info) error {
	renamer, ok := m.sessionCatalog.(interface {
		RenameSubagentSession(context.Context, string, string, string, time.Time) error
	})
	if !ok {
		return errors.New("session: subagent rename store is unavailable")
	}
	if err := store.WriteSessionMeta(path, meta); err != nil {
		return err
	}
	return renamer.RenameSubagentSession(ctx, info.WorkspaceID, info.ID, info.Name, info.UpdatedAt)
}

func hasSubagentRoster(info *Info) bool {
	return isSubagentLineage(info.Lineage) && !info.Lineage.RemoteSubagentRoot(info.ID)
}

func isSubagentLineage(lineage *store.SessionLineage) bool {
	return lineage != nil && lineage.SpawnRole == store.SubagentSpawnRole
}

func (m *Manager) publishSessionRename(ctx context.Context, info *Info) {
	event := sessionCatalogEventFromInfo(CatalogEventUpserted, info)
	event.NameChanged = event.Name == CatalogEventNameChanged
	m.publishSessionCatalogEvent(event)
	m.publishSubagentChildFields(ctx, info)
}
