package browser

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

const pageCloseTimeout = 2 * time.Second

type closeGuest interface {
	Supports(string) bool
	CloseDevTools(context.Context) error
	RequestPageClose(context.Context, chan<- struct{}) error
	CancelPageClose()
	PageClosed() bool
}

type pageClose struct {
	actor          Actor
	guest          closeGuest
	prompt, closed chan struct{}
	dialog         *Dialog
	accepted       bool
	windowClose    bool
}

func (target *closeTarget) interactiveGuest(a Actor) closeGuest {
	if a.Kind != ActorHuman || !a.IsOperator || !target.ready || target.view.Runtime != RuntimeDesktop ||
		target.view.PendingDialog != nil {
		return nil
	}
	guest, ok := target.tab.driver.(closeGuest)
	if !ok || !guest.Supports(pageDialogsCapability) {
		return nil
	}
	return guest
}

// A failed write leaves the row open, but the app may have already destroyed the guest.
func (m *Manager) recoverCloseLocked(ctx context.Context, t *liveTab) {
	t.closing = false
	if guest, ok := t.driver.(closeGuest); ok && guest.PageClosed() {
		m.retireFailedTabLocked(ctx, t)
		return
	}
	t.ready = true
}

// The app can destroy the guest as soon as it receives close_page.
func (t *liveTab) saveBeforePageClose(ctx context.Context, guest closeGuest) error {
	wait, cancel := context.WithTimeout(ctx, pageCloseTimeout)
	defer cancel()
	if err := guest.CloseDevTools(wait); err != nil {
		if !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
			return err
		}
		slog.WarnContext(
			ctx,
			"The debugger did not return in time. The browser will close the page without saving its latest cookies.",
			fieldTabID,
			t.id,
		)
		return nil
	}
	t.saveScroll(ctx)
	if err := t.manager.persist(ctx, t, saveDisplay); err != nil {
		return err
	}
	return t.manager.saveRuntime(ctx, t, time.Time{})
}

func (m *Manager) requestCloseLocked(
	ctx context.Context, a Actor, target *closeTarget, guest closeGuest, windowClose bool,
) (CloseResult, error) {
	t := target.tab
	t.calls++
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		t.calls--
		m.mu.Unlock()
	}()
	out := CloseResult{TabID: t.id}
	if err := t.saveBeforePageClose(ctx, guest); err != nil {
		return out, err
	}
	if windowClose && !target.private {
		if err := m.flushHistory(ctx, t); err != nil {
			return out, err
		}
	}
	intent := &pageClose{
		windowClose: windowClose,
		actor:       a,
		guest:       guest,
		prompt:      make(chan struct{}),
		closed:      make(chan struct{}),
	}
	if err := m.lockClose(ctx, a, windowClose); err != nil {
		return out, err
	}
	if m.tabs[t.id] != t || !t.ready || m.closed {
		m.mu.Unlock()
		return out, missingTab()
	}
	if windowClose {
		view := t.viewLocked(ctx, a)
		if !m.canCloseWithWindowLocked(&view) {
			m.mu.Unlock()
			out.Tab = &view
			return out, nil
		}
	}
	t.mu.Lock()
	if t.media.closeRequest != nil || t.info.PendingDialog != nil || windowClose && t.loginPinned() {
		t.mu.Unlock()
		view := t.viewLocked(ctx, a)
		m.mu.Unlock()
		out.Tab = &view
		return out, nil
	}
	t.media.closeRequest = intent
	t.mu.Unlock()
	m.mu.Unlock()
	if err := guest.RequestPageClose(ctx, intent.closed); err != nil {
		t.cancelPageClose(intent)
		return out, err
	}

	return m.awaitPageClose(ctx, t, intent)
}

// A window must wait for this page before it asks the next one to close.
// Only an explicit tab close can proceed on the short native timeout.
func (m *Manager) awaitPageClose(ctx context.Context, t *liveTab, intent *pageClose) (CloseResult, error) {
	// Keep the window request connected for the lifetime of the caller. The cleanup
	// deadline bounds storage and teardown only after the guest confirms the close.
	wait := ctx
	if !intent.windowClose {
		var cancel context.CancelFunc
		wait, cancel = context.WithTimeout(context.WithoutCancel(ctx), pageCloseTimeout)
		defer cancel()
	}
	out := CloseResult{TabID: t.id}
	select {
	case <-intent.prompt:
	case <-intent.closed:
		return t.commitPageClose(ctx, intent)
	case <-t.watchDone:
		return out, missingTab()
	case <-wait.Done():
		if !intent.windowClose {
			return t.commitPageClose(ctx, intent)
		}
		// The deadline can win the select when the guest has already responded.
		select {
		case <-intent.closed:
			return t.commitPageClose(ctx, intent)
		case <-intent.prompt:
		default:
			m.watchLateWindowClose(t, intent)
			return out, failure(ErrorCodeTimeout, "The browser operation exceeded its deadline.")
		}
	}
	m.mu.Lock()
	view := t.viewLocked(ctx, intent.actor)
	m.mu.Unlock()
	out.Tab = &view
	return out, nil
}

