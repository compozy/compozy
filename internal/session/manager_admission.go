package session

import (
	"context"
	"strings"

	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/store"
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

// ActiveSessionExecutionCount includes work preparing to start and provider-native subagents.
func (m *Manager) ActiveSessionExecutionCount(ctx context.Context) (int, error) {
	m.mu.RLock()
	active := make(map[string]struct{}, len(m.pendingPromptAdmissions))
	for id := range m.pendingPromptAdmissions {
		active[id] = struct{}{}
	}
	m.mu.RUnlock()
	m.startLifecycle.mu.Lock()
	for id := range m.startLifecycle.runs {
		active[id] = struct{}{}
	}
	m.startLifecycle.mu.Unlock()
	sessions := m.activeSessions()
	for _, session := range sessions {
		if session.IsPrompting() {
			active[session.ID] = struct{}{}
		}
	}
	if subagents, ok := m.subagentService().(*subagentService); ok {
		rows, err := subagents.store.ListUnfinalizedNative(ctx)
		if err != nil {
			return 0, err
		}
		parents := make(map[string]struct{}, len(sessions))
		for _, session := range sessions {
			parents[session.ID] = struct{}{}
		}
		for index := range rows {
			row := &rows[index]
			if _, present := parents[row.ParentSessionID]; present &&
				row.Status == store.SubagentStatusRunning && row.WorkState == store.SubagentWorkStateWorking {
				active[row.ParentSessionID] = struct{}{}
			}
		}
	}
	return len(active), nil
}

func (m *Manager) trackSessionStartAdmission() func() { return admission.Track(m.workAdmission) }

// ResumeQueuedInputDispatch wakes queues after daemon admission opens.
func (m *Manager) ResumeQueuedInputDispatch() {
	m.resumeDeferredRestartUpgrades()
	if m.inputQueue == nil {
		return
	}
	m.startTrackedPromptTask(func() {
		for _, session := range m.activeSessions() {
			m.startNextQueuedInputPrompt(session.ID)
		}
	})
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
