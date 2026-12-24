package browser

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/browser/wire"
)

type Stream struct {
	metrics         streamMetrics
	ceiling, limits captureLimits
	lastCapture     time.Time
	tab             *liveTab
	viewer          *Viewer
	window          *wire.FrameWindow
	guard           NavGuard
	remote          bool
	cursor          string
	lastShortcutID  string // Serialized by viewer.input.
	cursorMoves     chan cursorPoint
	stopCursor      func()
	latest          atomic.Pointer[castFrame]
	castFailed      atomic.Bool
}

func (m *Manager) Attach(ctx context.Context, a Actor, id, token string, window *wire.FrameWindow) (*Stream, error) {
	pending, err := m.PrepareStream(ctx, a, id, token, window)
	if err != nil {
		return nil, err
	}
	return pending.Start(ctx)
}

// PrepareStream consumes the ticket without changing the live viewer during the handshake.
func (m *Manager) PrepareStream(
	ctx context.Context,
	a Actor,
	id, token string,
	window *wire.FrameWindow,
) (*PendingStream, error) {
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
	viewer, previous, err := t.hub.claim(token, ticket.Binding.Mode, window)
	if err != nil {
		return nil, err
	}
	s := &Stream{tab: t, viewer: viewer, window: window, guard: m.cfg.Guard}
	viewer.stream = s
	s.metrics.start = time.Now()
	s.SetCaptureLimits(0, DefaultStreamQuality, DefaultStreamFPS)
	return &PendingStream{stream: s, previous: previous}, nil
}

type PendingStream struct {
	stream   *Stream
	previous *Viewer
}

func (p *PendingStream) Mode() string { return p.stream.viewer.mode }

func (p *PendingStream) Start(ctx context.Context) (*Stream, error) {
	s := p.stream
	t, viewer := s.tab, s.viewer
	if err := viewer.publish(ctx, p.previous); err != nil {
		return nil, err
	}
	t.control.setOnTransfer(t.controlTransferred)
	err := t.hub.sendControl(viewer)
	if err == nil {
		err = s.sendViewport()
	}
	if err == nil {
		err = t.replayMedia(viewer)
	}
	if err == nil && t.media.life != nil && t.media.life.Err() != nil {
		err = missingTab()
	}
	if err != nil {
		return nil, errors.Join(err, viewer.Disconnect(ctx))
	}
	if viewer.mode == AttachOperate {
		s.startCursor(ctx)
	}
	return s, nil
}

// Automatic releases have no input handler to notify the viewers. Publish
// the owner before Fill waits for any outstanding screenshot.
func (t *liveTab) controlTransferred(ctx context.Context, epoch uint64) {
	if err := t.hub.BroadcastControl(); err != nil {
		slog.WarnContext(ctx, "Cannot send the browser control change.", fieldTabID, t.id, "error", err)
	}
	t.resumeFill(ctx, epoch)
	t.publishActivity(true)
}

func (s *Stream) SetRemote(remote bool) { s.remote = remote }

func (s *Stream) Done() <-chan struct{} { return s.tab.media.life.Done() }

// Replaced closes only when another window takes this viewer's place.
func (s *Stream) Replaced() <-chan struct{} { return s.viewer.replaced }

func (s *Stream) Close(ctx context.Context) error {
	defer s.logStats(ctx)
	if s.stopCursor != nil {
		s.stopCursor()
	}
	err := s.setCasting(ctx, false)
	select {
	case <-s.Replaced():
		s.viewer.forgetScreen(true)
		return err
	default:
	}
	err = errors.Join(err, s.tab.disconnectMedia(s.viewer), s.viewer.Disconnect(ctx))
	return errors.Join(err, s.setDisplay(ctx, displayRequest{}), s.tab.hub.BroadcastControl())
}

const (
	inputMouse         = "mouse"
	inputContextAction = "context_action"
	eventContextMenu   = "context_menu"
)

