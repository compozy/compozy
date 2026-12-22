package browser

import "context"

func (m *Manager) CatalogStream(context.Context, Actor, CatalogRequest) (<-chan CatalogEvent, error) {
	return nil, pendingOperation()
}
