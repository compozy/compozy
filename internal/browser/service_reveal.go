package browser

import "context"

func (m *Manager) Reveal(context.Context, Actor, RevealEvent) error {
	return pendingOperation()
}
