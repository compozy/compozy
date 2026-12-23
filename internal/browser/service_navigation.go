package browser

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
)

func (t *liveTab) checkNavigation(ctx context.Context, cfg *ServiceConfig, req NavigationRequest) error {
	req.TabID = t.id
	t.mu.Lock()
	req.HomeSessionID = t.info.HomeSessionID
	t.mu.Unlock()
	req.Actor = t.owner
	// The desktop relay can request a guard before the tab has a controller.
	ready := true
	if m := t.manager; m != nil {
		m.mu.Lock()
		ready = t.ready
		m.mu.Unlock()
	}
	if ready {
		t.mu.Lock()
		req.FromURL = t.info.URL
		t.mu.Unlock()
		c := t.control
		c.mu.Lock()
		if c.state.Owner != Unclaimed {
			req.Actor = c.owner
		}
		c.mu.Unlock()
	}
	if err := cfg.Guard.Check(ctx, req, cfg.Hooks); err != nil || cfg.PreNavigate == nil {
		return err
	}
	t.mu.Lock()
	tainted := t.info.VaultTainted
	t.mu.Unlock()
	return cfg.PreNavigate(ctx, req, tainted)
}

func (t *liveTab) blockedCount() uint64 { t.mu.Lock(); defer t.mu.Unlock(); return t.blocked }

func (t *liveTab) read(ctx context.Context, expression string, out any) error {
	var reply evaluateReply
	err := t.driver.Call(
		ctx,
		"",
		0,
		cdpEvaluate,
		map[string]any{fieldExpression: expression, fieldReturnByValue: true, fieldSilent: true},
		&reply,
	)
	if err != nil {
		return err
	}
	if reply.ExceptionDetails != nil {
		return invalidAction()
	}
	return json.Unmarshal(reply.Result.Value, out)
}

func (t *liveTab) metadata(ctx context.Context) (SnapshotPage, error) {
	t.mu.Lock()
	revision := t.info.NavigationID
	t.mu.Unlock()
	var state struct{ Title, URL, Text string }
	if err := t.read(
		ctx,
		"({title:document.title,url:location.href,text:document.body?.innerText?.slice(0,32768)||''})",
		&state,
	); err != nil {
		return SnapshotPage{}, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if revision == t.info.NavigationID && t.info.LoadError == nil && !strings.HasPrefix(state.URL, chromeErrorPrefix) {
		t.info.Title = t.values.Scrub(state.Title)
		t.info.URL = t.values.Scrub(state.URL)
	}
	return SnapshotPage{
		TabID:       t.id,
		URL:         t.info.URL,
		Title:       t.info.Title,
		Viewport:    t.info.pageViewport(),
		VisibleText: t.values.Scrub(state.Text),
	}, nil
}

func (t *liveTab) navigate(
	ctx context.Context,
	epoch uint64,
	r NavigateRequest,
	guard NavGuard,
) (NavigateResult, error) {
	result := NavigateResult{TabID: t.id}
	if r.TimeoutMS < 0 {
		return result, invalidAction()
	}
	if r.TimeoutMS == 0 {
		r.TimeoutMS = 30000
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(min(r.TimeoutMS, 120000))*time.Millisecond)
	defer cancel()
	before := t.blockedCount()
	var revision uint64
	var err error
	switch {
	case r.Reload && r.URL == "" && r.Direction == "":
		revision, err = t.beginNavigation(ctx)
		if err != nil {
			return result, driverError(err)
		}
		err = t.driver.Call(ctx, "", epoch, "Page.reload", nil, nil)
	case (r.Direction == "back" || r.Direction == directionForward) && r.URL == "" && !r.Reload:
		entryID, historyErr := t.historyEntry(ctx, epoch, r.Direction, guard)
		if historyErr != nil {
			return result, historyErr
		}
		revision, err = t.beginNavigation(ctx)
		if err != nil {
			return result, driverError(err)
		}
		err = t.driver.Call(
			ctx,
			"",
			epoch,
			"Page.navigateToHistoryEntry",
			map[string]int{"entryId": entryID},
			nil,
		)
	case r.URL != "" && !r.Reload && r.Direction == "":
		if err := guard.CheckURL(ctx, r.URL, true); err != nil {
			return result, err
		}
		revision, err = t.beginNavigation(ctx)
		if err != nil {
			return result, driverError(err)
		}
		err = t.navigateURL(ctx, epoch, r.URL)
	default:
		return result, invalidAction()
	}
	return t.navigationResult(ctx, r, result, before, revision, err)
}

func (t *liveTab) navigateURL(ctx context.Context, epoch uint64, url string) error {
	page, ok := t.driver.(*headlessPage)
	if !ok {
		return t.driver.Call(ctx, "", epoch, "Page.navigate", map[string]string{fieldURL: url}, nil)
	}
	err := page.Navigate(ctx, "", epoch, url)
	// A captured document ends with a 204. Only its own loader can report this expected abort.
	if abort, ok := errors.AsType[*headless.NavigationAborted](err); ok && abort.LoaderID != "" {
		t.mu.Lock()
		defer t.mu.Unlock()
		if abort.LoaderID == t.media.capturedLoaderID {
			return nil
		}
	}
	return err
}

func navigationErrorCode(err error) string {
	if nav, ok := errors.AsType[*headless.NavigationError](err); ok {
		return networkCode(nav.Code)
	}
	if nav, ok := errors.AsType[*DesktopNavigationError](err); ok {
		return networkCode(nav.Code)
	}
	if _, ok := errors.AsType[*headless.NavigationAborted](err); ok {
		return loadAborted
	}
	return loadFailed
}

func (t *liveTab) navigationResult(
	ctx context.Context,
	r NavigateRequest,
	result NavigateResult,
	before, revision uint64,
	err error,
) (NavigateResult, error) {
	blocked := before != t.blockedCount()
	defer t.finishNavigation(revision, r.Readiness != readinessNone || err != nil || blocked)
	if blocked {
		return result, navigationBlocked()
	}
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
			return result, driverError(err)
		}
		result.LoadError = "Chromium could not load the page."
		result.URL = t.values.Scrub(r.URL)
		t.mu.Lock()
		if t.info.NavigationID == revision {
			if result.URL == "" {
				result.URL = t.info.URL
			}
			t.info.LoadError = &TabLoadError{Code: navigationErrorCode(err), URL: journalLocation(result.URL, t.values)}
			t.nav.retryURL = result.URL
		}
		t.mu.Unlock()
		return result, nil
	}
	if r.Readiness != readinessNone {
		if err := t.until(ctx, func() (bool, error) {
			var state string
			if err := t.read(ctx, "document.readyState", &state); err != nil {
				return false, err
			}
			return (state == "complete" || state == "interactive" && r.Readiness == readinessContent) &&
				(r.Readiness != "network_idle" || t.idle()), nil
		}); err != nil {
			return result, err
		}
	}
	page, err := t.metadata(ctx)
	if err != nil {
		return result, err
	}
	t.refreshHistory(ctx, revision)
	result.Title = page.Title
	result.URL = page.URL
	t.mu.Lock()
	result.HTTPStatus = t.status
	t.mu.Unlock()
	return result, nil
}

