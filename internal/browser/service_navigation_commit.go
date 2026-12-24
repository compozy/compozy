package browser

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
)

type navigationKey struct{}

var errReplacedNavigation = errors.New("navigation superseded")

// The reader reserves the command before it enters either queue.
type navigationAttempt struct {
	actor          Actor
	address        string // Empty for Reload, Back and Forward.
	cancel         context.CancelCauseFunc
	revision       uint64
	loader         string
	previousLoader string
	awaitLoader    bool
	earlyCommit    string
	earlyStopped   bool
	historyURL     string
	done           chan struct{}
	committed      bool
	aborted        bool
}

func (t *liveTab) reserveNavigation(ctx context.Context, a Actor, stream bool) (context.Context, error) {
	c := t.control
	c.mu.Lock()
	if stream && !c.owns(a) {
		c.mu.Unlock()
		return ctx, denied()
	}
	if err := c.admitLocked(ctx, a, admitMutation); err != nil {
		return ctx, err
	}
	epoch := c.state.Epoch
	c.mu.Unlock()
	work, cancel := context.WithCancelCause(ctx)
	next := &navigationAttempt{actor: a, cancel: cancel, done: make(chan struct{})}
	t.mu.Lock()
	if !t.certificateRetryValidLocked(ctx) {
		t.mu.Unlock()
		cancel(nil)
		return ctx, changedCertificate()
	}
	if w, ok := ctx.Value(retryKey{}).(*serverRetry); ok {
		if !w.currentLocked(t) {
			t.mu.Unlock()
			cancel(nil)
			return ctx, staleRef()
		}
	} else {
		t.endServerWaitLocked("replaced")
	}
	old := t.nav.attempt
	t.nav.attempt = next
	if old != nil {
		old.cancel(errReplacedNavigation)
		if old.revision != 0 && !old.committed && !old.aborted {
			t.nav.documentRequest = ""
			t.nav.stopping = make(chan struct{})
			stop := t.nav.stopping
			t.workers.Go(func() {
				defer close(stop)
				life, finish := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
				defer finish()
				err := t.callPage(life, "", epoch, "Page.stopLoading", nil, nil)
				if err != nil && !errors.Is(err, errReplacedNavigation) {
					cancel(driverError(err))
				}
			})
		}
	}
	t.mu.Unlock()
	return context.WithValue(work, navigationKey{}, next), nil
}

func attemptFor(ctx context.Context) *navigationAttempt {
	n, ok := ctx.Value(navigationKey{}).(*navigationAttempt)
	if !ok {
		return nil
	}
	return n
}

func (t *liveTab) completeAttempt(ctx context.Context) {
	n := attemptFor(ctx)
	if n == nil {
		return
	}
	t.mu.Lock()
	if t.nav.attempt == n {
		t.nav.attempt = nil
	}
	t.mu.Unlock()
	n.cancel(nil)
}

func (s *Stream) PrepareNavigation(ctx context.Context, raw []byte) (context.Context, error) {
	select {
	case <-s.Replaced():
		return ctx, shownElsewhere()
	default:
	}
	var msg streamInput
	if s.viewer.mode != AttachOperate || json.Unmarshal(raw, &msg) != nil {
		return ctx, denied()
	}
	if err := s.validateFrame(opNavigate, &msg); err != nil {
		return ctx, err
	}
	if !msg.navigation().validNavigation() {
		return ctx, invalidAction()
	}
	return s.tab.reserveNavigation(ctx, s.viewer.actor, true)
}

func (msg streamInput) navigation() NavigateRequest {
	return NavigateRequest{URL: msg.URL, Reload: msg.Reload, Direction: msg.Direction, Readiness: readinessNone}
}

func (r NavigateRequest) validNavigation() bool {
	if r.NavigationID != 0 || r.TimeoutMS < 0 {
		return false
	}
	if r.Reload {
		return r.Direction == "" && r.URL == ""
	}
	if r.URL != "" {
		return r.Direction == ""
	}
	return r.Direction == "back" || r.Direction == directionForward
}

func (t *liveTab) currentNavigation() NavigateResult {
	t.mu.Lock()
	defer t.mu.Unlock()
	return NavigateResult{TabID: t.id, Title: t.info.Title, URL: t.info.URL, HTTPStatus: t.status}
}

