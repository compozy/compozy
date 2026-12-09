package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/store"
)

// maxLaterFamilyPasses bounds the re-walks that catch children created while
// the tree was being stopped.
const maxLaterFamilyPasses = 8

// stopAndParkLaterFamily stops the tree, waits for spawns already in flight,
// and walks it again until no unreleased member appears. The final walk and the
// parks run under lifecycleMu, which adoption also holds, so no child can join
// the tree between the last walk and the parks. Stopped parents accept no new
// spawns, so the walk settles.
func (m *Manager) stopAndParkLaterFamily(
	ctx context.Context,
	laterStore store.SessionLaterStore,
	workspaceID string,
	rootID string,
	req LaterRequest,
) (*Info, error) {
	released := make(map[string]struct{})
	for range maxLaterFamilyPasses + 1 {
		members, err := m.laterFamily(ctx, workspaceID, rootID, false)
		if err != nil {
			return nil, err
		}
		info, settled, err := m.releaseAndParkLaterFamily(ctx, laterStore, workspaceID, rootID, members, released, req)
		if err != nil || settled {
			return info, err
		}
	}
	return nil, fmt.Errorf("%w: %s: the session tree kept growing", ErrSessionLaterStopFailed, rootID)
}

// Acquire the family in the same ID order as workspace removal.
func (m *Manager) lockLaterFamily(ctx context.Context, members []*Info) (context.Context, func(), error) {
	ids := make([]string, 0, len(members))
	for _, member := range members {
		ids = append(ids, member.ID)
	}
	slices.Sort(ids)
	unlocks := make([]func(), 0, len(ids))
	for _, id := range slices.Compact(ids) {
		operationCtx, unlock, err := m.lockConversationOperation(ctx, id)
		if err != nil {
			releaseConversationOperations(unlocks)
			return nil, nil, err
		}
		ctx = operationCtx
		unlocks = append(unlocks, unlock)
	}
	return ctx, func() { releaseConversationOperations(unlocks) }, nil
}

func (m *Manager) releaseAndParkLaterFamily(
	ctx context.Context, laterStore store.SessionLaterStore, workspaceID, rootID string,
	members []*Info, released map[string]struct{}, req LaterRequest,
) (*Info, bool, error) {
	ctx, unlock, err := m.lockLaterFamily(ctx, members)
	if err != nil {
		return nil, false, err
	}
	defer unlock()
	if err := m.checkLaterRoot(ctx, workspaceID, rootID); err != nil {
		return nil, false, err
	}
	pending, err := m.unreleasedLaterMembers(ctx, workspaceID, rootID, released)
	if err != nil {
		return nil, false, err
	}
	for _, member := range pending {
		if !ownsConversationOperation(ctx, member.ID) {
			return nil, false, nil
		}
	}
	if len(pending) > 0 {
		if err := m.releaseLaterFamily(ctx, pending); err != nil {
			return nil, false, err
		}
		for _, member := range pending {
			released[member.ID] = struct{}{}
		}
		m.waitForAdmittedSpawns()
	}
	return m.parkSettledLaterFamily(ctx, laterStore, workspaceID, rootID, released, req)
}

// parkSettledLaterFamily parks the tree when the walk under lifecycleMu finds
// no unreleased member; settled is false when a new member appeared.
func (m *Manager) parkSettledLaterFamily(
	ctx context.Context,
	laterStore store.SessionLaterStore,
	workspaceID string,
	rootID string,
	released map[string]struct{},
	req LaterRequest,
) (*Info, bool, error) {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	members, err := m.laterFamily(ctx, workspaceID, rootID, false)
	if err != nil {
		return nil, false, err
	}
	for _, member := range members {
		if _, done := released[member.ID]; !done || !ownsConversationOperation(ctx, member.ID) {
			return nil, false, nil
		}
		if member.State != StateStopped {
			// A released member came back to life; release it again outside the lock.
			delete(released, member.ID)
			return nil, false, nil
		}
	}
	info, err := m.parkLaterFamily(ctx, laterStore, workspaceID, members, req)
	return info, true, err
}

func (m *Manager) unreleasedLaterMembers(
	ctx context.Context,
	workspaceID string,
	rootID string,
	released map[string]struct{},
) ([]*Info, error) {
	members, err := m.laterFamily(ctx, workspaceID, rootID, false)
	if err != nil {
		return nil, err
	}
	pending := make([]*Info, 0, len(members))
	for _, member := range members {
		if _, done := released[member.ID]; !done {
			pending = append(pending, member)
		}
	}
	return pending, nil
}

