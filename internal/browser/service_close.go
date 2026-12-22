package browser

import "context"

func (m *Manager) CloseLife(context.Context, Actor, string, int64) (CloseResult, error) {
	return CloseResult{}, pendingOperation()
}

func (m *Manager) BulkClose(context.Context, Actor, BulkCloseRequest) (BulkCloseResult, error) {
	return BulkCloseResult{}, pendingOperation()
}
