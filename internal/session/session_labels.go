package session

import (
	"context"

	"github.com/compozy/compozy/internal/store"
)

var _ store.SessionLabelStore = (*Manager)(nil)

func (m *Manager) ReadLabelCatalog(
	ctx context.Context,
	p string,
	archive bool,
	limit int,
	cursor string,
) (store.SessionLabelCatalog, error) {
	s, ok := m.sessionCatalog.(store.SessionLabelStore)
	if !ok {
		return store.SessionLabelCatalog{}, store.LabelFailure("unavailable", nil)
	}
	return s.ReadLabelCatalog(ctx, p, archive, limit, cursor)
}

func (m *Manager) EditLabelCatalog(
	ctx context.Context,
	p string,
	e store.SessionLabelEdit,
) (store.SessionLabelResult, error) {
	s, ok := m.sessionCatalog.(store.SessionLabelStore)
	if !ok {
		return store.SessionLabelResult{}, store.LabelFailure("unavailable", nil)
	}
	r, err := s.EditLabelCatalog(ctx, p, e)
	if err == nil && r.Revision != e.ExpectedRevision {
		m.publishSessionCatalogEvent(
			CatalogEvent{Name: CatalogEventNameChanged, Kind: CatalogEventLabelCatalog, ProfileID: p},
		)
	}
	return r, err
}
func (m *Manager) RootLabels(ctx context.Context, o store.LabelOwner) (store.RootLabels, error) {
	s, ok := m.sessionCatalog.(store.SessionLabelStore)
	if !ok {
		return store.RootLabels{}, store.LabelFailure("unavailable", nil)
	}
	return s.RootLabels(ctx, o)
}

func (m *Manager) ChangeRootLabels(
	ctx context.Context,
	o store.LabelOwner,
	v store.RootLabelChange,
) (store.RootLabels, error) {
	s, ok := m.sessionCatalog.(store.SessionLabelStore)
	if !ok {
		return store.RootLabels{}, store.LabelFailure("unavailable", nil)
	}
	ctx, release, err := m.guardMove(ctx, o.SessionID, moveMetadata)
	if err != nil {
		return store.RootLabels{}, err
	}
	defer release()
	r, err := s.ChangeRootLabels(ctx, o, v)
	if err == nil && r.Revision != v.ExpectedRevision {
		m.publishSessionCatalogEvent(
			CatalogEvent{
				Name:        CatalogEventNameChanged,
				Kind:        CatalogEventUpserted,
				ProfileID:   o.ProfileID,
				WorkspaceID: o.WorkspaceID,
				SessionID:   o.SessionID,
			},
		)
	}
	return r, err
}
