package session

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// ListForWorkspace hydrates sessions in the requested workspace and profile scope.
func (m *Manager) ListForWorkspace(ctx context.Context, workspaceID string, scope store.ReadScope) ([]*Info, error) {
	if ctx == nil {
		return nil, errors.New("session: list context is required")
	}
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		return nil, errors.New("session: workspace id is required")
	}
	if m.sessionCatalog == nil {
		return nil, errors.New("session: session catalog is required")
	}
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	stored, err := m.sessionCatalog.ListSessions(ctx, store.SessionListQuery{
		ReadScope: scope, WorkspaceID: workspaceID, Archive: store.SessionArchiveInclude, ExcludeReplaced: true,
	})
	if err != nil {
		return nil, fmt.Errorf("session: list workspace catalog: %w", err)
	}
	rows := make(sessionInventory, len(stored))
	for index := range stored {
		row := &stored[index]
		if row.SessionType != string(SessionTypeTriage) && scope.Matches(row.ProfileID) {
			rows[row.ID] = row
		}
	}
	activeByID := make(map[string]*Info)
	for _, target := range m.activeSessions() {
		target.mu.RLock()
		if target.replacedBySessionID != "" || target.WorkspaceID != workspaceID ||
			!scope.Matches(target.ProfileID) || target.Type == SessionTypeTriage {
			// A move can update the live owner between the catalog read and this snapshot.
			delete(rows, target.ID)
			target.mu.RUnlock()
			continue
		}
		info := target.infoLocked()
		target.mu.RUnlock()
		m.projectPendingSessionStart(info)
		activeByID[info.ID] = info
	}
	ids := make([]string, 0, len(rows))
	for id := range rows {
		ids = append(ids, id)
	}
	infos, err := m.mergePersistedSessionInfos(ctx, ids, activeByID, rows)
	if err != nil {
		return nil, err
	}
	return m.visibleWorkspaceSessions(ctx, workspaceID, scope, infos)
}

func (m *Manager) visibleWorkspaceSessions(
	ctx context.Context, workspaceID string, scope store.ReadScope, infos []*Info,
) ([]*Info, error) {
	// Hydration already proved the owner of each persisted row. Keep hidden parents
	// in the ancestry index until all public sessions have been classified.
	parents := make(map[sideFamilyKey]sideFamilyEntry, len(infos))
	for _, info := range infos {
		if info.WorkspaceID == workspaceID {
			parents[sideFamilyKey{info.ProfileID, info.ID}] = sideFamilyEntry{lineage: info.Lineage}
		}
	}
	visible := infos[:0]
	for _, info := range infos {
		if !isPublicSessionCatalogInfo(info) || info.WorkspaceID != workspaceID || !scope.Matches(info.ProfileID) {
			continue
		}
		hidden, err := m.sideFamilyMembershipIn(ctx, info.ID, info.WorkspaceID, info.ProfileID, info.Lineage, parents)
		if err != nil {
			return nil, fmt.Errorf("session: list workspace ancestry: %w", err)
		}
		if !hidden {
			visible = append(visible, info)
		}
	}
	return visible, nil
}

// WorkspaceResolver supplies runtime snapshots and inexpensive persisted registrations.
type WorkspaceResolver interface {
	workspacepkg.RuntimeResolver
	Get(context.Context, string) (workspacepkg.Workspace, error)
}

func (m *Manager) resolveWorkspaceRoot(ctx context.Context, workspaceID string) (string, error) {
	if ctx == nil {
		return "", nil
	}
	if strings.TrimSpace(workspaceID) == "" || m.workspace == nil {
		return "", nil
	}

	resolved, err := m.workspace.Get(ctx, workspaceID)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(resolved.RootDir), nil
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}
