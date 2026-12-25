package browser

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

const (
	// poolCloseTime is the part of the deadline of a shutdown that stays for Pool.Close.
	poolCloseTime = time.Second
	// lateShutdownTime lets a shutdown that starts after its deadline still run the last sweep.
	lateShutdownTime = 500 * time.Millisecond
)

// Shutdown gives all steps before Pool.Close one deadline. A canceled caller does not skip a step, because the
// last sweep takes the imported logins out of the files of the headless browsers.
func (m *Manager) Shutdown(ctx context.Context) error {
	m.mu.Lock()
	m.closed = true
	for lease, timer := range m.cfg.Runtime.state.delayed {
		timer.Stop()
		delete(m.cfg.Runtime.state.delayed, lease)
	}
	for _, t := range m.tabs {
		if t.opening && t.restore != nil {
			t.restore.cancel()
		}
	}
	m.mu.Unlock()
	ctx, cancel := context.WithDeadline(context.WithoutCancel(ctx), m.shutdownDeadline(ctx))
	defer cancel()
	// A page close has its own limit. The deadline also ends the one that is still active, and so does the return
	// of this shutdown.
	defer m.end()
	defer context.AfterFunc(ctx, m.end)()
	err := errors.Join(
		m.waitCleanup(ctx),
		m.checkpointRuntime(ctx, time.Time{}),
		m.closeRuntime(ctx),
		m.closeMatching(ctx, func(*liveTab) bool { return true }, false),
		m.sweepIdleLogins(ctx),
	)
	switch open, known := m.cfg.Runtime.state.leases.openLogins(); {
	case !known:
		slog.WarnContext(ctx, "The browser stopped, but it does not know if an imported login is still in a file.")
	case open > 0:
		slog.WarnContext(ctx, "The browser stopped before it could take each imported login out of its file.",
			"jars", open)
	}
	if m.cfg.Pool != nil {
		err = errors.Join(err, m.cfg.Pool.Close())
	}
	return errors.Join(err, m.cfg.Installer.Close())
}

// shutdownDeadline leaves time for Pool.Close. A caller with no deadline gives the time of one page close. If the
// time of the caller is too short for the last sweep, the sweep uses the time of Pool.Close, but it never passes a
// deadline that is still in the future.
func (m *Manager) shutdownDeadline(ctx context.Context) time.Time {
	now := time.Now()
	deadline, ok := ctx.Deadline()
	if !ok {
		return now.Add(m.cfg.Runtime.CleanupTimeout)
	}
	late := now.Add(lateShutdownTime)
	if early := deadline.Add(-poolCloseTime); early.After(late) {
		return early
	}
	if deadline.After(now) && deadline.Before(late) {
		return deadline
	}
	return late
}

// waitCleanup joins each page close and each runtime switch that is still active.
func (m *Manager) waitCleanup(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		m.cleanup.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("wait for the browser cleanup: %w", ctx.Err())
	}
}
