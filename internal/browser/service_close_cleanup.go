package browser

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

func (m *Manager) cleanupClosedTab(ctx context.Context, t *liveTab, unloading bool) {
	if !unloading {
		// Reserve the final cookie export before a new page can acquire the profile.
		release, err := m.holdLastCheckpoint(ctx, t)
		if t.lease != nil {
			t.lease.markClosing(t.pageKey(), nil)
		}
		if err != nil {
			m.reportCloseCleanup(ctx, t, "cookie_checkpoint", err)
		}
		if release != nil {
			release()
		}
	}
	if err := t.stopPage(ctx); err != nil {
		m.reportCloseCleanup(ctx, t, "page_stop", err)
	}
	if unloading {
		return
	}
	m.cleanup.Go(func() {
		clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), m.cfg.Runtime.CleanupTimeout)
		defer cancel()
		if err := t.stopLeasedDriver(clean); err != nil {
			m.reportCloseCleanup(clean, t, "driver_stop", err)
		}
	})
}

func (m *Manager) reportCloseCleanup(ctx context.Context, t *liveTab, phase string, err error) {
	slog.WarnContext(ctx, "Browser close cleanup failed.", fieldTabID, t.id, "phase", phase, "error", err)
	if t.profile.Ephemeral || m.cfg.Journal == nil {
		return
	}
	clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	entry := JournalEntry{Kind: "cleanup", Outcome: journalFailed, ErrorCode: browserCloseFailed,
		Summary: "The tab closed. The daemon could not finish cleanup.", Detail: &JournalDetail{Action: phase}}
	info := t.snapshot()
	info.URL, info.Title = "", ""
	if err := t.recordAt(clean, t.systemActor(), &info, entry); err != nil && !errors.Is(err, context.Canceled) {
		slog.WarnContext(clean, "Cannot record browser cleanup failure.", fieldTabID, t.id, "error", err)
	}
}

func (t *liveTab) stopLeasedDriver(ctx context.Context) error {
	t.stopOnce.Do(func() {
		t.driverCloseErr = t.closeDriver(ctx)
		if t.lease == nil {
			return
		}
		if done := t.failedCloseProcess(); done != nil {
			t.lease.markClosing(t.pageKey(), done)
			return
		}
		t.lease.Release(t.pageKey())
	})
	return t.driverCloseErr
}

func (t *liveTab) failedCloseProcess() <-chan struct{} {
	if driver, ok := t.driver.(interface{ ProcessDone() <-chan struct{} }); ok && t.driverCloseErr != nil {
		return driver.ProcessDone()
	}
	return nil
}
