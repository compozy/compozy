package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/browser/cdp"
)

const maxPageHistoryEntries = 50

type HistoryEntry struct {
	URL   string `json:"url"`
	Title string `json:"title"`
}

// PagePosition excludes Chromium state, form data and request bodies.
type PagePosition struct {
	Entries []HistoryEntry `json:"entries"`
	Index   int            `json:"index"`
	ScrollX float64        `json:"scroll_x"`
	ScrollY float64        `json:"scroll_y"`
}

func (p PagePosition) current(url string) bool {
	return p.Index >= 0 && p.Index < len(p.Entries) && p.Entries[p.Index].URL == url
}

func (p PagePosition) bounded() PagePosition {
	if p.Index < 0 || p.Index >= len(p.Entries) {
		return PagePosition{}
	}
	for len(p.Entries) > 0 {
		if len(p.Entries) <= maxPageHistoryEntries {
			raw, err := json.Marshal(p)
			if err == nil && len(raw) <= 64<<10 {
				return p
			}
		}
		if p.Index >= len(p.Entries)-1-p.Index {
			p.Index--
			p.Entries = p.Entries[1:]
		} else {
			p.Entries = p.Entries[:len(p.Entries)-1]
		}
	}
	return PagePosition{}
}

func decodePosition(raw, url string) *PagePosition {
	var p PagePosition
	if len(raw) > 64<<10 || json.Unmarshal([]byte(raw), &p) != nil || !p.current(url) {
		return nil
	}
	p = p.bounded()
	if len(p.Entries) == 0 {
		return nil
	}
	return &p
}

func (p *PagePosition) encode() string {
	if p == nil {
		return "{}"
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return "{}"
	}
	return string(raw)
}

type tabHistory struct {
	// A replacement guest has no document behind the restored error card.
	recovered     *TabLoadError
	before, after []HistoryEntry
	live          PagePosition
	restoring     *PagePosition
	lastID        int
	initialBlank  *int
	pendingBlank  bool
	crossing      bool
}

func (h *tabHistory) restore(p *PagePosition) {
	*h = tabHistory{}
	if p == nil {
		return
	}
	h.before = slices.Clone(p.Entries[:p.Index])
	h.after = slices.Clone(p.Entries[p.Index+1:])
	h.live = PagePosition{Entries: []HistoryEntry{p.Entries[p.Index]}, ScrollX: p.ScrollX, ScrollY: p.ScrollY}
	h.restoring = p
}

func (h *tabHistory) full() PagePosition {
	p := h.live
	p.Entries = slices.Concat(h.before, p.Entries, h.after)
	p.Index += len(h.before)
	return p
}

func (t *liveTab) positionLocked() *PagePosition {
	if t.profile.Ephemeral {
		return nil
	}
	p := t.nav.history.full()
	if !p.current(t.info.URL) {
		return nil
	}
	for i, e := range p.Entries {
		p.Entries[i] = HistoryEntry{URL: t.values.Scrub(e.URL), Title: t.values.Scrub(e.Title)}
	}
	p.Entries[p.Index].Title = t.values.Scrub(t.info.Title)
	p = p.bounded()
	if len(p.Entries) == 0 {
		return nil
	}
	return &p
}

func (t *liveTab) savedPosition() *PagePosition {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.positionLocked()
}

func (m *Manager) flushHistory(ctx context.Context, t *liveTab) error {
	t.mu.Lock()
	pending := t.nav.pendingVisit
	version := t.pageVersionLocked()
	t.mu.Unlock()
	if pending {
		work, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		t.refreshHistory(work, version.navigation)
		return m.persist(ctx, t, saveDisplay)
	}
	if err := t.nav.save.LockContext(ctx); err != nil {
		return err
	}
	t.nav.save.Unlock()
	return nil
}

func (t *liveTab) saveScroll(ctx context.Context) {
	if t.profile.Ephemeral || t.driver == nil {
		return
	}
	t.mu.Lock()
	version := t.pageVersionLocked()
	t.mu.Unlock()
	work, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	t.refreshHistory(work, version.navigation)
	var offset struct {
		X, Y float64
		URL  string
	}
	if t.read(work, "({x:scrollX,y:scrollY,url:location.href})", &offset) != nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pageVersionLocked() == version && t.values.Scrub(offset.URL) == t.info.URL {
		t.nav.history.live.ScrollX, t.nav.history.live.ScrollY = offset.X, offset.Y
	}
}

func (t *liveTab) deferOpeningScroll(p *PagePosition) {
	if p == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.nav.openingID != t.info.NavigationID || t.info.LoadError != nil {
		return
	}
	// The history refresh can consume history.restoring before the last resource loads.
	t.nav.pendingScroll = p
	if !t.info.Loading {
		t.queueMetadata()
	}
}

