package browser

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/ctxlock"
)

// blockedCount counts denied navigations. A denied request of a loaded page is only a failed request in the logs.
func (t *liveTab) blockedCount() uint64 { t.mu.Lock(); defer t.mu.Unlock(); return t.blocked }

func (t *liveTab) mainDocumentLocked(sid, resourceType, frame string) bool {
	return sid == "" && resourceType == resourceDocument && (frame == "" || frame == t.media.mainFrameID)
}

// denyResponse stops the page after a request reached an address that the guard denies.
func (t *liveTab) denyResponse(ctx context.Context, e CDPEvent, p pageEvent) error {
	t.mu.Lock()
	t.refused++
	if t.mainDocumentLocked(e.SessionID, p.Type, p.FrameID) {
		t.blocked++
	}
	key := t.requestKeyLocked(e, p.RequestID)
	entry := t.requests[key].LogEntry
	delete(t.requests, key)
	t.mu.Unlock()
	var logErr error
	if t.logs != nil {
		entry.Kind, entry.URL, entry.Status = logNetwork, p.Response.URL, p.Response.Status
		entry.Failed, entry.ErrorText = true, loadBlocked
		logErr = t.logs.Append(entry)
	}
	// Chromium stops only a complete page, not one frame of another renderer.
	return errors.Join(logErr, t.withActivePage(ctx, 0, retrySameTab, func(work context.Context) error {
		return t.driver.Call(work, "", 0, "Page.stopLoading", nil, nil)
	}))
}

