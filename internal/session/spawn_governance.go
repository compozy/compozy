package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

type spawnGovernance struct {
	depth  int
	rootID string
}

type spawnGovernanceLookup func(string) (*Info, bool, error)

func (m *Manager) spawnGovernanceForParent(ctx context.Context, parent *Info) (spawnGovernance, error) {
	return resolveSpawnGovernance(parent, func(sessionID string) (*Info, bool, error) {
		info, err := m.StoredStatus(ctx, sessionID)
		if err != nil {
			if errors.Is(err, ErrSessionNotFound) {
				return nil, false, nil
			}
			return nil, false, err
		}
		return info, true, nil
	})
}

func resolveSpawnGovernance(parent *Info, lookup spawnGovernanceLookup) (spawnGovernance, error) {
	if parent == nil || strings.TrimSpace(parent.ID) == "" {
		return spawnGovernance{}, fmt.Errorf("%w: spawn parent identity is unavailable", ErrSpawnValidation)
	}
	if normalizeSessionType(parent.Type) != SessionTypeSpawned {
		return spawnGovernance{rootID: parent.ID}, nil
	}

	current := parent
	seen := map[string]struct{}{}
	depth := 0
	for normalizeSessionType(current.Type) == SessionTypeSpawned {
		currentID := strings.TrimSpace(current.ID)
		if _, ok := seen[currentID]; ok {
			return spawnGovernance{}, fmt.Errorf("%w: spawned session lineage contains a cycle", ErrSpawnValidation)
		}
		seen[currentID] = struct{}{}
		depth++
		lineage := store.NormalizeSessionLineage(current.ID, current.Lineage)
		parentID := strings.TrimSpace(lineage.ParentSessionID)
		if lineage.RemoteSubagentRoot(currentID) {
			depth += lineage.SpawnDepth - 1
		}
		if parentID == "" {
			return spawnGovernance{depth: depth, rootID: currentID}, nil
		}
		ancestor, found, err := lookup(parentID)
		if err != nil {
			return spawnGovernance{}, fmt.Errorf("%w: resolve spawned ancestor: %w", ErrSpawnValidation, err)
		}
		if !found {
			return spawnGovernance{depth: depth, rootID: currentID}, nil
		}
		if normalizeSessionType(ancestor.Type) != SessionTypeSpawned {
			return spawnGovernance{depth: depth, rootID: ancestor.ID}, nil
		}
		current = ancestor
	}
	return spawnGovernance{depth: depth, rootID: current.ID}, nil
}

func (m *Manager) validateSpawnCaps(
	ctx context.Context,
	parent *Info,
	governance spawnGovernance,
	budget store.SessionSpawnBudget,
	targetWorkspaceID string,
) error {
	infos, err := m.listSessionsForSpawnCaps(ctx)
	if err != nil {
		return fmt.Errorf("%w: count child sessions for %q: %w", ErrSpawnValidation, parent.ID, err)
	}
	activeChildren, activeInWorkspace, err := m.countLiveSpawnedSessions(
		ctx, infos, parent.ID, governance.rootID, budget.MaxActivePerWorkspace > 0, targetWorkspaceID,
	)
	if err != nil {
		return err
	}
	return checkSpawnCapLimits(parent, budget, targetWorkspaceID, activeChildren, activeInWorkspace)
}

func (m *Manager) countLiveSpawnedSessions(
	ctx context.Context,
	infos []*Info,
	parentID string,
	rootID string,
	countWorkspace bool,
	targetWorkspaceID string,
) (int, int, error) {
	infosByID := make(map[string]*Info, len(infos))
	for _, info := range infos {
		if info != nil {
			infosByID[info.ID] = info
		}
	}
	lookup := m.spawnGovernanceAncestorLookup(ctx, infosByID)
	activeChildren, activeInWorkspace := 0, 0
	for _, info := range infos {
		if !isGovernedLiveSpawnedSession(info) {
			continue
		}
		lineage := store.NormalizeSessionLineage(info.ID, info.Lineage)
		if lineage.ParentSessionID == parentID {
			activeChildren++
		}
		if countWorkspace && strings.TrimSpace(info.WorkspaceID) == targetWorkspaceID {
			candidate, err := resolveSpawnGovernance(info, lookup)
			if err != nil {
				return 0, 0, err
			}
			if candidate.rootID == rootID {
				activeInWorkspace++
			}
		}
	}
	return activeChildren, activeInWorkspace, nil
}

