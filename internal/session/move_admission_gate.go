package session

import (
	"context"
	"fmt"
	"sync"
)

// moveAdmissionGate is a keyed shared/exclusive gate for one session move key.
// Session operations hold it shared, so concurrent operations keep their own
// prompt-slot and family-lock outcomes. Move transitions hold it exclusive, so a
// phase change never overlaps an admitted operation.
type moveAdmissionGate struct {
	readers int
	writer  bool
	changed chan struct{}
}

func (g *moveAdmissionGate) available(exclusive bool) bool {
	if exclusive {
		return !g.writer && g.readers == 0
	}
	return !g.writer
}

func (m *Manager) acquireMoveAdmission(
	ctx context.Context,
	key string,
	exclusive bool,
	immediate bool,
) (func(), error) {
	for {
		m.moveAdmissionMu.Lock()
		if m.moveAdmissionGates == nil {
			m.moveAdmissionGates = make(map[string]*moveAdmissionGate)
		}
		gate := m.moveAdmissionGates[key]
		if gate == nil {
			gate = &moveAdmissionGate{changed: make(chan struct{})}
			m.moveAdmissionGates[key] = gate
		}
		if gate.available(exclusive) {
			if exclusive {
				gate.writer = true
			} else {
				gate.readers++
			}
			m.moveAdmissionMu.Unlock()
			return sync.OnceFunc(func() { m.releaseMoveAdmission(key, gate, exclusive) }), nil
		}
		changed := gate.changed
		m.moveAdmissionMu.Unlock()
		if immediate {
			return nil, ErrPromptInProgress
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return nil, fmt.Errorf("session: wait for move admission %q: %w", key, ctx.Err())
		}
	}
}

func (m *Manager) releaseMoveAdmission(key string, gate *moveAdmissionGate, exclusive bool) {
	m.moveAdmissionMu.Lock()
	defer m.moveAdmissionMu.Unlock()
	if exclusive {
		gate.writer = false
	} else {
		gate.readers--
	}
	close(gate.changed)
	gate.changed = make(chan struct{})
	if !gate.writer && gate.readers == 0 && m.moveAdmissionGates[key] == gate {
		delete(m.moveAdmissionGates, key)
	}
}
