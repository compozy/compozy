package session

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) stopSideSessions(ctx context.Context, sourceID string, wait bool) error {
	sides, ok := m.sessionCatalog.(store.SessionSideStore)
	if !ok {
		return nil
	}
	info, err := m.durableSessionInfoForLifecycleTransition(ctx, sourceID)
	if errors.Is(err, ErrSessionNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	rows, err := sides.ListSessionSidesForLifecycle(ctx, info.WorkspaceID, sourceID)
	if err != nil {
		return err
	}
	// A side can appear during a lone target's pre-stop hook. Read the
	// cascade again under the same locks that serialize promotion.
	if len(rows) > 0 && !ownsConversationOperation(ctx, sourceID) {
		locked, release, err := m.lockLifecycleFamilies(ctx, sourceID, false)
		if err != nil {
			return err
		}
		defer release()
		rows, err = sides.ListSessionSidesForLifecycle(locked, info.WorkspaceID, sourceID)
		if err != nil {
			return err
		}
		ctx = locked
	}
	var failures error
	for i := range rows {
		row := &rows[i]
		if !isSideLineage(row.Lineage) || row.Lineage.ParentSessionID != sourceID || row.ProfileID != info.ProfileID {
			continue
		}
		var err error
		if _, live := m.Get(row.ID); !live && !m.isPending(row.ID) {
			// A crashed side can still own running delegates.
			if service := m.subagentService(); service != nil {
				err = service.OnParentStopped(ctx, row.ID)
			}
		} else if wait {
			err = m.Stop(ctx, row.ID)
		} else {
			err = m.RequestStopWithCause(ctx, row.ID, CauseUserRequested, "")
		}
		if err != nil && !errors.Is(err, ErrSessionNotFound) {
			failures = errors.Join(failures, fmt.Errorf("stop side chat %s of %s: %w", row.ID, sourceID, err))
		}
	}
	return failures
}

// stopWithDelegates stops a session and waits for the delegates that the session and its sides own.
func (m *Manager) stopWithDelegates(ctx context.Context, id string, cause StopCause, detail string) (bool, error) {
	accepted, err := m.stopWithCauseReceipt(ctx, id, cause, detail)
	if err != nil {
		return accepted, err
	}
	return accepted, m.stopOwnedDelegates(ctx, id, cause)
}

// stopOwnedDelegates waits for the delegates that a stopped session and its sides own.
func (m *Manager) stopOwnedDelegates(ctx context.Context, id string, cause StopCause) error {
	service, ok := m.subagentService().(*subagentService)
	if !ok {
		return nil
	}
	owners, err := m.ownedSideIDs(ctx, id)
	if err != nil {
		return err
	}
	ctx = withStopActor(ctx, m.stopActorForRequest(ctx, cause))
	for _, owner := range append(owners, id) {
		err = errors.Join(err, service.stopDelegateTree(ctx, owner))
	}
	return err
}

func (m *Manager) ownedSideIDs(ctx context.Context, sourceID string) ([]string, error) {
	sides, ok := m.sessionCatalog.(store.SessionSideStore)
	if !ok {
		return nil, nil
	}
	info, err := m.durableSessionInfoForLifecycleTransition(ctx, sourceID)
	if errors.Is(err, ErrSessionNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := sides.ListSessionSidesForLifecycle(ctx, info.WorkspaceID, sourceID)
	if err != nil {
		return nil, err
	}
	var ids []string
	for i := range rows {
		row := &rows[i]
		if isSideLineage(row.Lineage) && row.Lineage.ParentSessionID == sourceID && row.ProfileID == info.ProfileID {
			ids = append(ids, row.ID)
		}
	}
	return ids, nil
}

func (m *Manager) archiveStoppingSideMembers(
	ctx context.Context,
	rootID string,
	archive func(context.Context) error,
) error {
	return m.archiveStoppingLiveMembers(ctx, rootID, archive, func(ctx context.Context, member string) bool {
		if member == strings.TrimSpace(rootID) {
			return false
		}
		meta, err := m.readSessionMetaReadOnly(ctx, member)
		if err != nil || meta.Lineage == nil {
			return false
		}
		if isSideLineage(meta.Lineage) {
			return true
		}
		return meta.Lineage.Kind == store.LineageKindSpawn && sideSpawnRoleAllowed(meta.Lineage.SpawnRole) &&
			m.sideFamilyMember(ctx, meta.ID, meta.WorkspaceID, meta.ProfileID, meta.Lineage)
	})
}

func (m *Manager) deleteSideSessions(ctx context.Context, sourceID string, onCommit func([]string)) error {
	sides, ok := m.sessionCatalog.(store.SessionSideStore)
	if !ok {
		return nil
	}
	info, err := m.durableSessionInfoForLifecycleTransition(ctx, sourceID)
	if errors.Is(err, ErrSessionNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	rows, err := sides.ListSessionSides(ctx, info.WorkspaceID, sourceID, true)
	if err != nil {
		return err
	}
	for i := range rows {
		row := &rows[i]
		if !isSideLineage(row.Lineage) || row.Lineage.ParentSessionID != sourceID || row.ProfileID != info.ProfileID {
			continue
		}
		if _, err := m.deleteSideFamily(
			ctx,
			info.WorkspaceID,
			info.ProfileID,
			sourceID,
			row.ID,
			"", onCommit,
		); err != nil && !errors.Is(err, ErrSessionNotFound) &&
			!errors.Is(err, ErrNotSide) {
			return err
		}
	}
	return nil
}

func (m *Manager) publishSideFamily(ctx context.Context, workspaceID, sourceID string) {
	sides, ok := m.sessionCatalog.(store.SessionSideStore)
	if !ok {
		return
	}
	rows, err := sides.ListSessionSides(ctx, workspaceID, sourceID, true)
	if err != nil {
		m.logger.Warn("session.side.list_after_transition", "session_id", sourceID, "error", err)
		return
	}
	for i := range rows {
		m.publishSessionCatalogEvent(
			sessionCatalogEventFromInfo(CatalogEventUpserted, InfoFromCatalog(&rows[i])),
		)
	}
}

func (m *Manager) RequireGoalSupported(ctx context.Context, sessionID string) error {
	return m.refuseSideOperation(ctx, sessionID, ErrSideGoalUnsupported)
}
