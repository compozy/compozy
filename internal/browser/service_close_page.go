package browser

import (
	"context"
	"time"
)

const pageCloseTimeout = 2 * time.Second

type closeGuest interface {
	Supports(string) bool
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

// The page can disappear as soon as the app receives close_page. Save its state first.
func (m *Manager) requestCloseLocked(
	ctx context.Context, a Actor, target *closeTarget, guest closeGuest,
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
	// DevTools owns the debugger. The app can still close the page without CDP.
	if !target.view.Control.DevTools {
		t.saveScroll(ctx)
		if err := m.persist(ctx, t, saveDisplay); err != nil {
			return out, err
		}
		if err := m.saveRuntime(ctx, t, time.Time{}); err != nil {
			return out, err
		}
	}
	intent := &pageClose{actor: a, guest: guest, prompt: make(chan struct{}), closed: make(chan struct{})}
	if err := m.lockIndexed(ctx, a); err != nil {
		return out, err
	}
	if m.tabs[t.id] != t || !t.ready || m.closed {
		m.mu.Unlock()
		return out, missingTab()
	}
	t.mu.Lock()
	if t.media.closeRequest != nil || t.info.PendingDialog != nil {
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

	select {
	case <-intent.prompt:
		m.mu.Lock()
		view := t.viewLocked(ctx, a)
		m.mu.Unlock()
		out.Tab = &view
		return out, nil
	case <-intent.closed:
	case <-time.After(pageCloseTimeout):
	}
	return t.commitPageClose(ctx, intent)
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
		out.Closed = m.closeReasonLocked(intent.actor, t.id) != ""
		m.mu.Unlock()
		return out, nil
	}
	target, err := m.closeTargetLocked(work, intent.actor, t.id)
	if err != nil {
		m.mu.Unlock()
		return out, err
	}
	return m.commitCloseLocked(work, intent.actor, &target, CloseByUser)
}