func (t *liveTab) restoreScroll(ctx context.Context, p *PagePosition, deferred bool) error {
	if p == nil {
		return nil
	}
	t.mu.Lock()
	matches := t.nav.openingID == t.info.NavigationID && t.info.LoadError == nil && p.current(t.info.URL)
	t.mu.Unlock()
	if !matches {
		return nil
	}
	url, err := json.Marshal(p.Entries[p.Index].URL)
	if err != nil {
		return err
	}
	// Check the offsets and scroll in one task. The operator can move a visible page before load.
	expr := fmt.Sprintf(
		"location.href===%s && (%t || (scrollX===0 && scrollY===0)) && "+
			"(scrollTo({left:%g,top:%g,behavior:'instant'}),true)",
		url,
		!deferred,
		p.ScrollX,
		p.ScrollY,
	)
	var applied bool
	if err := t.read(ctx, expr, &applied); err != nil {
		slog.DebugContext(
			ctx,
			"Cannot restore the browser scroll position.",
			fieldTabID,
			t.id,
			"error",
			pageFailure(err),
		)
		return err
	}
	return nil
}

// keepPendingScroll lets a later refresh of the same page restore the position again.
func (t *liveTab) keepPendingScroll(version pageVersion, p *PagePosition) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if version == t.pageVersionLocked() && t.nav.pendingScroll == nil {
		t.nav.pendingScroll = p
	}
}

func (t *liveTab) hasNativePosition() bool {
	guest, ok := t.driver.(interface{ Supports(string) bool })
	return ok && guest.Supports("page_position")
}

var errOpeningSignIn = errors.New("the first page requires sign-in")

func openingWaitEnded(ctx context.Context, err error) bool {
	if errors.Is(err, &Error{Code: ErrorCodeNavigationBlocked}) {
		return false
	}
	return errors.Is(context.Cause(ctx), errOpeningSignIn) || errors.Is(context.Cause(ctx), cdp.ErrOpenPublished) ||
		errors.Is(err, context.DeadlineExceeded) || errors.Is(err, &Error{Code: ErrorCodeTimeout})
}

// The desktop guest needs a blank document if Stop interrupts its first GET.
// A streamed target already has one. Neither document is the saved page.
func (t *liveTab) markStoppingWake(id uint64, stopping bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if id == t.info.NavigationID && t.awaitingFirstCommitLocked() && t.info.URL != blankURL &&
		(t.restore != nil || t.nav.history.restoring != nil) {
		t.nav.stoppedWake = stopping
	}
}

func (t *liveTab) stoppedPosition() historyTarget {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.info.LoadError != nil && t.info.LoadError == t.nav.history.recovered {
		return historyTarget{url: t.nav.retryURL}
	}
	if !t.nav.stoppedWake {
		return historyTarget{}
	}
	return historyTarget{url: t.info.URL, saved: t.positionLocked()}
}

func (t *liveTab) retryWake(ctx context.Context, epoch, revision uint64, target historyTarget) error {
	t.mu.Lock()
	if revision != t.info.NavigationID {
		t.mu.Unlock()
		return errReplacedNavigation
	}
	t.nav.openingID = revision
	t.nav.stoppedWake = true
	t.mu.Unlock()
	if target.saved == nil {
		return t.navigateURL(ctx, epoch, target.url)
	}
	// Replace the guest's fallback entry and keep both saved history ranges.
	if err := t.navigateHistory(ctx, epoch, target); err != nil {
		return err
	}
	if target.saved.current(target.url) {
		t.deferOpeningScroll(target.saved)
	}
	return nil
}

type openingWait struct {
	cancel context.CancelCauseFunc
	early  bool
}

func (t *liveTab) awaitingFirstCommitLocked() bool {
	return t.nav.openingID != 0 && t.nav.openingID == t.info.NavigationID && t.nav.committedID != t.nav.openingID
}

// A server can accept a request without sending the first byte. The main
// request has passed the guard, so the viewer can now show the URL and Stop.
func (t *liveTab) releaseOpenLocked() {
	if w := t.nav.openWait; w != nil && w.early && t.nav.openingID != 0 {
		w.cancel(cdp.ErrOpenPublished)
	}
}

func (t *liveTab) releaseGuardedOpen(frame string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if frame != "" && frame == t.media.mainFrameID {
		t.releaseOpenLocked()
	}
}

