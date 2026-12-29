package testutil

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

func (s *StubSessionManager) ListForWorkspace(
	ctx context.Context, workspaceID string, scope store.ReadScope,
) ([]*session.Info, error) {
	if s.ListForWorkspaceFn != nil {
		return s.ListForWorkspaceFn(ctx, workspaceID, scope)
	}
	infos, err := s.ListAll(ctx)
	filtered := make([]*session.Info, 0, len(infos))
	for _, info := range infos {
		if info != nil && info.WorkspaceID == workspaceID && scope.Matches(info.ProfileID) {
			filtered = append(filtered, info)
		}
	}
	return filtered, err
}

func stubSessionListPage(infos []*session.Info, query session.ListQuery) session.ListPage {
	limit := query.Limit
	if limit <= 0 {
		limit = session.DefaultListLimit
	}
	filtered := make([]*session.Info, 0, len(infos))
	now := time.Now().UTC()
	for _, info := range infos {
		if !stubSessionListMatch(info, query, now) {
			continue
		}
		filtered = append(filtered, info)
	}
	slices.SortFunc(filtered, func(a, b *session.Info) int {
		return cmp.Or(
			stubSessionListTime(b, query.Sort).Compare(stubSessionListTime(a, query.Sort)),
			cmp.Compare(b.ID, a.ID),
		)
	})
	total := len(filtered)
	hasMore := total > limit
	if hasMore {
		filtered = filtered[:limit]
	}
	return session.ListPage{Sessions: filtered, HasMore: hasMore, Total: total, Limit: limit}
}

func stubSessionListMatch(info *session.Info, query session.ListQuery, now time.Time) bool {
	if info == nil || (len(query.RowIDs) != 0 && !slices.Contains(query.RowIDs, info.ID)) {
		return false
	}
	if lineage := info.Lineage; lineage != nil && session.IsInternalSpawnRole(lineage.SpawnRole) {
		return false
	}
	if query.WorkspaceID != "" && strings.TrimSpace(info.WorkspaceID) != strings.TrimSpace(query.WorkspaceID) {
		return false
	}
	if query.State != "" && strings.TrimSpace(string(info.State)) != strings.TrimSpace(query.State) {
		return false
	}
	if query.AgentName != "" && strings.TrimSpace(info.AgentName) != strings.TrimSpace(query.AgentName) {
		return false
	}
	if query.Resumable && !session.AttachableForInfo(info, now) {
		return false
	}
	search := strings.ToLower(strings.TrimSpace(query.Search))
	if search == "" {
		return true
	}
	for _, value := range []string{
		info.ID,
		info.Name,
		info.AgentName,
		info.Provider,
	} {
		if strings.Contains(strings.ToLower(value), search) {
			return true
		}
	}
	return false
}

func stubSessionListTime(info *session.Info, sortKey string) time.Time {
	if info == nil || (len(query.RowIDs) != 0 && !slices.Contains(query.RowIDs, info.ID)) {
		return time.Time{}
	}
	if strings.TrimSpace(sortKey) == session.ListSortCreated {
		return info.CreatedAt.UTC()
	}
	if strings.TrimSpace(sortKey) == session.ListSortLastActivity &&
		info.Liveness != nil && info.Liveness.LastUpdateAt != nil {
		return info.Liveness.LastUpdateAt.UTC()
	}
	return info.UpdatedAt.UTC()
}
