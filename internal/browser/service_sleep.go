package browser

import "context"

func (m *Manager) Sleep(context.Context, Actor, string) error {
	return pendingOperation()
}
