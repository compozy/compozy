package browser

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"
)

const (
	inputPassive   = "passive_action"
	inputCopy      = "copy"
	inputFind      = "find"
	inputZoom      = "zoom"
	clipboardEvent = "clipboard"
	fieldContextID = "contextId"
)

type passiveInput struct {
	viewer   *Viewer
	action   string
	wheel    *streamInput
	dispatch func(context.Context, uint64) error
}

func (c *SessionControl) admitsPassiveLocked(v *Viewer, action string) bool {
	if c.state.LoginReqID != "" && (!c.owns(v.actor) || action != inputWheel && action != inputZoom) {
		return false
	}
	view := c.page.views[v]
	writer := v.mode == AttachOperate || view.desktop && view.visible
	return writer && v.actor.Kind == ActorHuman && validActor(v.actor) && c.sameScope(v.actor) &&
		!c.closed && !c.state.Draining && !c.state.DevTools && !c.state.Annotating
}

// A legacy wheel event has no revision. It must not absorb a stamped event
// that needs a second frame check after it leaves the queue.
func (msg *streamInput) sameFrame(other *streamInput) bool {
	if msg.Generation != other.Generation {
		return false
	}
	if msg.Revision == nil || other.Revision == nil {
		return msg.Revision == other.Revision
	}
	return *msg.Revision == *other.Revision
}

// Only adjacent steps with the same input state can share one dispatch.
func (p *passiveInput) mergeWheel(next *passiveInput) bool {
	a, b := p.wheel, next.wheel
	if p.viewer != next.viewer || a == nil || b == nil || a.Modifiers != b.Modifiers || a.DeltaX*b.DeltaX < 0 ||
		a.DeltaY*b.DeltaY < 0 ||
		!a.sameFrame(b) {
		return false
	}
	a.DeltaX += b.DeltaX
	a.DeltaY += b.DeltaY
	a.X, a.Y = b.X, b.Y
	return true
}

func (c *SessionControl) cancelPassiveOverflowLocked(v *Viewer) bool {
	waiting := 0
	for _, queued := range c.queue {
		if queued.passive != nil && queued.passive.viewer == v {
			waiting++
		}
	}
	if waiting < MaxWaitingInputs {
		return false
	}
	for _, queued := range c.queue {
		if queued.passive != nil && queued.passive.viewer == v {
			queued.cancel()
		}
	}
	return true
}

// Insert after the running action and older passive requests. Only waiting steps
// can merge. Closing ready publishes their accumulated deltas to the consumer.
func (c *SessionControl) passive(ctx context.Context, p *passiveInput) error {
	if err := c.lockAdmission(ctx); err != nil {
		return err
	}
	v := p.viewer
	if !c.admitsPassiveLocked(v, p.action) {
		c.mu.Unlock()
		return denied()
	}
	pos := min(len(c.queue), 1)
	for pos < len(c.queue) && c.queue[pos].passive != nil {
		pos++
	}
	if pos > 1 && c.queue[pos-1].passive.mergeWheel(p) {
		c.mu.Unlock()
		return nil
	}
	if c.cancelPassiveOverflowLocked(v) {
		c.mu.Unlock()
		if v.stream != nil {
			return v.stream.CancelInputs(ctx)
		}
		return denied()
	}
	work, cancel := context.WithCancel(ctx)
	m := &mutation{ready: make(chan struct{}), cancel: cancel, passive: p}
	epoch := c.state.Epoch
	c.queue = slices.Insert(c.queue, pos, m)
	if pos == 0 {
		close(m.ready)
	}
	c.mu.Unlock()
	if p.wheel == nil || pos == 0 || ctx.Value(orderedInputKey{}) != nil {
		return c.runMutation(work, m, epoch, p.dispatch)
	}
	// Direct callers can merge later steps while a page action holds the queue.
	go func() {
		err := c.runMutation(work, m, epoch, p.dispatch)
		if err != nil && !errors.Is(err, context.Canceled) {
			slog.DebugContext(ctx, "Cannot scroll the browser page.", "error", err)
		}
	}()
	return nil
}

func (s *Stream) passiveAction(ctx context.Context, msg *streamInput) error {
	v := s.viewer
	v.mu.Lock()
	closed := v.closed
	v.mu.Unlock()
	if closed {
		return denied()
	}
	p := &passiveInput{viewer: v, action: msg.Action}
	if msg.Action == inputWheel {
		p.wheel = msg
	}
	p.dispatch = func(ctx context.Context, epoch uint64) error {
		if err := v.input.LockContext(ctx); err != nil {
			return err
		}
		defer v.input.Unlock()
		v.mu.Lock()
		closed := v.closed
		v.mu.Unlock()
		c := v.hub.control
		c.mu.Lock()
		allowed := c.admitsPassiveLocked(v, p.action)
		c.mu.Unlock()
		if closed || !allowed {
			return denied()
		}
		if err := s.validateFrame(inputPassive, msg); err != nil {
			return err
		}
		return s.dispatchPassive(ctx, epoch, msg)
	}
	return v.hub.control.passive(ctx, p)
}