func (m *Manager) Navigate(ctx context.Context, a Actor, id string, r NavigateRequest) (out NavigateResult, err error) {
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return out, err
	}
	if r.Direction == "stop" {
		return t.stopNavigation(ctx, a, r)
	}
	if r.NavigationID != 0 {
		return out, invalidAction()
	}
	return m.navigatePage(ctx, a, t, r)
}

func (m *Manager) navigatePage(
	ctx context.Context,
	a Actor,
	t *liveTab,
	r NavigateRequest,
) (out NavigateResult, err error) {
	err = t.mutatePage(ctx, a, func(ctx context.Context, epoch uint64) error {
		var err error
		out, err = t.navigate(ctx, epoch, r, m.cfg.Guard)
		if err != nil {
			return err
		}
		return m.persist(ctx, t, saveNavigation)
	})
	return out, err
}

func (t *liveTab) historyEntry(ctx context.Context, epoch uint64, direction string, guard NavGuard) (int, error) {
	var h pageHistory
	if err := t.driver.Call(ctx, "", epoch, getHistory, nil, &h); err != nil {
		return 0, err
	}
	index := h.CurrentIndex - 1
	if direction == directionForward {
		index += 2
	}
	if index < 0 || index >= len(h.Entries) {
		return 0, invalidAction()
	}
	if err := guard.CheckURL(ctx, h.Entries[index].URL, true); err != nil {
		return 0, err
	}
	return h.Entries[index].ID, nil
}

const (
	directionForward  = "forward"
	chromeErrorPrefix = "chrome-error:"
	frameLoading      = "Page.frameStartedLoading"
	frameStopped      = "Page.frameStoppedLoading"
	getHistory        = "Page.getNavigationHistory"
)

type pageHistory struct {
	CurrentIndex int
	Entries      []struct {
		ID  int
		URL string
	}
}

// A link click does not call Navigate. Only the active main document can set the page error.
func (t *liveTab) finishRequestLocked(key string, entry LogEntry) {
	if t.nav.documentRequest != key {
		return
	}
	t.nav.documentRequest = ""
	if entry.ErrorText == "" || entry.ErrorText == loadAborted {
		return
	}
	t.info.Loading = false
	t.info.LoadError = &TabLoadError{Code: networkCode(entry.ErrorText), URL: journalLocation(entry.URL, t.values)}
	t.nav.retryURL = t.values.Scrub(entry.URL)
}

type tabNavigation struct {
	retryURL        string
	published       navigationState
	documentRequest string
	command         displayMutex
	refresh         chan struct{}
	save            displayMutex
	savedURL        string
	savedTitle      string
	titleSynced     bool // Display saves write the tab but skip the recent address.
	visitGeneration uint64
	pendingVisit    bool // Protected by liveTab.mu. A title notice can share the queued refresh.
	awaitingStart   bool
}

