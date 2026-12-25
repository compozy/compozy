package browser

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/browser/cdp"
)

const (
	rendererCrashed   = "Inspector.targetCrashed"
	eventStreamClosed = "driver event stream closed"
	eventQueueFull    = "event queue overflow"
)

// A navigation can cancel a paused request. An unpublished page must still pass its first guard.
func (t *liveTab) canceledFetch(method string, err error) bool {
	if method != cdpFetchRequestPaused || !cdp.IsCanceledFetchReply(err) || t.manager == nil {
		return false
	}
	t.manager.mu.Lock()
	defer t.manager.mu.Unlock()
	return t.ready && t.manager.tabs[t.id] == t
}

// targetFailed matches the errors of one target. The connection to the browser stays usable.
func targetFailed(err error) bool {
	if errors.Is(err, cdp.ErrTargetDetached) || errors.Is(err, cdp.ErrTargetCrashed) ||
		errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	_, refused := errors.AsType[*cdp.CommandError](err)
	return refused
}

// survives reports whether the tab continues after an event that it could not handle. A frame, a worker
// or a popup can go away or refuse a command at any time, and its paused request stays paused.
func (t *liveTab) survives(ctx context.Context, e CDPEvent, err error) bool {
	if t.canceledFetch(e.Method, err) || errors.Is(err, cdp.ErrTargetDetached) || errors.Is(err, cdp.ErrTargetCrashed) {
		return true
	}
	// A denied response stops the main page. The tab cannot continue without that stop.
	if e.SessionID == "" || e.Method == cdpNetworkResponseReceived || !targetFailed(err) {
		return false
	}
	slog.WarnContext(ctx, "Cannot process an event of a browser child target.", fieldTabID, t.id,
		"method", e.Method, "error", pageFailure(err))
	return true
}

// The renderer stopped, but Chromium keeps the target and its history. A reload starts another renderer.
func (t *liveTab) rendererStopped(ctx context.Context) {
	t.mu.Lock()
	// The browser process continues a navigation that the server has not answered yet.
	if t.info.Runtime != RuntimeHeadless || t.pendingNavigationLocked() != nil {
		t.mu.Unlock()
		return
	}
	for key := range t.requests {
		if strings.HasPrefix(key, "/") {
			delete(t.requests, key)
			t.networkAt = time.Now()
		}
	}
	t.nav.documentRequest = ""
	t.nav.retryURL = ""
	t.nav.awaitingStart = false
	t.info.Loading = false
	t.info.LoadError = &TabLoadError{Code: loadCrashed, URL: journalLocation(t.info.URL, t.values)}
	t.mu.Unlock()
	slog.WarnContext(ctx, "The renderer of the browser page stopped.", fieldTabID, t.id)
	t.notifyNavigation()
}

// The renderer cannot report its address after a crash. The history of the browser process keeps it.
func (t *liveTab) crashedTarget(ctx context.Context, epoch uint64, guard NavGuard) (historyTarget, error) {
	var h pageHistory
	if err := t.callPage(ctx, "", epoch, getHistory, nil, &h); err != nil {
		return historyTarget{}, driverError(err)
	}
	if h.CurrentIndex < 0 || h.CurrentIndex >= len(h.Entries) {
		return historyTarget{}, invalidAction()
	}
	address := h.Entries[h.CurrentIndex].URL
	return historyTarget{url: address, reloadGET: true}, guard.CheckURL(ctx, address, true)
}

func (t *liveTab) crashed() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.info.LoadError != nil && t.info.LoadError.Code == loadCrashed
}

// Page errors can include URLs and script output. Log only known codes,
// transport errors and command names, even for wrapped errors.
func pageFailure(err error) string {
	if cmd, ok := errors.AsType[*cdp.CommandError](err); ok {
		return cmd.Error()
	}
	for _, known := range []error{
		cdp.ErrTargetDetached, cdp.ErrTargetCrashed,
		cdp.ErrDisconnected, cdp.ErrEventOverflow, cdp.ErrFrameTooLarge,
		context.Canceled, context.DeadlineExceeded, os.ErrClosed,
	} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	if e, ok := errors.AsType[*Error](driverError(err)); ok {
		return string(e.Code)
	}
	return fmt.Sprintf("%T", err)
}

// The manager owns cleanup because stopping the driver joins this worker. The cause must not
// contain page data: the journal and the caller of a closed tab read it.
func (t *liveTab) failEventWorker(life context.Context, cause string) {
	m := t.manager
	if life.Err() != nil || m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	defer t.cancel()
	if m.closed || m.tabs[t.id] != t || !t.ready || m.stoppingLocked(t) {
		// Open and runtime switches check driverStopped before publishing the tab.
		return
	}
	t.closeCause = cause
	m.retireFailedTabLocked(life, t)
}

// failPopup closes a popup that Chromium could not start. If the popup already went away,
// its detach event closes the tab.
func (t *liveTab) failPopup(ctx context.Context, opener string, err error) {
	if errors.Is(err, cdp.ErrTargetDetached) {
		return
	}
	cause := pageFailure(err)
	slog.WarnContext(ctx, "Cannot start the browser popup.", fieldTabID, t.id, "opener_tab_id", opener, "error", cause)
	t.manager.mu.Lock()
	t.closeCause = cause
	t.manager.mu.Unlock()
	t.retirePopup(CloseCrashed)
}

// Reserve the failed tab before the worker exits. Cleanup can wait for the profile lease.
func (m *Manager) retireFailedTabLocked(life context.Context, t *liveTab) {
	t.ready = false
	m.cleanup.Go(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(life), 10*time.Second)
		defer cancel()
		m.mu.Lock()
		if m.tabs[t.id] != t {
			m.mu.Unlock()
			return
		}
		var err error
		if t.snapshot().Runtime == RuntimeDesktop {
			err = m.desktopDetachedLocked(ctx, t)
		} else {
			err = m.closeTabLocked(ctx, t, CloseCrashed)
		}
		if err != nil {
			slog.WarnContext(ctx, "Cannot retire the failed browser tab.", fieldTabID, t.id, "error", err)
		}
	})
}
