package extensionpkg

import (
	"context"
	"fmt"

	toolspkg "github.com/compozy/compozy/internal/tools"
)

// The manager lock protects the count. Each process generation has its own completion channel.
type activeToolCalls struct {
	process processHandle
	count   int
	done    chan struct{}
}

// Admit the call before the tracker starts. The process can change after service resolution.
func (m *Manager) admitToolCall(key InstanceKey, process processHandle) (func(), error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ext := m.instanceLocked(key)
	if m.stopping || ext == nil || !ext.active || ext.process != process {
		return nil, fmt.Errorf("extension: extension %q is not active: %w", key.Name, toolspkg.ErrToolUnavailable)
	}
	if ext.toolCalls == nil || ext.toolCalls.process != process {
		ext.toolCalls = &activeToolCalls{process: process, done: make(chan struct{})}
	}
	calls := ext.toolCalls
	calls.count++
	return func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		calls.count--
		if calls.count == 0 {
			close(calls.done)
			if ext.toolCalls == calls {
				ext.toolCalls = nil
			}
		}
	}, nil
}

func (m *Manager) drainProcess(ctx context.Context, process processHandle, calls *activeToolCalls, name string) {
	if process == nil {
		return
	}
	drainCtx, cancel := context.WithTimeout(ctx, reloadDrainTimeout)
	defer cancel()
	if calls != nil && calls.process == process {
		select {
		case <-calls.done:
		case <-drainCtx.Done():
			m.logger.WarnContext(ctx, "Extension tools did not finish before shutdown", managerExtensionKey, name,
				"pid", process.PID(), "stage", "drain_calls", "error", drainCtx.Err())
			return
		}
	}
	if idle, ok := process.(idleProcess); ok {
		if err := idle.WaitIdle(drainCtx); err != nil {
			m.logger.WarnContext(ctx, "Extension calls did not finish before shutdown",
				managerExtensionKey, name, "pid", process.PID(), "stage", "drain_calls", "error", err)
		}
	}
}
