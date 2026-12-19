package browser

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/browser/wire"
)

type Stream struct {
	ceiling, limits captureLimits
	lastCapture     time.Time
	tab             *liveTab
	viewer          *Viewer
	window          *wire.FrameWindow
	guard           NavGuard
	remote          bool
	cursor          string
	latest          atomic.Pointer[castFrame]
	castFailed      atomic.Bool
}

func (m *Manager) Attach(ctx context.Context, a Actor, id, token string, window *wire.FrameWindow) (*Stream, error) {
	t, err := m.lookup(ctx, a, id)
	if err != nil {
		return nil, err
	}
	m.tickets.mu.Lock()
	ticket, ok := m.tickets.tickets[sha256.Sum256([]byte(token))]
	m.tickets.mu.Unlock()
	if !ok || ticket.Actor.OwnerKey() != a.OwnerKey() || ticket.Actor.RunGeneration != a.RunGeneration ||
		ticket.Actor.RunID != a.RunID ||
		a.Kind == ActorApp && ticket.Binding.Mode != AttachRead {
		return nil, denied()
	}
	viewer, err := t.hub.Attach(token, ticket.Binding.Mode, window)
	if err != nil {
		return nil, err
	}
	s := &Stream{tab: t, viewer: viewer, window: window, guard: m.cfg.Guard}
	s.SetCaptureLimits(0, DefaultStreamQuality, DefaultStreamFPS)
	control, err := t.hub.controlMessage()
	if err == nil {
		err = window.Control(control)
	}
	if err == nil {
		err = s.sendViewport()
	}
	if err == nil {
		err = t.replayMedia(viewer)
	}
	if err != nil {
		return nil, errors.Join(err, viewer.Disconnect(ctx))
	}
	return s, nil
}

func (s *Stream) SetRemote(remote bool) { s.remote = remote }

func (s *Stream) Done() <-chan struct{} { return s.tab.media.life.Done() }

func (s *Stream) Mode() string { return s.viewer.mode }
func (s *Stream) Close(ctx context.Context) error {
	err := errors.Join(s.setCasting(ctx, false), s.tab.disconnectMedia(s.viewer), s.viewer.Disconnect(ctx))
	return errors.Join(err, s.setDisplay(ctx, displayRequest{}), s.tab.hub.BroadcastControl())
}

const inputMouse = "mouse"

type streamInput struct {
	displayRequest
	WindowsKey int    `json:"windowsVirtualKeyCode"`
	Revision   uint64 `json:"revision"`
	Generation uint64 `json:"generation"`
	menuSelection
	MaxWidth                                                        *int `json:"max_width"`
	MaxQuality                                                      *int `json:"max_quality"`
	MaxFPS                                                          *int `json:"max_fps"`
	Username, Password, URL, Text, Key, Code, Button, Action, Event string
	X, Y, DeltaX, DeltaY                                            float64
	Width, Height, Modifiers, Buttons, ClickCount                   int
	Accept                                                          bool
	PromptText                                                      string `json:"prompt_text"`
}

func (s *Stream) Handle(ctx context.Context, raw []byte) error {
	kind, _, err := wire.DecodeClient(raw)
	if err != nil {
		return err
	}
	var msg streamInput
	if err := json.Unmarshal(raw, &msg); err != nil {
		return err
	}
	if kind == "display" {
		if !msg.valid() {
			return invalidAction()
		}
		if s.remote {
			msg.DPR = min(msg.DPR, 2)
		} else {
			msg.DPR = min(msg.DPR, 3)
		}
		return s.setDisplay(ctx, msg.displayRequest)
	}
	if msg.Revision != 0 {
		_, revision := s.tab.media.viewport.Current()
		if revision != msg.Revision || msg.Generation != s.tab.control.Refs().annotationSequence() {
			s.viewer.mu.Lock()
			s.window.ResetCapture(s.limits.quality)
			s.viewer.mu.Unlock()
			return denied()
		}
	}
	if msg.Action == "" {
		msg.Action = msg.Event
	}
	return s.handleInput(ctx, kind, msg)
}

func (msg streamInput) passiveInput(kind string) bool {
	switch kind {
	case inputWheel:
		return true
	case inputMouse:
		return msg.Action != cdpMousePressed
	case fieldKey:
		return msg.Action == cdpKeyUp
	default:
		return false
	}
}

