package session

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// ListForWorkspace hydrates only sessions belonging to one registered workspace.
func (m *Manager) ListForWorkspace(ctx context.Context, workspaceID string) ([]*Info, error) {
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
	activeByID := make(map[string]*Info)
	for _, target := range m.activeSessions() {
		target.mu.RLock()
		if target.WorkspaceID != workspaceID || target.Type == SessionTypeTriage {
			target.mu.RUnlock()
			continue
		}
		info := target.infoLocked()
		target.mu.RUnlock()
		m.projectPendingSessionStart(info)
		activeByID[info.ID] = info
	}
	stored, err := m.sessionCatalog.ListSessions(ctx, store.SessionListQuery{
		ReadScope: store.ReadScope{AllProfiles: true}, WorkspaceID: workspaceID,
		Archive: store.SessionArchiveInclude,
	})
	if err != nil {
		return nil, fmt.Errorf("session: list workspace catalog: %w", err)
	}
	ids := make([]string, 0, len(stored))
	rows := make(sessionInventory, len(stored))
	for index := range stored {
		if stored[index].SessionType == string(SessionTypeTriage) {
			continue
		}
		info := &stored[index]
		ids = append(ids, info.ID)
		rows[info.ID] = info
	}
	infos, err := m.mergePersistedSessionInfos(ctx, ids, activeByID, rows)
	if err != nil {
		return nil, err
	}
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
		if !isPublicSessionCatalogInfo(info) || info.WorkspaceID != workspaceID {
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