func (t *liveTab) pendingNavigationLocked() *navigationAttempt {
	n := t.nav.attempt
	if n == nil || n.revision == 0 || n.revision != t.info.NavigationID || n.aborted || n.committed {
		return nil
	}
	return n
}

// Every real commit changes the visible document. Only the matching loader
// completes the command that owns the mutation queue.
func (t *liveTab) commitNavigationLocked(p pageEvent) {
	t.commitStreamLocked(p)
	loader := p.Frame.LoaderID
	if n := t.pendingNavigationLocked(); n != nil {
		if loader != "" && (loader == n.previousLoader || n.loader != "" && loader != n.loader) {
			return
		}
		// Page.navigate can reply after the commit, without a network event.
		if n.awaitLoader && n.loader == "" && loader != "" {
			n.earlyCommit = loader
			n.earlyStopped = false
			return
		}
	}
	t.acceptCommitLocked(loader, p.Type == cacheRestore)
}

func (t *liveTab) acceptCommitLocked(loader string, stopped bool) {
	t.settleLocked(loader, false)
	t.nav.loader = loader
	t.nav.committedID = t.info.NavigationID
	t.nav.awaitingStart = false
	if stopped {
		t.info.Loading = false
	}
}

// A stop has no loader ID. The previous page can finish while the next
// document still waits for its first byte.
func (t *liveTab) pendingFrameStopLocked() bool {
	n := t.pendingNavigationLocked()
	if n == nil {
		return false
	}
	n.earlyStopped = n.earlyCommit != ""
	return true
}

func (t *liveTab) settleLocked(loader string, aborted bool) {
	n := t.pendingNavigationLocked()
	if n == nil {
		return
	}
	if n.loader != "" && loader != "" && n.loader != loader {
		return
	}
	n.loader = loader
	n.committed = !aborted
	n.aborted = aborted
	close(n.done)
}

func (t *liveTab) waitCommit(ctx context.Context, loader string) error {
	n := attemptFor(ctx)
	if n == nil {
		return nil
	}
	t.mu.Lock()
	if loader != "" && n.loader != "" && n.loader != loader {
		t.mu.Unlock()
		return errReplacedNavigation
	}
	if loader != "" {
		n.loader = loader
		if n.earlyCommit == loader && t.pendingNavigationLocked() == n {
			t.acceptCommitLocked(loader, n.earlyStopped)
			defer t.finishUnpainted()
			defer t.notifyNavigation()
		}
	}
	t.mu.Unlock()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-n.done:
		return nil
	}
}

// Page.navigate omits the loader for a same-document navigation.
func (t *liveTab) navigateURL(ctx context.Context, epoch uint64, url string) error {
	// Open and runtime switches still need the headless renderer probe.
	if page, ok := t.driver.(*headlessPage); ok && attemptFor(ctx) == nil {
		err := page.Navigate(ctx, "", epoch, url)
		if _, aborted := errors.AsType[*headless.NavigationAborted](err); aborted {
			return nil
		}
		return err
	}
	if n := attemptFor(ctx); n != nil {
		t.mu.Lock()
		n.awaitLoader = true
		t.mu.Unlock()
	}
	var reply struct {
		LoaderID, ErrorText string
		IsDownload          bool
	}
	err := t.driver.Call(ctx, "", epoch, "Page.navigate", map[string]string{fieldURL: url}, &reply)
	if desktop, ok := errors.AsType[*DesktopNavigationError](err); ok {
		reply.LoaderID, reply.ErrorText = desktop.LoaderID, desktop.Code
		if desktop.Code == loadAborted {
			err = nil
		}
	}
	if err != nil {
		return err
	}
	if reply.IsDownload || reply.ErrorText == loadAborted {
		t.mu.Lock()
		t.settleLocked(reply.LoaderID, true)
		t.mu.Unlock()
		return nil
	}
	if reply.ErrorText != "" {
		return &headless.NavigationError{LoaderID: reply.LoaderID, Code: reply.ErrorText}
	}
	if reply.LoaderID != "" {
		return t.waitCommit(ctx, reply.LoaderID)
	}
	t.mu.Lock()
	t.settleLocked("", false)
	t.info.Loading = false
	t.nav.awaitingStart = false
	t.mu.Unlock()
	t.notifyNavigation()
	return nil
}

func readinessError(err error, committed bool) error {
	if e, ok := errors.AsType[*Error](err); ok && committed && e.Code == ErrorCodeTimeout {
		failure := *e
		failure.EffectMayHaveCommitted = new(true)
		return &failure
	}
	return err
}