func (s *Stream) dispatchPassive(ctx context.Context, epoch uint64, msg *streamInput) error {
	t := s.tab
	if msg.menu != nil {
		if msg.menu.Action == menuSaveImage {
			return s.saveMenuImage(ctx, epoch, msg.menu.ID)
		}
		return s.openContextMenu(ctx, epoch, msg)
	}
	switch msg.Action {
	case inputWheel:
		return s.dispatch(ctx, epoch, inputWheel, *msg)
	case inputZoom:
		if msg.Zoom < 0.25 || msg.Zoom > 5 {
			return invalidAction()
		}
		if err := t.setAppearance(ctx, epoch, "", &msg.Zoom); errors.Is(err, errInputOpenedDialog) {
			return nil
		} else if err != nil {
			return err
		}
		return t.manager.persist(ctx, t, saveDisplay)
	case inputFind:
		result, err := t.manager.Find(
			ctx,
			s.viewer.actor,
			t.id,
			FindRequest{Query: msg.Query, Direction: msg.Direction},
		)
		if err != nil {
			return err
		}
		return s.sendPassive(struct {
			Type string `json:"type"`
			FindResult
		}{"find_result", result})
	case inputCopy:
		return s.copySelection(ctx)
	default:
		return invalidAction()
	}
}

func (s *Stream) sendPassive(msg any) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return s.window.Control(data)
}

// Read the selection without a synthetic key or a focus change.
func (s *Stream) copySelection(ctx context.Context) error {
	t := s.tab
	if t.snapshot().VaultTainted || t.loginPinned() {
		return denied()
	}
	t.mu.Lock()
	main, document := t.media.mainFrameID, t.media.document
	t.mu.Unlock()
	frame, err := t.locateInputFrame(ctx, main, nil)
	if err != nil {
		return err
	}
	value, err := t.inputWorldValue(ctx, frame, 0, selectedText)
	if err != nil {
		return err
	}
	// Count UTF-8 bytes after JSON decoding. Quotes and escapes are not part of the selection.
	var text string
	if json.Unmarshal(value, &text) != nil {
		return staleRef()
	}
	if text == "" || t.values.Scrub(text) != text {
		return nil
	}
	c := t.control
	c.mu.Lock()
	view := c.page.views[s.viewer]
	c.mu.Unlock()
	t.mu.Lock()
	same := t.media.document == document && !t.info.VaultTainted
	t.mu.Unlock()
	if !view.focused || !same || t.loginPinned() || t.frameGeneration(frame.frame) != frame.document {
		return denied()
	}
	if len(text) > EvaluateLimit {
		return s.sendViewerError(ErrorCodeResultTooLarge, "Select up to 64 KiB of text to copy.")
	}
	return s.sendPassive(
		map[string]string{fieldType: clipboardEvent, fieldText: text, "client_id": view.id, "gesture_id": rand.Text()},
	)
}

// One extra code unit detects overflow without sending an unbounded value over CDP.
var selectedText = fmt.Sprintf(`(limit => {
 let el = document.activeElement;
 while (el?.shadowRoot?.activeElement) el = el.shadowRoot.activeElement;
 if (el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement) {
  if (el.type === "password" || el.selectionStart === null || el.selectionEnd === null) return "";
  return el.value.slice(el.selectionStart, Math.min(el.selectionEnd, el.selectionStart + limit));
 }
 return (getSelection()?.toString() || "").slice(0, limit);
})(%d)`, EvaluateLimit+1)

const MaxWaitingInputs = 256

type orderedInputKey struct{}

// HandleOrdered keeps a wheel in the socket worker until the passive queue dispatches it.
func (s *Stream) HandleOrdered(ctx context.Context, data []byte, received time.Time) error {
	return s.Handle(context.WithValue(ctx, orderedInputKey{}, received), data)
}

func (s *Stream) CancelInputs(ctx context.Context) error {
	v := s.viewer
	if v.mode == AttachOperate {
		if err := v.hub.control.Release(
			ctx,
			v.actor,
		); err != nil &&
			!errors.Is(err, &Error{Code: ErrorCodePermissionDenied}) {
			return err
		}
	}
	s.resetCapture()
	return s.sendViewerError(ErrorCodeStaleRef, "The page no longer accepts this input.")
}
