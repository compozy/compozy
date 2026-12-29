package session

import (
	"context"
	"errors"
	"fmt"
)

// Shutdown releases session-manager background resources after active sessions stop.
func (m *Manager) Shutdown(ctx context.Context) error {
	if m == nil {
		return nil
	}
	defer m.bindMessageReceipts(nil)
	m.catalogWorker.stop()
	var shutdownErr error
	if watches, ok := m.hostedMCP.(interface{ StopHostedWatches(context.Context) error }); ok {
		if err := watches.StopHostedWatches(ctx); err != nil {
			shutdownErr = fmt.Errorf("session: stop hosted MCP watches: %w", err)
		}
	}
	m.stopProviderAuthRecovery()
	m.closeProviderLimits()
	m.stopAttentionReconciliation()
	m.deletedSessions.stop()
	if err := m.shutdownHistoryCleanup(ctx); err != nil {
		shutdownErr = errors.Join(shutdownErr, fmt.Errorf("session: shut down history cleanup: %w", err))
	}
	if service := m.ReplyWatches(); service != nil {
		shutdownErr = errors.Join(shutdownErr, service.Close(ctx))
	}
	if m.waitRegistry != nil {
		m.waitRegistry.close()
	}
	m.closeSessionResumes()
	if err := m.shutdownSessionStarts(ctx); err != nil {
		shutdownErr = errors.Join(shutdownErr, fmt.Errorf("session: shut down starts: %w", err))
	}
	if err := m.waitForSessionResumes(ctx); err != nil {
		shutdownErr = errors.Join(shutdownErr, fmt.Errorf("session: wait for resumes: %w", err))
	}
	if err := m.WaitForPromptDrains(ctx); err != nil {
		shutdownErr = errors.Join(shutdownErr, fmt.Errorf("session: wait for prompt drains during shutdown: %w", err))
	}
	if m.checkpoints != nil {
		if err := m.checkpoints.shadow.Shutdown(ctx); err != nil {
			shutdownErr = errors.Join(shutdownErr, fmt.Errorf("session: shut down checkpoint seeds: %w", err))
		}
	}
	if err := m.shutdownProcessWatchers(ctx); err != nil {
		shutdownErr = errors.Join(shutdownErr, fmt.Errorf("session: shut down process watchers: %w", err))
	}
	if err := m.shutdownQueryStoreRuntime(ctx); err != nil {
		shutdownErr = errors.Join(shutdownErr, fmt.Errorf("session: shut down query store runtime: %w", err))
	}
	if err := m.deletedSessions.wait(ctx); err != nil {
		shutdownErr = errors.Join(shutdownErr, fmt.Errorf("session: shut down deletion cleanup: %w", err))
	}
	return shutdownErr
}
