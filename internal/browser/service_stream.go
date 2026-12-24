package browser

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log/slog"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/browser/wire"
)

type Stream struct {
	metrics         streamMetrics
	ceiling, limits captureLimits
	lastCapture     time.Time
	recovery        time.Time
	recoveryGen     uint64
	lastCast        string
	needsStill      bool
	tab             *liveTab
	viewer          *Viewer
	window          *wire.FrameWindow
	guard           NavGuard
	remote          bool
	cursor          string
	lastShortcutID  string // Serialized by viewer.input.
	cursorMoves     chan cursorPoint
	stopCursor      func()
	pictureMu       sync.Mutex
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
	t.hub.still.release()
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
	received             time.Time
	Repeat, Keypad, Left bool
	Location             int
	Platform             string
	Reload               bool
	inputSession         string
	menu                 *menuRequest
	resizeEpoch          uint64
	ShortcutID           string  `json:"shortcut_id"`
	WindowsKey           int     `json:"windowsVirtualKeyCode"`
	Revision             *uint64 `json:"revision"`
	Generation           uint64  `json:"generation"`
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
	received, ok := ctx.Value(orderedInputKey{}).(time.Time)
	if !ok {
		received = time.Now()
	}
	msg := streamInput{received: received}
	if err := json.Unmarshal(raw, &msg); err != nil {
		return err
	}
	if msg.Action == "" {
		msg.Action = msg.Event
	}
	if msg.Left && (kind != inputMouse || msg.Action != cdpMouseMoved) {
		return denied()
	}
	if err := s.validateFrame(kind, &msg); err != nil {
		return err
	}
	return s.handleValidated(ctx, kind, raw, msg)
}

func (s *Stream) handleValidated(ctx context.Context, kind string, raw []byte, msg streamInput) error {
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
	err := s.handleInput(ctx, kind, msg)
	if kind == actionDialog && errors.Is(err, &Error{Code: ErrorCodeStaleRef}) {
		// A replacement dialog can arrive while the previous answer is in transit.
		return s.sendViewerError(ErrorCodeStaleRef, "The page no longer accepts this answer.")
	}
	return err
}

func needsPaint(kind string) bool {
	switch kind {
	case inputMouse, inputWheel, inputPassive, fieldKey, fieldText, inputSelectMenu:
		return true
	}
	return false
}

func (s *Stream) validateFrame(kind string, msg *streamInput) error {
	generation, ready := s.tab.streamStamp()
	if !ready && needsPaint(kind) {
		return denied()
	}
	// Older clients can omit the frame stamp. A popup can start at revision zero.
	if msg.Revision == nil && msg.Generation == 0 {
		return nil
	}
	_, current := s.tab.media.viewport.Current()
	if msg.Revision != nil && msg.Generation == generation {
		revision := *msg.Revision
		older := revision < current
		if revision == current || older && kind == inputMouse && msg.Action == cdpMouseReleased {
			return nil
		}
		if older && msg.canMapPoint(kind) && s.tab.media.viewport.mapInput(msg) {
			return nil
		}
		if older && (kind == fieldKey || kind == fieldText) {
			return s.validateResizeKey(kind, msg)
		}
	}
	s.resetCapture()
	return denied()
}

func (msg *streamInput) canMapPoint(kind string) bool {
	hover := kind == inputMouse && msg.Action == cdpMouseMoved && msg.Buttons == 0
	wheel := kind == inputWheel || kind == inputPassive && msg.Action == inputWheel
	return hover || wheel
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
		if err := s.dispatch(ctx, epoch, kind, msg); err != nil {
			return err
		}
		t.control.recordStreamPress(epoch, kind, &msg)
		return nil
	})
	if err == nil && kind == inputFrameCap {
		s.applyFrameCap(msg)
	}
	if err == nil && kind == inputMouse && msg.Action == cdpMouseMoved && !msg.Left {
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
		if err := t.hub.still.beforeInput(ctx, kind, msg); err != nil {
			return err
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
	case inputWheel:
		return call(cdpDispatchMouseEvent, msg.mouseParams(kind))
	case inputMouse:
		return s.dispatchMouse(&msg, call)
	case fieldKey:
		return call(cdpDispatchKeyEvent, msg.keyParams(runtime.GOOS))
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

func (s *Stream) dispatchMouse(msg *streamInput, call func(string, map[string]any) error) error {
	if msg.Button == mouseButtonLeft && msg.Action != cdpMouseMoved {
		msg.Modifiers = s.tab.clickModifiers(msg.Modifiers)
	}
	skip, after := s.tab.hub.still.pointerLeave(msg)
	if skip {
		return nil
	}
	if err := call(cdpDispatchMouseEvent, msg.mouseParams(inputMouse)); err != nil || !after {
		return err
	}
	msg.outsidePage()
	return call(cdpDispatchMouseEvent, msg.mouseParams(inputMouse))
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
	key, _ := lookupKey(msg.Key)
	return key.virtual
}
