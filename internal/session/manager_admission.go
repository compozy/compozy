package session

import (
	"context"
	"strings"

	"github.com/compozy/compozy/internal/admission"
)

func (m *Manager) trackPromptAdmission(id string) func() {
	id = strings.TrimSpace(id)
	m.mu.Lock()
	if m.pendingPromptAdmissions == nil {
		m.pendingPromptAdmissions = make(map[string]int)
	}
	m.pendingPromptAdmissions[id]++
	m.mu.Unlock()
	return func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.pendingPromptAdmissions[id]--
		if m.pendingPromptAdmissions[id] == 0 {
			delete(m.pendingPromptAdmissions, id)
		}
	}
}

// ActivePromptExecutionCount includes admitted requests that have yet to register a turn.
func (m *Manager) ActivePromptExecutionCount() int {
	m.mu.RLock()
	active := make(map[string]struct{}, len(m.pendingPromptAdmissions))
	for id := range m.pendingPromptAdmissions {
		active[id] = struct{}{}
	}
	m.mu.RUnlock()
	for _, session := range m.activeSessions() {
		if session.IsPrompting() {
			active[session.ID] = struct{}{}
		}
	}
	return len(active)
}

// WithWorkAdmissionChecker injects the daemon-owned new-work gate.
func WithWorkAdmissionChecker(checker admission.Checker) Option {
	return func(manager *Manager) {
		manager.workAdmission = checker
	}
}

func WithLocalExecutionChecker(check func() error) Option {
	return func(manager *Manager) { manager.localExecution = check }
}

func (m *Manager) checkSessionCreationAdmission(ctx context.Context) error {
	if err := m.checkNewWorkAdmission(ctx); err != nil {
		return err
	}
	if m.localExecution != nil {
		return m.localExecution()
	}
	return nil
}

func (m *Manager) checkNewWorkAdmission(ctx context.Context) error {
	if m == nil || m.workAdmission == nil {
		return nil
	}
	return m.workAdmission.Check(ctx)
}
