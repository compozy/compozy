package browser

import "context"

func (m *Manager) Reopen(context.Context, Actor, string, ReopenRequest) (TabSnapshot, error) {
	return TabSnapshot{}, pendingOperation()
}