// Leave the guest at its attachment document. Only an explicit navigation
// can issue a request for the failed address or the previous document.
func (t *liveTab) restoreDesktopFailure(r OpenRequest) {
	t.mu.Lock()
	defer t.mu.Unlock()
	failure := r.desktopFailure
	t.info.LoadError = &TabLoadError{Code: failure.Code, URL: failure.URL}
	t.info.URL = r.URL
	t.info.Loading = false
	t.nav.retryURL = failure.RetryURL
	t.nav.history.restore(r.position)
	t.nav.history.restoring = nil
	t.nav.history.recovered = t.info.LoadError
	t.info.CanGoBack = (r.URL != blankURL && r.URL != failure.RetryURL) || r.position != nil && r.position.Index > 0
	t.info.CanGoForward = r.position != nil && r.position.Index+1 < len(r.position.Entries)
}

// The guest has no live history yet. A new navigation must retain the
// previous document as a Back entry until Chromium has a page of its own.
func (t *liveTab) leaveRecoveredFailureLocked(n *navigationAttempt) {
	h := &t.nav.history
	if h.recovered == nil {
		return
	}
	// Another attempt at the page that failed replaces its entry. A different address adds one.
	leaves := t.info.URL != t.nav.retryURL ||
		n != nil && n.address != "" && t.values.Scrub(n.address) != t.nav.retryURL
	if t.info.LoadError == h.recovered && leaves && t.info.URL != blankURL {
		h.before = append(h.before, HistoryEntry{URL: t.info.URL, Title: t.info.Title})
		h.live = PagePosition{}
		h.after = nil
	}
	h.recovered = nil
}

func (t *liveTab) acceptRecoveryBlankLocked(method string, p pageEvent) bool {
	if t.info.LoadError == nil || t.info.LoadError != t.nav.history.recovered {
		return false
	}
	raw := p.URL
	if method == cdpPageFrameNavigated {
		if p.Frame.ParentID != "" {
			return false
		}
		raw = p.Frame.URL
	}
	if raw != blankURL && !strings.HasPrefix(raw, blankURL+"#tab=") {
		return false
	}
	if method == cdpPageFrameNavigated {
		t.media.mainFrameID = p.Frame.ID
		t.commitStreamLocked(p)
	}
	return true
}

func (t *liveTab) recoveredHistoryLocked(direction string) *PagePosition {
	if t.info.LoadError == nil || t.info.LoadError != t.nav.history.recovered {
		return nil
	}
	p := t.nav.history.full()
	if !p.current(t.info.URL) {
		p = PagePosition{Entries: []HistoryEntry{{URL: t.info.URL, Title: t.info.Title}}}
	}
	if direction == directionForward {
		p.Index++
	} else if t.info.URL == t.nav.retryURL || t.info.URL == blankURL {
		p.Index--
	}
	if p.Index < 0 || p.Index >= len(p.Entries) {
		return nil
	}
	return &p
}

// Chromium keeps the first request when only the caller's wait ends.
func (t *liveTab) openDocument(ctx context.Context, r OpenRequest) error {
	if r.desktopFailure != nil {
		t.restoreDesktopFailure(r)
		return nil
	}
	if r.position != nil && t.hasNativePosition() {
		if guest, ok := t.driver.(interface {
			RestorePage(context.Context, *PagePosition) error
		}); ok {
			id, err := t.beginNavigation(ctx)
			if err != nil {
				return err
			}
			t.mu.Lock()
			t.nav.openingID = id
			t.mu.Unlock()
			// The guest restores scroll. Publish now so Stop can interrupt the saved GET.
			return guest.RestorePage(ctx, r.position)
		}
	}
	if t.restore != nil && t.owner.Kind == ActorHuman && t.owner.IsOperator {
		r.Readiness = readinessNone
	}
	return t.openAddress(ctx, r)
}

func (t *liveTab) openAddress(ctx context.Context, r OpenRequest) error {
	if r.URL != blankURL {
		deadline, finish := context.WithTimeoutCause(ctx, defaultNavigationMS*time.Millisecond, cdp.ErrOpenPublished)
		defer finish()
		work, cancel := context.WithCancelCause(deadline)
		defer cancel(nil)
		t.mu.Lock()
		t.nav.openWait = &openingWait{cancel: cancel, early: r.Readiness == readinessNone}
		t.mu.Unlock()
		nav := NavigateRequest{URL: r.URL, Readiness: r.Readiness}
		_, err := t.navigate(work, 1, nav, t.manager.cfg.Guard)
		t.mu.Lock()
		t.nav.openWait = nil
		started := t.nav.openingID != 0
		t.mu.Unlock()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if started && openingWaitEnded(work, err) {
				t.deferOpeningScroll(r.position)
				return nil
			}
			return err
		}
		if r.Readiness == readinessNone {
			t.deferOpeningScroll(r.position)
			return nil
		}
	}
	if err := t.restoreScroll(ctx, r.position, false); err != nil {
		t.deferOpeningScroll(r.position)
	}
	return nil
}