func (m *Manager) Navigate(ctx context.Context, a Actor, id string, r NavigateRequest) (NavigateResult, error) {
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return NavigateResult{}, err
	}
	if r.Direction == "stop" {
		return t.stopNavigation(ctx, a, r)
	}
	if !r.validNavigation() {
		return NavigateResult{}, invalidAction()
	}
	out, _, err := m.navigatePage(ctx, a, t, r)
	return out, err
}

// navigatePage also says if the page loaded a new document. A replaced or aborted navigation is not an error, but
// it can leave the previous document.
func (m *Manager) navigatePage(
	ctx context.Context,
	a Actor,
	t *liveTab,
	r NavigateRequest,
) (out NavigateResult, committed bool, err error) {
	if r.TimeoutMS == 0 {
		r.TimeoutMS = defaultNavigationMS
	}
	ctx, finish := context.WithTimeout(ctx, time.Duration(min(r.TimeoutMS, 120000))*time.Millisecond)
	defer finish()
	ctx, err = t.reserveNavigation(ctx, a, false)
	if err != nil {
		return NavigateResult{}, false, err
	}
	defer t.completeAttempt(ctx)
	err = t.mutatePage(ctx, a, func(work context.Context, epoch uint64) error {
		var callErr error
		out, callErr = t.navigate(work, epoch, r, m.cfg.Guard)
		return callErr
	})
	n := attemptFor(ctx)
	t.mu.Lock()
	aborted, committed := n.aborted, n.committed
	cert := t.certificateFailureLocked(n)
	t.mu.Unlock()
	if errors.Is(context.Cause(ctx), errReplacedNavigation) || errors.Is(err, errReplacedNavigation) {
		return t.currentNavigation(), committed, nil
	}
	if err != nil {
		return out, committed, err
	}
	// Chromium can abort the request or commit its own error page. Neither loads the requested document.
	if cert != nil {
		out = NavigateResult{TabID: t.id, URL: cert.URL, LoadError: cert.Code}
		committed = false
	}
	if out.LoadError == "" && !aborted && r.Readiness != readinessNone {
		out, err = t.waitReady(ctx, r, n.revision)
		err = readinessError(driverError(err), committed)
		if err == nil && r.Readiness != readinessDOM {
			t.finishNavigation(n.revision, true)
		}
	}
	if errors.Is(context.Cause(ctx), errReplacedNavigation) || t.snapshot().NavigationID != n.revision {
		return t.currentNavigation(), committed, nil
	}
	if err == nil && !aborted {
		if r.Readiness == readinessNone {
			t.refreshHistory(ctx, n.revision)
		}
		err = m.persist(ctx, t, saveNavigation)
	}
	return out, committed, err
}

func (s *Stream) handleNavigation(ctx context.Context, raw []byte, msg streamInput) error {
	if attemptFor(ctx) == nil {
		var err error
		ctx, err = s.PrepareNavigation(ctx, raw)
		if err != nil {
			return err
		}
	}
	defer s.tab.completeAttempt(ctx)
	err := s.handleInput(ctx, opNavigate, msg)
	if errors.Is(context.Cause(ctx), errReplacedNavigation) {
		return nil
	}
	return err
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
	if view.WaitingForServer != nil {
		t.mu.Lock()
		if t.info.NavigationID == r.NavigationID {
			t.endServerWaitLocked("stopped")
		}
		t.mu.Unlock()
		t.notifyNavigation()
	}
	if !view.Loading {
		t.finishUnpainted()
		return result, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	t.markStoppingWake(r.NavigationID, true)
	if err := t.callPage(ctx, "", epoch, "Page.stopLoading", nil, nil); err != nil {
		t.markStoppingWake(r.NavigationID, false)
		if errors.Is(err, errReplacedNavigation) {
			return result, staleRef()
		}
		return result, driverError(err)
	}
	t.mu.Lock()
	if t.info.NavigationID == r.NavigationID {
		if n := t.nav.attempt; n != nil {
			n.cancel(errReplacedNavigation)
			t.nav.attempt = nil
		}
		t.nextNavigationLocked()
		t.nav.documentRequest = ""
		t.info.Loading = false
		t.nav.awaitingStart = false
	}
	t.mu.Unlock()
	t.notifyNavigation()
	t.finishUnpainted()
	return result, nil
}