// waitForAdmittedSpawns returns once every spawn admitted so far has created its
// child: Spawn holds spawnMu from admission to child creation.
func (m *Manager) waitForAdmittedSpawns() {
	m.spawnMu.Lock()
	defer m.spawnMu.Unlock()
}

// parkLaterFamily parks descendants first, so a parked root always implies a
// parked tree. A failure unparks only the parks this call made, matched by
// their parked time, leaving the tree stopped but out of Later as a whole.
func (m *Manager) parkLaterFamily(
	ctx context.Context,
	laterStore store.SessionLaterStore,
	workspaceID string,
	members []*Info,
	req LaterRequest,
) (*Info, error) {
	owned := make(map[string]time.Time, len(members))
	fail := func(err error) (*Info, error) {
		return nil, errors.Join(err, m.undoLaterParks(context.WithoutCancel(ctx), laterStore, workspaceID, owned))
	}
	for i := len(members) - 1; i >= 1; i-- {
		if members[i].Later != nil {
			continue
		}
		info, err := m.parkLaterMember(ctx, laterStore, store.SessionLaterPark{
			WorkspaceID: workspaceID, SessionID: members[i].ID,
		})
		if err != nil {
			return fail(err)
		}
		if info.Later != nil {
			owned[info.ID] = info.Later.ParkedAt
		}
	}
	info, err := m.parkLaterMember(ctx, laterStore, store.SessionLaterPark{
		WorkspaceID: workspaceID, SessionID: members[0].ID, Reason: req.Reason, ReturnAt: req.ReturnAt,
	})
	if err != nil {
		return fail(err)
	}
	return info, nil
}

func (m *Manager) undoLaterParks(
	ctx context.Context,
	laterStore store.SessionLaterStore,
	workspaceID string,
	owned map[string]time.Time,
) error {
	var failures error
	for id, parkedAt := range owned {
		undone, err := laterStore.UnparkSessionParkedAt(ctx, workspaceID, id, parkedAt)
		if err != nil {
			// The member stays parked without a return time; the caller reports it.
			failures = errors.Join(failures, fmt.Errorf("session: undo later park of %q: %w", id, err))
			continue
		}
		if !undone {
			continue
		}
		if _, err := m.publishLaterCatalogUpsert(ctx, id); err != nil {
			m.logger.Warn("session: publish undone later park", "session_id", id, "error", err)
		}
	}
	return failures
}

// laterFamily returns root followed by its hierarchy descendants in breadth
// order. Forks and continues are siblings, not children, and daemon-internal
// children stay out. parkedOnly keeps only parked descendants.
func (m *Manager) laterFamily(
	ctx context.Context,
	workspaceID string,
	rootID string,
	parkedOnly bool,
) ([]*Info, error) {
	root, err := m.Status(ctx, rootID)
	if err != nil {
		return nil, err
	}
	if root.WorkspaceID != workspaceID {
		return nil, ErrSessionNotFound
	}
	treeStore, err := m.sessionTreeStore()
	if err != nil {
		return nil, err
	}
	rows, err := projectedSessionDescendants(ctx, treeStore, workspaceID, rootID)
	if err != nil {
		return nil, err
	}
	members := []*Info{root}
	inFamily := map[string]bool{rootID: true}
	for i := range rows {
		child := &rows[i]
		if !inFamily[sessionTreeParent(child)] || child.ArchivedAt != nil ||
			isSideLineage(child.Lineage) || (child.Lineage != nil && IsInternalSpawnRole(child.Lineage.SpawnRole)) {
			continue
		}
		inFamily[child.ID] = true
		if !parkedOnly || child.LaterState() != nil {
			members = append(members, m.laterMemberInfo(ctx, child))
		}
	}
	return members, nil
}

func (m *Manager) laterMemberInfo(ctx context.Context, row *store.SessionInfo) *Info {
	if session, ok := m.Get(row.ID); ok {
		return m.sessionInfoForRead(session)
	}
	info := sessionInfoFromCatalog(row)
	if status, err := m.Status(ctx, row.ID); err == nil {
		info = status
	}
	return info
}
