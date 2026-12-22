package browser

import "context"

var _ SessionEvents = (*Manager)(nil)

func (m *Manager) SessionChanged(context.Context, SessionScope, string) error {
	return pendingOperation()
}
