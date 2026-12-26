package browser

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/diagnostics"

	"github.com/compozy/compozy/internal/browser/cdp"
)

func (t *liveTab) queueMetadata() {
	select {
	case t.nav.refresh <- struct{}{}:
	default:
	}
}

type metadataRetry struct {
	version pageVersion
	err     error
}

// The read has a deadline. The transfer can finish later, even on another
// target. Keep only the most recent read and accept new events while it waits.
func (t *liveTab) watchMetadata(ctx context.Context) {
	var retry metadataRetry
	for {
		select {
		case <-ctx.Done():
			return
		case <-cdp.TakeoverDone(retry.err):
			t.retryMetadataAfterTakeover(ctx, retry.version, retry.err)
			retry = metadataRetry{}
		case <-t.nav.refresh:
			refresh, cancel := context.WithTimeout(ctx, 3*time.Second)
			retry = t.refreshCommittedPage(refresh)
			cancel()
		}
	}
}

// The observer sends only one event per title change.
func (t *liveTab) retryMetadataAfterTakeover(ctx context.Context, version pageVersion, err error) {
	generation, ok := cdp.WaitForTakeover(ctx, err)
	if !ok || t.driverStopped() || t.driver.DriverGeneration() != generation {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if version == t.pageVersionLocked() && t.info.LoadError == nil && t.info.PendingDialog == nil {
		t.queueMetadata()
	}
}

func (t *liveTab) refreshCommittedPage(ctx context.Context) metadataRetry {
	m := t.manager
	if m == nil {
		return metadataRetry{}
	}
	t.mu.Lock()
	version := t.pageVersionLocked()
	blocked := t.info.LoadError != nil || t.info.PendingDialog != nil
	t.mu.Unlock()
	if blocked {
		return metadataRetry{}
	}
	defer t.notifyNavigation()
	t.refreshHistory(ctx, version.navigation)
	var state struct{ URL, Title string }
	if err := t.read(ctx, "({url:location.href,title:document.title.slice(0,1024)})", &state); err != nil {
		if cdp.TakeoverDone(err) != nil {
			return metadataRetry{version: version, err: err}
		}
		if ctx.Err() == nil {
			slog.DebugContext(ctx, "Cannot read the browser title.", fieldTabID, t.id, "error", pageFailure(err))
		}
		return metadataRetry{}
	}
	scroll, applied := t.applyMetadata(&version, state.URL, state.Title)
	if !applied {
		return metadataRetry{}
	}
	var retry metadataRetry
	if err := t.restoreScroll(ctx, scroll, true); err != nil {
		t.keepPendingScroll(version, scroll)
		if cdp.TakeoverDone(err) != nil {
			retry = metadataRetry{version: version, err: err}
		}
	}
	m.mu.Lock()
	current := m.tabs[t.id] == t && t.ready && !m.closed
	m.mu.Unlock()
	if current {
		if err := m.persistPage(ctx, t, saveTitle, &version); err != nil && ctx.Err() == nil {
			slog.WarnContext(
				ctx,
				"Cannot save the browser location.",
				fieldTabID,
				t.id,
				"cause",
				diagnostics.FailureReason(err),
			)
		}
	}
	return retry
}

// applyMetadata stores a read only if it still describes the committed page. After the load, it also
// returns the scroll position that waits for this page.
func (t *liveTab) applyMetadata(version *pageVersion, rawURL, title string) (*PagePosition, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	url := t.values.Scrub(rawURL)
	firstPopup := t.info.OpenerTabID != "" && t.info.URL == blankURL && !strings.HasPrefix(url, chromeErrorPrefix)
	if *version != t.pageVersionLocked() || t.info.LoadError != nil || (url != t.info.URL && !firstPopup) {
		return nil, false
	}
	if firstPopup && url != blankURL && !t.nav.pendingVisit {
		t.nav.trackVisit(true)
		*version = t.pageVersionLocked()
	}
	t.info.Title = t.values.Scrub(title)
	t.info.URL = url
	var scroll *PagePosition
	if !t.info.Loading && t.nav.committedID == version.navigation {
		scroll, t.nav.pendingScroll = t.nav.pendingScroll, nil
	}
	return scroll, true
}
