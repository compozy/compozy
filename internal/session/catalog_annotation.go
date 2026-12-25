package session

import (
	"context"
	"fmt"

	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) overlaySessionAnnotations(ctx context.Context, infos []*Info) error {
	reader, ok := m.sessionCatalog.(store.SessionAnnotationReader)
	if !ok || len(infos) == 0 {
		return nil
	}
	ids := make([]string, 0, len(infos))
	for _, info := range infos {
		ids = append(ids, info.ID)
	}
	annotations, err := reader.SessionAnnotationsByIDs(ctx, ids)
	if err != nil {
		return fmt.Errorf("session: read annotations: %w", err)
	}
	for _, info := range infos {
		entry, exists := annotations[info.ID]
		if exists && entry.ProfileID == info.ProfileID && entry.WorkspaceID == info.WorkspaceID {
			info.Annotation = &entry.Annotation
		}
	}
	return nil
}

func populateAnnotatedRelationQuery(
	query *store.SessionCatalogRelationsQuery,
	page []*Info,
	active map[string]*Info,
	filter *ListQuery,
) {
	for _, info := range page {
		if info.Annotation != nil {
			query.AnnotatedRootIDs = append(query.AnnotatedRootIDs, info.ID)
		}
	}
	if len(query.AnnotatedRootIDs) == 0 {
		return
	}
	query.ActiveColumns = make(map[string]string, len(active))
	for id, info := range active {
		if !catalogRelationVisible(info, filter) || info.ArchivedAt != nil {
			query.ActiveColumns[id] = ""
		} else if info.BoardColumn != "" {
			query.ActiveColumns[id] = string(info.BoardColumn)
		}
	}
}
