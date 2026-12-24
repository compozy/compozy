package browser

import (
	"context"
	"errors"
	"maps"
	"time"

	"github.com/compozy/compozy/internal/browser/cdp"
)

func pageDialogPending() *Error {
	return &Error{
		Code:    ErrorCodeInvalidRequest,
		HeldBy:  actionDialog,
		Message: "Answer the page dialog before you send another browser command.",
	}
}

// Register under the same lock that publishes the dialog. An alert can open
// after admission and before the first command reaches the driver.
func (t *liveTab) withPageCommand(ctx context.Context, run func(context.Context) error) error {
	t.mu.Lock()
	if t.pageDialogLocked() {
		t.mu.Unlock()
		return pageDialogPending()
	}
	work, cancel := context.WithCancelCause(ctx)
	if t.media.commands == nil {
		t.media.commands = make(map[<-chan struct{}]context.CancelCauseFunc)
	}
	t.media.commands[work.Done()] = cancel
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		delete(t.media.commands, work.Done())
		t.mu.Unlock()
		cancel(nil)
	}()
	err := run(work)
	if errors.Is(err, cdp.ErrDialogPending) || err != nil && errors.Is(context.Cause(work), cdp.ErrDialogPending) {
		return pageDialogPending()
	}
	return err
}

func (t *liveTab) mutatePage(ctx context.Context, a Actor, run func(context.Context, uint64) error) error {
	return t.control.Mutate(ctx, a, func(ctx context.Context, epoch uint64) error {
		return t.withPageCommand(ctx, func(work context.Context) error { return run(work, epoch) })
	})
}

func (t *liveTab) interruptCommandsLocked(dialog *Dialog) {
	// The specific cause must reach the driver before the parent command stops.
	if t.media.displayCancel != nil {
		t.media.displayCancel(cdp.InterruptDisplay(t.media.life, t.lateDisplayReply))
	}
	if t.media.inputCancel != nil && t.media.dialogSession == t.media.inputSession {
		t.media.inputCancel(cdp.InterruptInput(func(method string, params map[string]any) bool {
			return t.deferTakeoverRelease(dialog, method, params)
		}))
	}
	for _, cancel := range t.media.commands {
		cancel(cdp.ErrDialogPending)
	}
}

type dialogRelease struct {
	// Epoch zero reserves a physical release for whoever answers the dialog.
	epoch  uint64
	method string
	params map[string]any
}

func (r dialogRelease) inputName() string {
	if button, ok := r.params["button"].(string); ok && r.method == cdpDispatchMouseEvent {
		return button
	}
	if code, ok := r.params["code"].(string); ok && code != "" {
		return code
	}
	if key, ok := r.params[fieldKey].(string); ok {
		return key
	}
	return ""
}

// Keep the order of physical releases, including modifiers held across the
// dialog. Repeated events for the same input must not produce another release.
func (m *tabMedia) queueRelease(r dialogRelease) {
	for i, pending := range m.dialogReleases {
		if pending.method != r.method || pending.inputName() != r.inputName() {
			continue
		}
		if r.epoch == 0 {
			// Keep the position but discard any payload from the previous owner.
			m.dialogReleases[i] = r
			return
		}
		if pending.epoch == 0 || pending.epoch == r.epoch {
			return
		}
	}
	m.dialogReleases = append(m.dialogReleases, r)
}

func (t *liveTab) deferTakeoverRelease(dialog *Dialog, method string, params map[string]any) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.info.Runtime == RuntimeHeadless || t.info.PendingDialog != dialog {
		return false
	}
	t.media.queueRelease(dialogRelease{method: method, params: params})
	return true
}

// A stream sends the release separately. Chromium can acknowledge it while
// the dialog is open without delivering it to the page.
func (t *liveTab) pauseStreamInput(epoch uint64, method string, params map[string]any) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.info.PendingDialog == nil || t.media.authRequest != "" || t.media.dialogSession != "" {
		if params[fieldType] != "mouseMoved" && params[fieldType] != cdpMouseReleased && params[fieldType] != cdpKeyUp {
			t.media.streamEpoch = epoch
		}
		return false
	}
	isRelease := method == cdpDispatchKeyEvent && params[fieldType] == cdpKeyUp ||
		method == cdpDispatchMouseEvent && params[fieldType] == cdpMouseReleased
	if isRelease {
		if t.info.Runtime == RuntimeHeadless {
			return false // CDP records the release against the held input at admission.
		}
		t.media.queueRelease(dialogRelease{epoch: epoch, method: method, params: params})
	}
	return true
}

// A compound action stops at the dialog. Keep only its matching release.
func (t *liveTab) deferDialogRelease(session string, epoch uint64, method string, input any) error {
	params, ok := input.(map[string]any)
	if !ok {
		return nil
	}
	var release map[string]any
	switch params[fieldType] {
	case cdpKeyDown, cdpRawKeyDown:
		release = maps.Clone(params)
		release[fieldType] = cdpKeyUp
		delete(release, fieldText)
		delete(release, "commands")
	case cdpMousePressed, cdpMouseMoved:
		if params["button"] != mouseButtonLeft {
			return nil
		}
		release = maps.Clone(params)
		release[fieldType] = cdpMouseReleased
		if params[fieldType] == cdpMouseMoved {
			release["clickCount"] = 1
		}
	default:
		return nil
	}
	t.mu.Lock()
	pending := t.info.PendingDialog != nil && t.media.dialogSession == session && t.media.authRequest == ""
	headless := t.info.Runtime == RuntimeHeadless
	if pending && !headless {
		t.media.queueRelease(dialogRelease{epoch: epoch, method: method, params: release})
	}
	t.mu.Unlock()
	if pending && headless {
		ctx, cancel := context.WithTimeout(t.media.life, DrainTimeout)
		defer cancel()
		if err := t.driver.Call(ctx, session, epoch, method, release, nil); !errors.Is(err, cdp.ErrDialogPending) {
			return err
		}
	}
	return nil
}

func (t *liveTab) answerPageDialog(
	ctx context.Context,
	sid string,
	epoch uint64,
	answer DialogAnswer,
	releases []dialogRelease,
	result *dialogResult,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// The close event removes the dialog. Finish the answer and its releases
	// together even if the caller disconnects after Chromium accepts the answer.
	if len(releases) > 0 || t.snapshot().Runtime == RuntimeHeadless {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(t.media.life, 5*time.Second)
		defer cancel()
	}
	var reply any
	if guest, ok := t.driver.(interface{ Supports(string) bool }); ok && guest.Supports(pageDialogsCapability) {
		reply = result
	}
	if err := t.driver.Call(ctx, sid, epoch, "Page.handleJavaScriptDialog",
		map[string]any{"accept": answer.Accept, "promptText": answer.PromptText}, reply); err != nil {
		if len(releases) > 0 {
			return errors.Join(err, t.control.drainInput(ctx, epoch))
		}
		return err
	}
	for i, release := range releases {
		if release.epoch != 0 && release.epoch != epoch {
			continue
		}
		err := t.dispatchInput(ctx, sid, epoch, release.method, release.params)
		if errors.Is(err, errInputOpenedDialog) {
			t.mu.Lock()
			if t.info.PendingDialog != nil && t.media.dialogSession == sid && t.media.authRequest == "" {
				t.media.dialogReleases = releases[i+1:]
			}
			t.mu.Unlock()
			return nil
		}
		if err != nil {
			return errors.Join(err, t.control.drainInput(ctx, epoch))
		}
	}
	return nil
}
