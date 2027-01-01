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
	m.mu.Lock()
	cancel, done := m.restartMaintenanceCancel, m.restartMaintenanceDone
	m.mu.Unlock()
	if cancel != nil {
		cancel()
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	m.releaseBootReservations()
	m.cancelCheckoutWriterRetries()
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
	m.closeQuotaGate()
	m.stopQuotaBootScan()
	m.stopAttentionReconciliation()
	m.deletedSessions.stop()
	if err := m.shutdownHistoryCleanup(ctx); err != nil {
		shutdownErr = errors.Join(shutdownErr, fmt.Errorf("session: shut down history cleanup: %w", err))
	}
	var watchErr error
	if service := m.ReplyWatches(); service != nil {
		watchErr = service.Close(ctx)
		shutdownErr = errors.Join(shutdownErr, watchErr)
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
	processErr := m.shutdownProcessWatchers(ctx)
	if processErr != nil {
		shutdownErr = errors.Join(shutdownErr, fmt.Errorf("session: shut down process watchers: %w", processErr))
	}
	promptErr := m.WaitForPromptDrains(ctx)
	if promptErr != nil {
		shutdownErr = errors.Join(
			shutdownErr,
			fmt.Errorf("session: wait for prompt drains during shutdown: %w", promptErr),
		)
	}
	if m.checkpoints != nil {
		if err := m.checkpoints.shadow.Shutdown(ctx); err != nil {
			shutdownErr = errors.Join(shutdownErr, fmt.Errorf("session: shut down checkpoint seeds: %w", err))
		}
	}
	if watchErr == nil && processErr == nil && promptErr == nil {
		if err := m.shutdownQueryStoreRuntime(ctx); err != nil {
			shutdownErr = errors.Join(shutdownErr, fmt.Errorf("session: shut down query store runtime: %w", err))
		}
	}
	if err := m.deletedSessions.wait(ctx); err != nil {
		shutdownErr = errors.Join(shutdownErr, fmt.Errorf("session: shut down deletion cleanup: %w", err))
	}
	return shutdownErr
}