type streamInput struct {
	received     time.Time
||||||| 91b0145a3
	Reload       bool
	inputSession string
	menu         *menuRequest
	resizeEpoch  uint64
	ShortcutID   string  `json:"shortcut_id"`
	WindowsKey   int     `json:"windowsVirtualKeyCode"`
	Revision     *uint64 `json:"revision"`
	Generation   uint64  `json:"generation"`
	menuSelection
	DialogAnswer
	Query, Direction                              string
	Zoom                                          float64
	MaxWidth                                      *int `json:"max_width"`
	MaxQuality                                    *int `json:"max_quality"`
	MaxFPS                                        *int `json:"max_fps"`
	URL, Text, Key, Code, Button, Action, Event   string
	X, Y, DeltaX, DeltaY                          float64
	Width, Height, Modifiers, Buttons, ClickCount int
}

func (s *Stream) resetCapture() {
	s.viewer.mu.Lock()
	defer s.viewer.mu.Unlock()
	s.window.ResetCapture(s.limits.quality)
}

func (s *Stream) Handle(ctx context.Context, raw []byte) error {
	select {
	case <-s.Replaced():
		return shownElsewhere()
	default:
	}
	kind, _, err := wire.DecodeClient(raw)
	if err != nil {
		return err
	}
	if kind == inputContextAction {
		return s.handleContextAction(ctx, raw)
	}
	if kind == "on_screen" {
		return s.reportScreen(ctx, raw)
	}
	if kind == "display" {
		return s.handleDisplay(ctx, raw)
	}
	msg := streamInput{received: time.Now()}
	if err := json.Unmarshal(raw, &msg); err != nil {
		return err
	}
	if msg.Action == "" {
		msg.Action = msg.Event
	}
	if err := s.validateFrame(kind, &msg); err != nil {
		return err
	}
	if kind == inputMouse && msg.Button == "right" {
		if s.viewer.mode != AttachOperate {
			return denied()
		}
		if msg.Action != cdpMousePressed {
			return nil
		}
		msg.menu = &menuRequest{}
		return s.passiveAction(ctx, &msg)
	}
	if kind == inputWheel || kind == inputPassive {
		if kind == inputWheel {
			if s.viewer.mode != AttachOperate {
				return denied()
			}
			msg.Action = inputWheel
		}
		return s.passiveAction(ctx, &msg)
	}
	if kind == opNavigate {
		return s.handleNavigation(ctx, raw, msg)
	}
	err = s.handleInput(ctx, kind, msg)
	if kind == actionDialog && errors.Is(err, &Error{Code: ErrorCodeStaleRef}) {
		// A replacement dialog can arrive while the previous answer is in transit.
		return s.sendViewerError(ErrorCodeStaleRef, "The page no longer accepts this answer.")
	}
	return err
}

func (s *Stream) validateFrame(kind string, msg *streamInput) error {
	// Older clients can omit the frame stamp. A popup can start at revision zero.
	if msg.Revision == nil && msg.Generation == 0 {
		return nil
	}
	_, current := s.tab.media.viewport.Current()
	if msg.Revision != nil && msg.Generation == s.tab.control.Refs().annotationSequence() {
		revision := *msg.Revision
		older := revision < current
		if revision == current || older && kind == inputMouse && msg.Action == cdpMouseReleased {
			return nil
		}
		if older && (kind == fieldKey || kind == fieldText) {
			return s.validateResizeKey(kind, msg)
		}
	}
	s.resetCapture()
	return denied()
}

// A key from an older viewport can continue an epoch, but cannot claim a free page.
func (s *Stream) validateResizeKey(kind string, msg *streamInput) error {
	c := s.viewer.hub.control
	c.mu.Lock()
	defer c.mu.Unlock()
	if s.viewer.mode != AttachOperate || c.state.Draining || !c.owns(s.viewer.actor) {
		return denied()
	}
	if msg.resizeEpoch == 0 {
		msg.resizeEpoch = c.state.Epoch
		return nil
	}
	if msg.resizeEpoch != c.state.Epoch {
		return denied()
	}
	if c.owner.Kind == ActorHuman && !msg.passiveInput(kind) {
		c.humanInputLocked(s.viewer)
	}
	return nil
}

func (msg streamInput) passiveInput(kind string) bool {
	switch kind {
	case inputMouse:
		return msg.Action != cdpMousePressed && (msg.Action != cdpMouseMoved || msg.Buttons == 0)
	case fieldKey:
		return msg.Action != cdpKeyDown && msg.Action != cdpRawKeyDown
	default:
		return false
	}
}