func (s *Stream) handleInput(ctx context.Context, kind string, msg streamInput) error {
	t := s.tab
	before := t.control.Observe()
	if before.Owner == Unclaimed && msg.passiveInput(kind) {
		return nil
	}
	if kind == inputTakeControl && s.viewer.mode == AttachOperate {
		if err := t.prepareTakeover(s.viewer.actor); err != nil {
			return err
		}
	}
	if kind == inputReleaseControl {
		if err := t.releaseMedia(s.viewer.actor); err != nil {
			return err
		}
	}
	err := s.viewer.Handle(ctx, kind, time.Now(), func(ctx context.Context, epoch uint64) error {
		return s.dispatch(ctx, epoch, kind, msg)
	})
	if err == nil && kind == inputFrameCap {
		s.applyFrameCap(msg)
	}
	if err == nil && kind == inputMouse && msg.Action == cdpMouseMoved {
		s.sendCursor(ctx, msg)
	}
	if before.Owner == Unclaimed && kind != inputTakeControl && t.control.Observe().Owner == s.viewer.actor.OwnerKey() {
		return errors.Join(err, t.hub.BroadcastControl())
	}
	return t.finishInput(kind, err)
}

func (s *Stream) dispatch(ctx context.Context, epoch uint64, kind string, msg streamInput) error {
	t := s.tab
	call := func(method string, p map[string]any) error {
		if t.pauseStreamInput(epoch, method, p) {
			return nil
		}
		err := t.dispatchInput(ctx, "", epoch, method, p)
		if errors.Is(err, errInputOpenedDialog) {
			return nil
		}
		return err
	}
	switch kind {
	case inputSelectMenu:
		return t.selectMenu(ctx, epoch, msg.menuSelection)
	case inputMouse, inputWheel:
		return call(cdpDispatchMouseEvent, msg.mouseParams(kind))
	case fieldKey:
		return call(
			cdpDispatchKeyEvent,
			map[string]any{
				fieldType:               msg.Action,
				fieldKey:                msg.Key,
				"code":                  msg.Code,
				"windowsVirtualKeyCode": msg.virtualKey(),
				fieldModifiers:          msg.Modifiers,
				fieldText:               msg.Text,
			},
		)
	case "text":
		return call(cdpInsertText, map[string]any{fieldText: msg.Text})
	case actionResize:
		return t.resize(ctx, epoch, Viewport{Mode: viewportFreeform, Width: msg.Width, Height: msg.Height})
	case opNavigate:
		_, err := t.navigate(ctx, epoch, NavigateRequest{URL: msg.URL}, s.guard)
		return err
	case actionDialog:
		return t.answerDialog(
			ctx,
			s.viewer.actor,
			epoch,
			DialogAnswer{
				Accept: msg.Accept, PromptText: msg.PromptText,
				Username: msg.Username,
				Password: msg.Password,
			},
		)
	default:
		return invalidAction()
	}
}

func (msg streamInput) mouseParams(kind string) map[string]any {
	params := map[string]any{
		fieldType:      msg.Action,
		"x":            msg.X,
		"y":            msg.Y,
		"buttons":      msg.Buttons,
		"clickCount":   msg.ClickCount,
		fieldModifiers: msg.Modifiers,
	}
	if msg.Button != "" {
		params["button"] = msg.Button
	}
	if kind == inputWheel {
		params[fieldType] = "mouseWheel"
		params["deltaX"] = msg.DeltaX
		params["deltaY"] = msg.DeltaY
	}
	return params
}

func (t *liveTab) finishInput(kind string, err error) error {
	if err == nil && kind == inputTakeControl {
		t.observe(opControl, "", 0)
	}
	if kind == inputTakeControl || kind == inputReleaseControl {
		return errors.Join(err, t.hub.BroadcastControl())
	}
	return err
}
func (t *liveTab) prepareTakeover(a Actor) error {
	if a.Kind != ActorHuman {
		return nil
	}
	s := &t.media.annotation
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.engine != nil && s.actor.OwnerKey() != a.OwnerKey() {
		return s.cancel(s.actor, s.id)
	}
	return nil
}

func (msg streamInput) virtualKey() int {
	if msg.WindowsKey > 0 && msg.WindowsKey <= 255 {
		return msg.WindowsKey
	}
	if len(msg.Key) == 1 {
		return int(strings.ToUpper(msg.Key)[0])
	}
	return map[string]int{"Tab": 9, "Enter": 13, "Escape": 27, "Backspace": 8, "Delete": 46,
		"ArrowLeft": 37, "ArrowUp": 38, "ArrowRight": 39, "ArrowDown": 40}[msg.Key]
}

func (s *Stream) sendCursor(ctx context.Context, msg streamInput) {
	if s.tab.vault.Tainted(s.tab.id) {
		return
	}
	var css string
	const query = `(()=>{
  const element=document.elementFromPoint(%f,%f)
  return element ? getComputedStyle(element).cursor : "default"
})()`
	expr := fmt.Sprintf(query, msg.X, msg.Y)
	work, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	if err := s.tab.read(work, expr, &css); err != nil || len(css) > 32 || strings.ContainsAny(css, "(,") {
		return
	}
	if css == s.cursor {
		return
	}
	data, err := json.Marshal(map[string]string{fieldType: "cursor", "css": css})
	if err == nil && s.window.Control(data) == nil {
		s.cursor = css
	}
}