func isGovernedLiveSpawnedSession(info *Info) bool {
	if info == nil || normalizeSessionType(info.Type) != SessionTypeSpawned ||
		info.Lineage == nil || !isLiveSpawnState(info.State) {
		return false
	}
	// Subagents are bounded by the caller's turn, not the spawn budget.
	return store.NormalizeSessionLineage(info.ID, info.Lineage).SpawnRole != store.SubagentSpawnRole
}

func (m *Manager) spawnGovernanceAncestorLookup(
	ctx context.Context, infosByID map[string]*Info,
) spawnGovernanceLookup {
	return func(sessionID string) (*Info, bool, error) {
		if info, ok := infosByID[sessionID]; ok {
			return info, info != nil, nil
		}
		if m.sessionCatalog == nil {
			return nil, false, nil
		}
		info, statusErr := m.StoredStatus(ctx, sessionID)
		if statusErr != nil {
			if errors.Is(statusErr, ErrSessionNotFound) {
				infosByID[sessionID] = nil
				return nil, false, nil
			}
			return nil, false, statusErr
		}
		infosByID[sessionID] = info
		return info, info != nil, nil
	}
}

func checkSpawnCapLimits(
	parent *Info,
	budget store.SessionSpawnBudget,
	targetWorkspaceID string,
	activeChildren int,
	activeInWorkspace int,
) error {
	coordinatorBudget := spawnBudgetFromCoordinator(parent)
	if activeChildren >= budget.MaxChildren {
		limitErr := &SpawnLimitError{
			Limit: SpawnLimitMaxChildren, Max: budget.MaxChildren, Live: activeChildren, Scope: parent.ID,
			DefaultCap: LineageSpawnBudget(parent.Lineage).MaxChildren <= 0,
		}
		if coordinatorBudget {
			limitErr.ConfigKey = coordinatorMaxChildrenConfigKey
		}
		return limitErr
	}
	if budget.MaxActivePerWorkspace > 0 && activeInWorkspace >= budget.MaxActivePerWorkspace {
		limitErr := &SpawnLimitError{
			Limit: SpawnLimitMaxActivePerWorkspace, Max: budget.MaxActivePerWorkspace,
			Live: activeInWorkspace, Scope: targetWorkspaceID,
		}
		if coordinatorBudget {
			limitErr.ConfigKey = coordinatorMaxActiveConfigKey
		}
		return limitErr
	}
	return nil
}

// listSessionsForSpawnCaps collects live sessions (or persisted inventory when no catalog
// is wired) without display-only MCP authority decoration or move projection.
func (m *Manager) listSessionsForSpawnCaps(ctx context.Context) ([]*Info, error) {
	if m.sessionCatalog != nil {
		return m.ListLive(ctx)
	}
	active := m.activeSessionInfos()
	activeByID := make(map[string]*Info, len(active))
	for _, info := range active {
		if info != nil {
			activeByID[info.ID] = info
		}
	}
	entries, err := os.ReadDir(m.homePaths.SessionsDir)
	switch {
	case err == nil:
	case errors.Is(err, os.ErrNotExist):
		return active, nil
	default:
		return nil, fmt.Errorf("session: read sessions directory %q: %w", m.homePaths.SessionsDir, err)
	}
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			ids = append(ids, entry.Name())
		}
	}
	infos, seen, err := m.readPersistedSessionInfos(ctx, ids, activeByID, nil)
	if err != nil {
		return nil, err
	}
	for id, info := range activeByID {
		if _, ok := seen[id]; ok || info == nil {
			continue
		}
		infos = append(infos, info)
	}
	return infos, nil
}