func (s *Stream) handleInput(ctx context.Context, kind string, msg streamInput) error {
	t := s.tab
	before := t.control.Observe()
	passive := msg.passiveInput(kind)
	if before.Owner == Unclaimed && passive {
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
	requireOwner := passive || msg.resizeEpoch != 0
	err := s.viewer.handle(ctx, kind, time.Now(), requireOwner, func(ctx context.Context, epoch uint64) error {
		// Fill can publish a newer revision while this input waits for admission.
		if err := s.validateFrame(kind, &msg); err != nil {
			return err
		}
		return s.dispatch(ctx, epoch, kind, msg)
	})
	if err == nil && kind == inputFrameCap {
		s.applyFrameCap(msg)
	}
	if err == nil && kind == inputMouse && msg.Action == cdpMouseMoved {
		s.queueCursor(cursorPoint{msg.X, msg.Y})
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
		if method == cdpInsertText || method == cdpDispatchKeyEvent && msg.Text != "" {
			t.control.mu.Lock()
			if t.control.state.Epoch == epoch {
				t.control.page.typed = true
			}
			t.control.mu.Unlock()
		}
		defer s.metrics.inputSince(msg.received)
		err := s.dispatchStreamInput(ctx, epoch, kind, method, p, &msg)
		if errors.Is(err, errInputOpenedDialog) {
			return nil
		}
		return err
	}
	switch kind {
	case inputSelectMenu:
		return t.selectMenu(ctx, epoch, msg.menuSelection)
	case inputMouse, inputWheel:
		if kind == inputMouse && msg.Button == mouseButtonLeft && msg.Action != cdpMouseMoved {
			msg.Modifiers = t.clickModifiers(msg.Modifiers)
		}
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
		err := t.resize(ctx, epoch, Viewport{Mode: viewportFreeform, Width: msg.Width, Height: msg.Height})
		if errors.Is(err, errInputOpenedDialog) {
			return nil
		}
		return err
	case opNavigate:
		_, err := t.navigate(ctx, epoch, msg.navigation(), s.guard)
		return err
	case actionDialog:
		if msg.DialogID == "" || msg.DocumentGen == 0 {
			return staleRef()
		}
		return t.answerDialog(ctx, s.viewer.actor, epoch, msg.DialogAnswer)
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

type cursorPoint struct{ x, y float64 }

// Keep only the latest position while the page is busy or the next lookup is not due.
func (s *Stream) queueCursor(point cursorPoint) {
	select {
	case <-s.cursorMoves:
	default:
	}
	select {
	case s.cursorMoves <- point:
	default:
	}
}

// A dialog can block Runtime.evaluate. The socket reader must remain free to answer it.
func (s *Stream) startCursor(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	s.cursorMoves = make(chan cursorPoint, 1)
	done := make(chan struct{})
	s.stopCursor = func() {
		cancel()
		<-done
	}
	go func() {
		defer close(done)
		timer := time.NewTimer(0)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
			select {
			case <-ctx.Done():
				return
			case point := <-s.cursorMoves:
				timer.Reset(100 * time.Millisecond)
				s.sendCursor(ctx, point)
			}
		}
	}()
}

func (s *Stream) sendCursor(ctx context.Context, point cursorPoint) {
	if ctx.Err() != nil || s.tab.vault.Tainted(s.tab.id) || s.window.Paused() {
		return
	}
	var css string
	// At an iframe boundary, elementFromPoint returns the frame element.
	const query = `(()=>{
  const element=document.elementFromPoint(%f,%f)
  return element ? getComputedStyle(element).cursor : "default"
})()`
	expr := fmt.Sprintf(query, point.x, point.y)
	work, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	if err := s.tab.read(work, expr, &css); err != nil || len(css) > 32 || strings.ContainsAny(css, "(,") {
		return
	}
	if work.Err() != nil || css == s.cursor || s.tab.vault.Tainted(s.tab.id) {
		return
	}
	data, err := json.Marshal(map[string]string{fieldType: "cursor", "css": css})
	if err == nil && s.window.Control(data) == nil {
		s.cursor = css
	}
}
