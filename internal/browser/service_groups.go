package browser

import "context"

func (m *Manager) UpdateTab(context.Context, Actor, string, UpdateTabRequest) (TabSnapshot, error) {
	return TabSnapshot{}, pendingOperation()
}