func (t *liveTab) beginNavigation(ctx context.Context) (uint64, error) {
	// Wait for any pending capture without blocking Stop. A timeout must
	// leave the current navigation and its loading state unchanged.
	metrics := &t.media.viewport.metricsMu
	if err := metrics.LockContext(ctx); err != nil {
		return 0, err
	}
	defer metrics.Unlock()
	if err := t.nav.command.LockContext(ctx); err != nil {
		return 0, err
	}
	defer t.nav.command.Unlock()
	t.mu.Lock()
	if err := ctx.Err(); err != nil {
		t.mu.Unlock()
		return 0, err
	}
	t.info.NavigationID++
	t.nav.documentRequest = ""
	t.info.Loading = true
	t.info.LoadError = nil
	t.nav.retryURL = ""
	t.nav.awaitingStart = true
	revision := t.info.NavigationID
	t.mu.Unlock()
	t.notifyNavigation()
	return revision, nil
}

func (t *liveTab) startFrameLocked() {
	if !t.nav.awaitingStart {
		t.info.NavigationID++
	}
	t.nav.awaitingStart = false
	t.info.Loading = true
}

func (t *liveTab) finishNavigation(id uint64, complete bool) {
	defer t.notifyNavigation()
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.info.NavigationID == id && complete {
		t.info.Loading = false
		t.nav.awaitingStart = false
	}
}

// Stop cannot wait in the mutation queue behind the navigation that it must interrupt.
func (t *liveTab) stopNavigation(ctx context.Context, a Actor, r NavigateRequest) (NavigateResult, error) {
	var result NavigateResult
	if r.NavigationID == 0 || r.URL != "" || r.Reload || r.Readiness != "" {
		return result, invalidAction()
	}
	if err := t.nav.command.LockContext(ctx); err != nil {
		return result, err
	}
	defer t.nav.command.Unlock()
	c := t.control
	c.mu.Lock()
	allowed := (c.owns(a) || a.Kind == ActorHuman && c.state.Owner == Unclaimed) &&
		!c.state.Draining && !c.state.DevTools && !c.state.Annotating
	epoch := c.state.Epoch
	c.mu.Unlock()
	if !allowed {
		return result, controlLost()
	}
	view := t.snapshot()
	if view.NavigationID != r.NavigationID {
		return result, staleRef()
	}
	result = NavigateResult{TabID: t.id, URL: view.URL, Title: view.Title}
	if !view.Loading {
		return result, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := t.driver.Call(ctx, "", epoch, "Page.stopLoading", nil, nil); err != nil {
		return result, driverError(err)
	}
	t.mu.Lock()
	if t.info.NavigationID == r.NavigationID {
		t.info.NavigationID++
		t.nav.documentRequest = ""
		t.info.Loading = false
		t.nav.awaitingStart = false
	}
	t.mu.Unlock()
	t.notifyNavigation()
	return result, nil
}

func (t *liveTab) refreshHistory(ctx context.Context, id uint64) {
	var h pageHistory
	if err := t.driver.Call(ctx, "", 0, getHistory, nil, &h); err != nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.info.NavigationID != id {
		return
	}
	t.info.CanGoBack = h.CurrentIndex > 0 && h.CurrentIndex < len(h.Entries)
	t.info.CanGoForward = h.CurrentIndex >= 0 && h.CurrentIndex+1 < len(h.Entries)
}

func (t *liveTab) queueMetadata() {
	select {
	case t.nav.refresh <- struct{}{}:
	default:
	}
}

func (t *liveTab) watchMetadata(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.nav.refresh:
			refresh, cancel := context.WithTimeout(ctx, 3*time.Second)
			t.refreshCommittedPage(refresh)
			cancel()
		}
	}
}

func (t *liveTab) refreshCommittedPage(ctx context.Context) {
	m := t.manager
	if m == nil {
		return
	}
	t.mu.Lock()
	version := t.pageVersionLocked()
	blocked := t.info.LoadError != nil || t.info.PendingDialog != nil
	t.mu.Unlock()
	if blocked {
		return
	}
	defer t.notifyNavigation()
	t.refreshHistory(ctx, version.navigation)
	var state struct{ URL, Title string }
	if err := t.read(ctx, "({url:location.href,title:document.title.slice(0,1024)})", &state); err != nil {
		return
	}
	t.mu.Lock()
	url := t.values.Scrub(state.URL)
	firstPopup := t.info.OpenerTabID != "" && t.info.URL == blankURL && !strings.HasPrefix(url, chromeErrorPrefix)
	if version != t.pageVersionLocked() || t.info.LoadError != nil || (url != t.info.URL && !firstPopup) {
		t.mu.Unlock()
		return
	}
	if firstPopup && url != blankURL && !t.nav.pendingVisit {
		t.nav.trackVisit(true)
		version = t.pageVersionLocked()
	}
	t.info.Title = t.values.Scrub(state.Title)
	t.info.URL = url
	t.mu.Unlock()
	m.mu.Lock()
	current := m.tabs[t.id] == t && t.ready && !m.closed
	m.mu.Unlock()
	if current {
		if err := m.persistPage(ctx, t, saveTitle, &version); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "Cannot save the browser location.", fieldTabID, t.id)
		}
	}
}
