package session

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

func sideMemberIDs(chain store.OwnedSideChain) []string {
	return slices.Concat([]string{chain.OwnerID}, chain.Predecessors, chain.Subagents)
}

// Discovery runs again after locking. A promotion can remove a whole subtree while a caller waits.
func (m *Manager) lockStableFamily(
	ctx context.Context,
	discover func(context.Context) ([]string, error),
) (context.Context, func(), error) {
	for range maxDeleteTreePasses {
		keys, err := discover(ctx)
		if err != nil {
			return nil, nil, err
		}
		locked, release, err := m.lockConversationOperations(ctx, keys)
		if err != nil {
			return nil, nil, err
		}
		current, err := discover(locked)
		if err != nil {
			release()
			return nil, nil, err
		}
		slices.Sort(keys)
		slices.Sort(current)
		if slices.Equal(keys, current) {
			return locked, release, nil
		}
		release()
	}
	return nil, nil, ErrSideFamilyChanged
}

func (m *Manager) lockLifecycleFamilies(
	ctx context.Context,
	id string,
	deleting bool,
) (context.Context, func(), error) {
	id = strings.TrimSpace(id)
	if m == nil || ctx == nil || id == "" {
		// Preserve the stop operation's existing validation errors.
		return ctx, func() {}, nil
	}
	return m.lockStableFamily(ctx, func(ctx context.Context) ([]string, error) {
		ids, err := m.lifecycleFamilyIDs(ctx, []string{id})
		if err != nil {
			return nil, err
		}
		if deleting {
			return deleteTreeLockKeys(ids, nil), nil
		}
		return ids, nil
	})
}

func (m *Manager) lifecycleFamilyIDs(ctx context.Context, roots []string) ([]string, error) {
	repo, ok := m.sessionCatalog.(store.OwnedSideChainStore)
	sides, canList := m.sessionCatalog.(store.SessionSideStore)
	if !ok || !canList {
		return roots, nil
	}
	ids := slices.Clone(roots)
	for _, id := range roots {
		info, err := m.durableSessionInfoForLifecycleTransition(ctx, id)
		if errors.Is(err, ErrSessionNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if info.Type != SessionTypeUser {
			continue
		}
		rows, err := sides.ListSessionSidesForLifecycle(ctx, info.WorkspaceID, id)
		if err != nil {
			return nil, err
		}
		candidates := []string{id}
		for i := range rows {
			candidates = append(candidates, rows[i].ID)
		}
		for _, candidate := range candidates {
			if candidate != id {
				ids = append(ids, candidate)
			}
			chain, err := repo.OwnedSideChain(ctx, info.WorkspaceID, candidate)
			_, replaced := errors.AsType[*store.SessionReplacedError](err)
			if replaced || errors.Is(err, store.ErrSessionNotReplaceable) || errors.Is(err, store.ErrSessionNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			ids = append(ids, chain.Predecessors...)
			ids = append(ids, chain.Subagents...)
		}
	}
	return ids, nil
}

func (m *Manager) lockSideTarget(
	ctx context.Context,
	workspace, profile, parent, id string,
) (context.Context, func(), store.OwnedSideChain, error) {
	var chain store.OwnedSideChain
	repo, ok := m.sessionCatalog.(store.OwnedSideChainStore)
	if !ok {
		return nil, nil, chain, ErrSideUnavailable
	}
	locked, release, err := m.lockStableFamily(ctx, func(ctx context.Context) ([]string, error) {
		info, err := m.durableSessionInfoForLifecycleTransition(ctx, id)
		if err != nil {
			return nil, err
		}
		if info.WorkspaceID != workspace || info.ProfileID != profile {
			return nil, ErrSessionNotFound
		}
		if !isSideLineage(info.Lineage) || parent != "" && parent != info.Lineage.ParentSessionID {
			return nil, ErrNotSide
		}
		if err := m.refuseReplacedSession(ctx, id, parent != ""); err != nil {
			return nil, err
		}
		chain, err = repo.OwnedSideChain(ctx, workspace, id)
		if errors.Is(err, store.ErrSessionNotFound) {
			return nil, ErrSessionNotFound
		}
		if err != nil {
			return nil, err
		}
		if chain.ParentID == "" || chain.ParentID != info.Lineage.ParentSessionID {
			return nil, ErrNotSide
		}
		if chain.ProfileID != profile {
			return nil, ErrSessionNotFound
		}
		ids := append(sideMemberIDs(chain), chain.ParentID)
		return deleteTreeLockKeys(ids, nil), nil
	})
	if err != nil {
		return nil, nil, chain, err
	}
	for _, member := range sideMemberIDs(chain) {
		if err := m.refuseOpenProfileMove(locked, member); err != nil {
			release()
			return nil, nil, chain, err
		}
	}
	return locked, release, chain, nil
}
