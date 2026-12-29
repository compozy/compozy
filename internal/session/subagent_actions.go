package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/store"
)

type subagentChildActions interface {
	Archive(context.Context, string, string) (*Info, error)
	Unarchive(context.Context, string, string) (*Info, error)
	Rename(context.Context, string, string, string) (*Info, error)
}

var _ subagentChildActions = managerSubagentRuntime{}

func (r managerSubagentRuntime) Archive(ctx context.Context, workspace, id string) (*Info, error) {
	return r.m.ArchiveWithStop(ctx, workspace, id)
}

func (r managerSubagentRuntime) Unarchive(ctx context.Context, workspace, id string) (*Info, error) {
	return r.m.Unarchive(ctx, workspace, id)
}

func (r managerSubagentRuntime) Rename(ctx context.Context, workspace, id, title string) (*Info, error) {
	return r.m.Rename(ctx, workspace, id, title)
}

func (s *subagentService) SetArchived(
	ctx context.Context, actor SubagentActor, workspace, id string, archived bool,
) (Subagent, error) {
	row, err := s.mutationRow(ctx, actor, workspace, id)
	if err != nil {
		return Subagent{}, err
	}
	if row.Origin != store.SubagentOriginDelegated || row.ChildSessionID == nil {
		return Subagent{}, store.ErrSubagentNotArchivable
	}
	actions, ok := s.runtime.(subagentChildActions)
	if !ok {
		return Subagent{}, ErrSessionArchiveUnavailable
	}
	action := actions.Unarchive
	if archived {
		action = actions.Archive
	}
	info, err := action(ctx, workspace, *row.ChildSessionID)
	return s.subagentMutationResult(ctx, &row, info, err)
}

func (s *subagentService) Rename(
	ctx context.Context, actor SubagentActor, workspace, id, title string,
) (Subagent, error) {
	row, err := s.mutationRow(ctx, actor, workspace, id)
	if err != nil {
		return Subagent{}, err
	}
	if row.Origin != store.SubagentOriginDelegated || row.ChildSessionID == nil {
		return Subagent{}, store.ErrSubagentNotRenamable
	}
	actions, ok := s.runtime.(subagentChildActions)
	if !ok {
		return Subagent{}, errors.New("subagent rename: session manager is unavailable")
	}
	info, err := actions.Rename(ctx, workspace, *row.ChildSessionID, title)
	return s.subagentMutationResult(ctx, &row, info, err)
}

func (s *subagentService) mutationRow(
	ctx context.Context, actor SubagentActor, workspaceID, id string,
) (store.SessionSubagent, error) {
	workspace, callerSession, err := s.deleteActorScope(ctx, actor, workspaceID)
	if err != nil {
		return store.SessionSubagent{}, err
	}
	row, err := s.store.GetSubagent(ctx, workspace, id)
	if errors.Is(err, store.ErrSubagentNotFound) ||
		(err == nil && callerSession != "" && row.ParentSessionID != callerSession) {
		return store.SessionSubagent{}, ErrSubagentNotFound
	}
	return row, err
}

func (s *subagentService) subagentMutationResult(
	ctx context.Context, row *store.SessionSubagent, info *Info, err error,
) (Subagent, error) {
	if errors.Is(err, ErrSessionNotFound) || errors.Is(err, store.ErrSessionNotFound) {
		return Subagent{}, ErrSubagentNotFound
	}
	if err != nil {
		return Subagent{}, err
	}
	current, err := s.store.GetSubagent(ctx, row.WorkspaceID, row.ID)
	if err != nil {
		return Subagent{}, err
	}
	result := presentSubagent(&current)
	result.SubagentChildFields = subagentChildFields(&current, info)
	return result, nil
}

func (r managerSubagentRuntime) subagentChildInfo(ctx context.Context, id string) (*Info, error) {
	return r.m.sessionInfoForAttentionEvent(ctx, id)
}

func (s *subagentService) readSubagentChildFields(
	ctx context.Context, row *store.SessionSubagent,
) (store.SubagentChildFields, error) {
	reader, ok := s.runtime.(interface {
		subagentChildInfo(context.Context, string) (*Info, error)
	})
	if !ok || row.Origin != store.SubagentOriginDelegated || row.ChildSessionID == nil {
		return subagentChildFields(row, nil), nil
	}
	info, err := reader.subagentChildInfo(ctx, *row.ChildSessionID)
	if errors.Is(err, ErrSessionNotFound) || errors.Is(err, store.ErrSessionNotFound) {
		return subagentChildFields(row, nil), nil
	}
	return subagentChildFields(row, info), err
}

func (r managerSubagentRuntime) subagentChildInfos(ctx context.Context, ids []string) (map[string]*Info, error) {
	infos := make(map[string]*Info, len(ids))
	var missing []string
	for _, id := range ids {
		if child, ok := r.m.Get(id); ok {
			infos[id] = child.Info()
		} else {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return infos, nil
	}
	if r.m.sessionCatalog == nil {
		return nil, errors.New("session: subagent child catalog is unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, defaultLifecycleTimeout)
	defer cancel()
	rows, err := r.m.sessionCatalog.ListSessions(ctx, store.SessionListQuery{
		ReadScope: store.ReadScope{AllProfiles: true},
		Archive:   store.SessionArchiveInclude,
		IDs:       missing,
		Limit:     len(missing),
	})
	if err != nil {
		return nil, err
	}
	for i := range rows {
		infos[rows[i].ID] = InfoFromCatalog(&rows[i])
	}
	return infos, nil
}

func subagentChildFields(row *store.SessionSubagent, info *Info) store.SubagentChildFields {
	fields := store.SubagentChildFields{FailureSeen: row.DelegationFailureSeen}
	if info != nil && row.Origin == store.SubagentOriginDelegated && row.WorkspaceID == info.WorkspaceID &&
		isSubagentLineage(info.Lineage) && row.ParentSessionID == info.Lineage.ParentSessionID {
		fields.ArchivedAt = info.ArchivedAt
		fields.AttentionDismissible = AttentionDismissible(info)
		fields.AttentionAcknowledged = AttentionAcknowledged(info)
		fields.AttentionAcknowledgeable = AttentionAcknowledgeable(info)
		if row.Status != store.SubagentStatusFailed {
			fields.FailureSeen = info.FailureSeenAt != nil
		} else if !fields.FailureSeen && info.ArchivedAt == nil && row.ChildActivity != store.SubagentChildActivityWorking {
			fields.AttentionDismissible = fields.AttentionDismissible ||
				AttentionBlockerForInfo(info) == AttentionBlockerNone
		}
	}
	return fields
}

func (m *Manager) publishSubagentChildFields(ctx context.Context, info *Info) {
	if !isSubagentLineage(info.Lineage) {
		return
	}
	service, ok := m.subagentService().(*subagentService)
	if !ok {
		return
	}
	row, err := service.store.GetSubagentByChild(ctx, info.ID)
	if err == nil && row.WorkspaceID == info.WorkspaceID && row.ParentSessionID == info.Lineage.ParentSessionID {
		service.publish(ctx, &row)
		m.publishSessionCatalogEvent(CatalogEvent{
			Name: CatalogEventNameChanged, Kind: CatalogEventUpserted, SessionID: row.ParentSessionID,
			WorkspaceID: info.WorkspaceID, ProfileID: info.ProfileID,
		})
	} else if err != nil && !errors.Is(err, store.ErrSubagentNotFound) {
		m.logSubagentError("read_subagent_child_fields", info.ID, nil, err)
	}
}
