package browser

import "context"

func (m *Manager) WaitControl(context.Context, Actor, string, WaitRequest) (WaitResult, error) {
	return WaitResult{}, pendingOperation()
}