// A request timeout does not cancel the desktop navigation. Keep the original guard
// until a prompt takes ownership, the guest confirms the close or the tab stops.
func (m *Manager) watchLateWindowClose(t *liveTab, intent *pageClose) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// Another close can temporarily reserve this tab, then release it on a store failure.
	if m.closed || m.tabs[t.id] != t {
		return
	}
	t.workers.Go(func() {
		select {
		case <-t.watchDone:
			return
		case <-intent.prompt:
			return
		case <-intent.closed:
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		t.mu.Lock()
		pending := t.media.closeRequest == intent && intent.dialog == nil
		t.mu.Unlock()
		if !pending || m.closed || m.tabs[t.id] != t || !t.ready {
			return
		}
		// A close joins the tab workers. Give the commit to the manager before this worker exits.
		m.cleanup.Go(func() {
			if _, err := t.commitPageClose(t.media.life, intent); err != nil {
				slog.WarnContext(t.media.life, "Cannot finish the delayed browser close.",
					fieldTabID, t.id, "error", err)
			}
		})
	})
}

// Native Leave destroys the document. A new pin must act as Stay before the
// desktop receives the answer, even though the saved tab also has a commit guard.
func (t *liveTab) confirmWindowLeave(ctx context.Context, intent *pageClose, accept bool) bool {
	if !accept || intent == nil || !intent.windowClose {
		return accept
	}
	m := t.manager
	if err := m.lockClose(ctx, intent.actor, true); err != nil {
		t.mu.Lock()
		intent.accepted = false
		t.mu.Unlock()
		return false
	}
	defer m.mu.Unlock()
	if m.tabs[t.id] == t && t.ready && !m.closed {
		view := t.viewLocked(ctx, intent.actor)
		if m.canCloseWithWindowLocked(&view) {
			return true
		}
	}
	t.mu.Lock()
	intent.accepted = false
	t.mu.Unlock()
	return false
}

// A page can still take a pin while the operator reads the Leave prompt.
// Before the prompt and after Leave, the guest can exit at any time.
func (t *liveTab) windowCloseCommitted() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	intent := t.media.closeRequest
	return intent != nil && intent.windowClose && (intent.dialog == nil || intent.accepted)
}

func (t *liveTab) beginCloseAnswerLocked(dialog *Dialog, accept bool) *pageClose {
	if intent := t.media.closeRequest; intent != nil && intent.dialog == dialog {
		intent.accepted = accept
		return intent
	}
	return nil
}

func (t *liveTab) failDialogAnswer(dialog *Dialog, intent *pageClose) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.media.answering == dialog {
		t.media.answering = nil
	}
	if intent != nil && t.media.closeRequest == intent {
		intent.accepted = false
		if t.info.PendingDialog != dialog {
			t.cancelPageCloseLocked(intent)
		}
	}
}

// The reply can clear answering before the event worker sees javascriptDialogClosed.
// Only the answer path can finish an accepted close.
func (t *liveTab) closeDialogLocked(dialog *Dialog) {
	intent := t.media.closeRequest
	if intent == nil || intent.accepted {
		return
	}
	if intent.dialog == nil {
		if dialog != nil && dialog.Type == dialogBeforeUnload {
			intent.dialog = dialog
			close(intent.prompt)
		}
		return
	}
	if t.media.answering != intent.dialog {
		t.cancelPageCloseLocked(intent)
	}
}

func (t *liveTab) cancelPageClose(intent *pageClose) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.media.closeRequest == intent {
		t.cancelPageCloseLocked(intent)
	}
}

func (t *liveTab) cancelPageCloseLocked(intent *pageClose) {
	intent.guest.CancelPageClose()
	t.media.closeRequest = nil
}

func (t *liveTab) finishPageClose(ctx context.Context, intent *pageClose, accept bool, result *dialogResult) error {
	if !accept {
		t.cancelPageClose(intent)
		return nil
	}
	select {
	case <-intent.closed:
	case <-time.After(pageCloseTimeout):
	}
	closed, err := t.commitPageClose(ctx, intent)
	if closed.Closed {
		result.Leave = leaveContinued
	} else if intent.windowClose {
		result.Leave = ""
	}
	return err
}

func (t *liveTab) commitPageClose(ctx context.Context, intent *pageClose) (CloseResult, error) {
	m := t.manager
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), m.cfg.Runtime.CleanupTimeout)
	defer cancel()
	defer t.cancelPageClose(intent)
	out := CloseResult{TabID: t.id}
	if err := m.lockIndexed(work, intent.actor); err != nil {
		return out, err
	}
	if m.tabs[t.id] != t || !t.ready {
		out.Closed = !intent.windowClose && m.closeReasonLocked(intent.actor, t.id) != ""
		m.mu.Unlock()
		return out, nil
	}
	target, err := m.closeTargetLocked(work, intent.actor, t.id)
	if err != nil {
		m.mu.Unlock()
		return out, err
	}
	if intent.windowClose && !m.canCloseWithWindowLocked(&target.view) {
		m.recoverCloseLocked(work, t)
		m.mu.Unlock()
		out.Tab = &target.view
		return out, nil
	}
	return m.commitCloseLocked(work, intent.actor, &target, CloseByUser, intent.windowClose)
}
