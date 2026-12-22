package browser

import "context"

func (m *Manager) OpenFromPage(context.Context, Actor, string, uint64, OpenRequest) (TabSnapshot, error) {
	return TabSnapshot{}, pendingOperation()
}
