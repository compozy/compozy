package browser

import (
	"context"
	"encoding/json"
	"time"
	"unicode/utf8"
)

const (
	eventKeyReport  = "key_report"
	shortcutTimeout = 2 * time.Second
)

type keyReport struct {
	Type       string `json:"type"`
	ShortcutID string `json:"shortcut_id"`
	Used       bool   `json:"used"`
}

// Keep the trusted event in the focused frame's isolated world. The page can
// prevent the default in a later handler. Only the final boolean leaves the world.
const armShortcutScript = `(({code, modifiers}) => {
  globalThis.compozyShortcut?.dispose();
  const controller = new AbortController();
  const options = {capture:true, signal:controller.signal};
  const address = location.href;
  let event, formatting = false;
  function dispose() {
    controller.abort();
    clearTimeout(timer);
    delete globalThis.compozyShortcut;
  }
  const timer = setTimeout(dispose, 2000);
  addEventListener("pagehide", dispose, options);
  globalThis.navigation?.addEventListener("navigate", dispose, options);
  addEventListener("keydown", e => {
    const mask = +e.altKey + 2*e.ctrlKey + 4*e.metaKey + 8*e.shiftKey;
    if (event || !e.isTrusted || e.repeat || e.code !== code || mask !== modifiers) return;
    event = e;
    // Native rich-text formatting does not call preventDefault. Capture the
    // editing target now, before a page handler can change the focus.
    const target = e.composedPath()[0];
    formatting = (mask === 2 || mask === 4) && ["KeyB","KeyI","KeyU"].includes(code) &&
      target instanceof HTMLElement && target.isContentEditable &&
      !(target instanceof HTMLInputElement || target instanceof HTMLTextAreaElement);
  }, options);
  globalThis.compozyShortcut = {dispose, read() {
    dispose();
    return event && location.href === address ? event.defaultPrevented || formatting : null;
  }};
  return true;
})`

const readShortcutScript = `globalThis.compozyShortcut?.read() ?? null`

// The observer has its own deadline. Even if observation fails, send the
// original key once with the input's original context and session.
func (s *Stream) dispatchStreamInput(
	ctx context.Context, epoch uint64, kind, method string, params map[string]any, msg *streamInput,
) error {
	t := s.tab
	g := t.control.streamGesture(s.viewer, epoch, kind, msg)
	if method != cdpDispatchKeyEvent || msg.Action != cdpRawKeyDown || msg.ShortcutID == "" ||
		msg.ShortcutID == s.lastShortcutID || utf8.RuneCountInString(msg.ShortcutID) > 64 {
		return t.dispatchInput(ctx, msg.inputSession, epoch, method, params)
	}
	s.lastShortcutID = msg.ShortcutID
	watch, cancel := context.WithTimeout(ctx, shortcutTimeout)
	defer cancel()
	frame, armed := s.armShortcut(watch, g, msg)
	err := t.dispatchInput(ctx, msg.inputSession, epoch, method, params)
	if err != nil || !armed || watch.Err() != nil {
		return err
	}
	var used *bool
	if t.evalInputWorld(watch, frame, 0, readShortcutScript, &used) != nil || used == nil || watch.Err() != nil {
		return nil
	}
	if t.frameGeneration(frame.frame) != frame.document || !s.consumeShortcut(g, epoch) {
		return nil
	}
	return s.sendPassive(keyReport{Type: eventKeyReport, ShortcutID: msg.ShortcutID, Used: *used})
}

func (s *Stream) armShortcut(ctx context.Context, g *pageCause, msg *streamInput) (inputFrame, bool) {
	if g == nil || msg.Text != "" || msg.Code == "" || len(msg.Code) > 64 {
		return inputFrame{}, false
	}
	t := s.tab
	t.mu.Lock()
	main := t.media.mainFrameID
	allowed := t.info.Runtime == RuntimeHeadless && t.info.PendingDialog == nil && !t.info.VaultTainted
	t.mu.Unlock()
	if !allowed || main == "" {
		return inputFrame{}, false
	}
	frame, err := t.locateInputFrame(ctx, main, nil)
	if err != nil {
		return inputFrame{}, false
	}
	args, err := json.Marshal(struct {
		Code      string `json:"code"`
		Modifiers int    `json:"modifiers"`
	}{msg.Code, msg.Modifiers})
	if err != nil {
		return inputFrame{}, false
	}
	var armed bool
	expr := armShortcutScript + "(" + string(args) + ")"
	err = t.evalInputWorld(ctx, frame, 0, expr, &armed)
	return frame, err == nil && armed
}

func (s *Stream) consumeShortcut(g *pageCause, epoch uint64) bool {
	t, v := s.tab, s.viewer
	c := v.hub.control
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.control != c || t.info.PendingDialog != nil || t.info.VaultTainted || t.media.life == nil ||
		t.media.life.Err() != nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Epoch != epoch || c.state.Draining || !c.owns(v.actor) || c.page.client != g.client ||
		c.page.gestures.operator != g || g.viewer != v || c.state.LoginReqID != "" {
		return false
	}
	cause := c.effectLocked(effectShortcut, nil)
	return cause != nil && cause.viewer == v && cause.id == g.id
}

func (c *SessionControl) cancelShortcutLocked() {
	if g := c.page.gestures.operator; g != nil {
		g.used |= effectShortcut
	}
}