func (t *liveTab) blockedDocument() *TabLoadError {
	if failure := t.snapshot().LoadError; failure != nil && failure.Code == loadBlocked {
		return failure
	}
	return &TabLoadError{Code: loadBlocked}
}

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
	placeholder := state.URL == blankURL && (t.nav.stoppedWake || t.awaitingFirstCommitLocked())
	if revision == t.info.NavigationID && t.info.LoadError == nil && !placeholder &&
		!strings.HasPrefix(state.URL, chromeErrorPrefix) {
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

func (t *liveTab) navigationTarget(
	ctx context.Context, epoch uint64, r NavigateRequest, guard NavGuard,
) (historyTarget, error) {
	if r.Direction != "" {
		return t.historyEntry(ctx, epoch, r.Direction, guard)
	}
	target := historyTarget{url: r.URL}
	if r.Reload {
		target = t.stoppedPosition()
		if target.url == "" && t.crashed() {
			return t.crashedTarget(ctx, epoch, guard)
		}
		if target.url == "" {
			return t.reloadTarget(ctx, epoch, guard)
		}
	}
	return target, guard.CheckURL(ctx, target.url, true)
}

func (t *liveTab) navigate(
	ctx context.Context,
	epoch uint64,
	r NavigateRequest,
	guard NavGuard,
) (NavigateResult, error) {
	result := NavigateResult{TabID: t.id}
	if !r.validNavigation() {
		return result, invalidAction()
	}
	if r.TimeoutMS == 0 {
		r.TimeoutMS = defaultNavigationMS
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(min(r.TimeoutMS, 120000))*time.Millisecond)
	defer cancel()
	before := t.blockedCount()
	target, err := t.navigationTarget(ctx, epoch, r, guard)
	if err != nil {
		return result, err
	}
	if target.dismissed {
		return t.currentNavigation(), nil
	}
	if n := attemptFor(ctx); n != nil {
		t.mu.Lock()
		n.address = r.URL
		t.mu.Unlock()
	}
	revision, err := t.beginNavigation(ctx)
	if err != nil {
		return result, driverError(err)
	}
	switch {
	case target.reloadGET:
		err = t.navigateURL(ctx, epoch, target.url)
	case r.Reload && target.url != "":
		err = t.retryWake(ctx, epoch, revision, target)
	case r.Reload:
		var params any
		if target.loader != "" {
			params = map[string]string{"loaderId": target.loader}
		}
		err = t.callPage(ctx, "", epoch, "Page.reload", params, nil)
	case r.Direction != "":
		err = t.navigateHistory(ctx, epoch, target)
	default:
		err = t.navigateURL(ctx, epoch, r.URL)
	}
	return t.completeNavigation(ctx, r, before, revision, err)
}

func (t *liveTab) completeNavigation(
	ctx context.Context,
	r NavigateRequest,
	before, revision uint64,
	err error,
) (NavigateResult, error) {
	if err == nil && r.URL == "" && before == t.blockedCount() {
		err = t.waitCommit(ctx, "")
	}
	if errors.Is(context.Cause(ctx), errReplacedNavigation) || errors.Is(err, errReplacedNavigation) {
		return t.currentNavigation(), nil
	}
	if n := attemptFor(ctx); n != nil && before == t.blockedCount() {
		t.mu.Lock()
		aborted, committed := n.aborted, n.committed
		t.mu.Unlock()
		// A command deadline leaves Chromium loading. Stop still needs this revision.
		if !aborted && !committed && errors.Is(err, context.DeadlineExceeded) {
			return t.currentNavigation(), driverError(err)
		}
		if err == nil {
			if aborted {
				t.finishNavigation(revision, true)
			}
			return t.currentNavigation(), nil
		}
	}
	return t.navigationResult(ctx, r, NavigateResult{TabID: t.id}, before, revision, err)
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
	t.mu.Lock()
	opening := t.nav.openWait != nil
	t.mu.Unlock()
	defer func() {
		if opening && !blocked && openingWaitEnded(ctx, err) {
			return
		}
		complete := r.Readiness != readinessNone && (!opening || r.Readiness != readinessDOM)
		t.finishNavigation(revision, complete || err != nil || blocked)
	}()
	if blocked {
		return result, navigationBlocked()
	}
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil || opening && openingWaitEnded(ctx, err) {
			return result, driverError(err)
		}
		result.LoadError = "Chromium could not load the page."
		result.URL = t.values.Scrub(r.URL)
		t.mu.Lock()
		if t.info.NavigationID == revision {
			if t.nav.retryURL != "" && t.info.LoadError != nil {
				result.URL = t.nav.retryURL
				t.mu.Unlock()
				return result, nil
			}
			if result.URL == "" {
				result.URL = t.info.URL
			}
			t.info.LoadError = &TabLoadError{Code: navigationErrorCode(err), URL: journalLocation(result.URL, t.values)}
			t.nav.retryURL = result.URL
		}
		t.mu.Unlock()
		return result, nil
	}
	if opening && r.Readiness == readinessNone {
		return t.currentNavigation(), nil
	}
	result, err = t.waitReady(ctx, r, revision)
	return result, err
}
func (t *liveTab) waitReady(ctx context.Context, r NavigateRequest, revision uint64) (NavigateResult, error) {
	result := NavigateResult{TabID: t.id}
	if r.Readiness != readinessNone {
		if err := t.until(ctx, func() (bool, error) {
			if t.snapshot().NavigationID != revision {
				return true, nil
			}
			var state string
			if err := t.read(ctx, "document.readyState", &state); err != nil {
				return false, err
			}
			return (state == "complete" || state == "interactive" && r.Readiness == readinessDOM) &&
				(r.Readiness != readinessIdle || t.idle()), nil
		}); err != nil {
			return result, err
		}
	}
	if t.snapshot().NavigationID != revision {
		return t.currentNavigation(), nil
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

const (
	directionForward  = "forward"
	chromeErrorPrefix = "chrome-error:"
	frameLoading      = "Page.frameStartedLoading"
	frameStopped      = "Page.frameStoppedLoading"
	cacheRestore      = "BackForwardCacheRestore"
	getHistory        = "Page.getNavigationHistory"
)

// A link click does not call Navigate. Only the active main document can set the page error.
func (t *liveTab) finishRequestLocked(key string, entry LogEntry) {
	if t.nav.documentRequest != key {
		return
	}
	t.nav.documentRequest = ""
	if entry.ErrorText != "" || entry.Status == 204 {
		t.settleLocked(t.nav.loader, true)
	}
	if entry.ErrorText == "" || entry.ErrorText == loadAborted {
		return
	}
	// Chromium adds a slash to a bare origin. Keep the address of a failed
	// first load identical to the command reply and the persisted tab.
	if entry.URL == t.info.URL+"/" && t.nav.certificates.challenge == nil {
		if requested, err := url.Parse(t.info.URL); err == nil && requested.RequestURI() == "/" {
			entry.URL = t.info.URL
		}
	}
	t.info.Loading = false
	t.info.LoadError = &TabLoadError{Code: networkCode(entry.ErrorText), URL: journalLocation(entry.URL, t.values)}
	t.nav.retryURL = t.values.Scrub(entry.URL)
}

type tabNavigation struct {
	openWait        *openingWait
	openingID       uint64
	pendingScroll   *PagePosition
	stoppedWake     bool
	paint           *paintFence
	paintOrder      uint64
	blankDocument   uint64
	certificates    tabCertificates
	wait            *serverRetry
	waited          uint64
	retrySince      time.Time
	history         tabHistory
	reload          tabReload
	loader          string
	attempt         *navigationAttempt
	stopping        chan struct{}
	document        uint64
	committedID     uint64
	retryURL        string
	published       navigationState
	documentRequest string
	command         ctxlock.Mutex
	refresh         chan struct{}
	save            ctxlock.Mutex
	savedURL        string
	savedTitle      string
	titleSynced     bool // Display saves write the tab but skip the recent address.
	visitGeneration uint64
	pendingVisit    bool // Protected by liveTab.mu. A title notice can share the queued refresh.
	awaitingStart   bool
}

func (t *liveTab) beginNavigation(ctx context.Context) (uint64, error) {
	t.mu.Lock()
	stop := t.nav.stopping
	t.mu.Unlock()
	if stop != nil {
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-stop:
		}
	}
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
	if !t.certificateRetryValidLocked(ctx) {
		t.mu.Unlock()
		return 0, errReplacedNavigation
	}
	t.nav.certificates.challenge = nil
	t.nav.retrySince = time.Time{}
	if w, ok := ctx.Value(retryKey{}).(*serverRetry); ok {
		if !w.currentLocked(t) {
			t.mu.Unlock()
			return 0, errReplacedNavigation
		}
		t.nav.retrySince = w.since
		t.endServerWaitLocked("connected")
	}
	t.nextNavigationLocked()
	t.leaveRecoveredFailureLocked(attemptFor(ctx))
	t.nav.stoppedWake = false
	if t.nav.openWait != nil {
		t.nav.openingID = t.info.NavigationID
	}
	if n := attemptFor(ctx); n != nil {
		n.revision = t.info.NavigationID
		n.previousLoader = t.nav.loader
	}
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

func (t *liveTab) nextNavigationLocked() {
	t.info.NavigationID++
	t.nav.pendingScroll = nil
}

func (t *liveTab) startFrameLocked() {
	if !t.nav.awaitingStart && t.pendingNavigationLocked() == nil {
		t.nav.certificates.challenge = nil
		t.nav.retrySince = time.Time{}
		t.nextNavigationLocked()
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

func (t *liveTab) trackNavigationLocked(e CDPEvent, p pageEvent) {
	if e.SessionID != "" {
		return
	}
	if t.acceptRecoveryBlankLocked(e.Method, p) {
		return
	}
	switch e.Method {
	case cdpPageFrameNavigated:
		if p.Frame.ParentID == "" {
			t.commitReloadLocked(p)
			t.media.mainFrameID = p.Frame.ID
			t.media.capturedLoaderID = ""
			t.pageContext = 0
			t.info.PendingFileChoosers = []FileChooser{}
			t.info.PendingDialog = nil
			if t.nav.stoppedWake && p.Frame.URL == blankURL {
				t.commitStreamLocked(p)
				return
			}
			t.nav.stoppedWake = false
			t.commitNavigationLocked(p)
			t.releaseOpenLocked()
			t.iconVersion++
			t.info.FaviconURL = ""
			t.nav.trackVisit(!strings.HasPrefix(p.Frame.URL, chromeErrorPrefix))
			if t.nav.pendingVisit {
				t.nav.certificates.challenge = nil
				t.info.URL = t.values.Scrub(p.Frame.URL)
				t.info.LoadError = nil
				t.nav.retryURL = ""
				t.info.Title = ""
			}
			t.queueMetadata()
		}
	case cdpPageNavigatedWithinDocument:
		if p.FrameID != "" && p.FrameID == t.media.mainFrameID {
			if n := t.nav.attempt; n != nil && n.loader == "" && n.historyURL != "" && n.historyURL == p.URL {
				t.settleLocked("", false)
				t.info.Loading = false
				t.nav.awaitingStart = false
			}
			t.info.URL = t.values.Scrub(p.URL)
			t.nav.trackVisit(true)
			t.nav.certificates.challenge = nil
			t.info.LoadError = nil
			t.nav.retryURL = ""
			t.queueMetadata()
		}
	}
}
