package browser

import "context"

func (m *Manager) ListPendingLogins(context.Context, Actor, LoginListRequest) (LoginPage, error) {
	return LoginPage{}, pendingOperation()
}
