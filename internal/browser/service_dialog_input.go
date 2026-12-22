package browser

import (
	"context"
	"errors"
	"maps"
	"time"
)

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
	if t.info.PendingDialog != dialog {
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
		t.media.queueRelease(dialogRelease{epoch: epoch, method: method, params: params})
	}
	return true
}

// A compound action stops at the dialog. Keep only its matching release.
func (t *liveTab) deferDialogRelease(session string, epoch uint64, method string, input any) {
	params, ok := input.(map[string]any)
	if !ok {
		return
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
			return
		}
		release = maps.Clone(params)
		release[fieldType] = cdpMouseReleased
		if params[fieldType] == cdpMouseMoved {
			release["clickCount"] = 1
		}
	default:
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.info.PendingDialog != nil && t.media.dialogSession == session && t.media.authRequest == "" {
		t.media.queueRelease(dialogRelease{epoch: epoch, method: method, params: release})
	}
}

func (t *liveTab) answerPageDialog(
	ctx context.Context,
	sid string,
	epoch uint64,
	answer DialogAnswer,
	releases []dialogRelease,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// The close event removes the dialog. Finish the answer and its releases
	// together even if the caller disconnects after Chromium accepts the answer.
	if len(releases) > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(t.media.life, 5*time.Second)
		defer cancel()
	}
	if err := t.driver.Call(ctx, sid, epoch, "Page.handleJavaScriptDialog",
		map[string]any{"accept": answer.Accept, "promptText": answer.PromptText}, nil); err != nil {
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
