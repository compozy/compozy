package browser

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
)

// ViewerWindow is the per-socket flow controller implemented by wire.FrameWindow.
type ViewerWindow interface {
	Offer(jpeg []byte, motion bool, now time.Time) error
	Control(data []byte) error
	Pause(paused bool)
	Ack(now time.Time)
	Probe() error
	CheckBuffer(bytes int) error
}

type StreamHub struct {
	incarnation                   uint64
	cast                          tabCast
	mu                            sync.Mutex
	controlMu                     sync.Mutex
	tickets                       *AttachTickets
	control                       *SessionControl
	profileID, workspaceID, tabID string
	viewers                       map[*Viewer]struct{}
	closed                        bool
}

type Viewer struct {
	hub      *StreamHub
	actor    Actor
	mode     string
	window   ViewerWindow
	replaced chan struct{}
	input    displayMutex
	display  displayRequest // Protected by the tab viewport lock.
	mu       sync.Mutex
	closed   bool
}

func (t *liveTab) newHub() *StreamHub {
	// A new page of the same tab must never issue a previous snapshot ref.
	t.control.refs.next = &t.manager.nextRef
	h := NewStreamHub(t.owner.ProfileID, t.owner.WorkspaceID, t.id, t.manager.tickets, t.control)
	h.incarnation = t.incarnation
	return h
}

func NewStreamHub(profileID, workspaceID, tabID string, tickets *AttachTickets, c *SessionControl) *StreamHub {
	return &StreamHub{
		profileID:   profileID,
		workspaceID: workspaceID,
		tabID:       tabID,
		tickets:     tickets,
		control:     c,
		viewers:     make(map[*Viewer]struct{}),
	}
}

func (h *StreamHub) mintTicket(a Actor, b AttachBinding, takeover bool) (AttachTicket, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return AttachTicket{}, missingTab()
	}
	// WebSocket clients cannot read the response body of a failed upgrade.
	if !takeover && h.sameOperator(a, b.Mode) != nil {
		return AttachTicket{}, shownElsewhere()
	}
	return h.tickets.Mint(a, b, takeover, h.incarnation)
}

func shownElsewhere() error {
	return failure(ErrorCodeTabShownElsewhere, "This tab is shown in another window.")
}

// The caller holds h.mu. Read-only viewers never compete for the stream.
func (h *StreamHub) sameOperator(a Actor, mode string) *Viewer {
	if mode == AttachOperate {
		for v := range h.viewers {
			if v.mode == mode && v.actor.OwnerKey() == a.OwnerKey() {
				return v
			}
		}
	}
	return nil
}

func (h *StreamHub) Attach(token, mode string, window ViewerWindow) (*Viewer, error) {
	v, old, err := h.claim(token, mode, window)
	if err != nil {
		return nil, err
	}
	if err := v.publish(context.Background(), old); err != nil {
		return nil, err
	}
	return v, nil
}

func (h *StreamHub) Viewers() []*Viewer {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]*Viewer, 0, len(h.viewers))
	for v := range h.viewers {
		out = append(out, v)
	}
	return out
}

// A runtime switch reuses the tab ID. Revoke tickets once before publication,
// even when the old viewers disconnect after the new hub starts issuing tickets.
func (h *StreamHub) retire() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	h.closed = true
	h.tickets.InvalidateTab(h.profileID, h.workspaceID, pageKey{h.tabID, h.incarnation})
}

func (h *StreamHub) Close(ctx context.Context) error {
	h.retire()
	var first error
	for _, v := range h.Viewers() {
		if err := v.Disconnect(ctx); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func (v *Viewer) Window() ViewerWindow { return v.window }

// Only per-viewer flow controls bypass mutation admission.
func (v *Viewer) Handle(
	ctx context.Context,
	kind string,
	now time.Time,
	dispatch func(context.Context, uint64) error,
) error {
	return v.handle(ctx, kind, now, false, dispatch)
}

func (v *Viewer) handle(
	ctx context.Context,
	kind string,
	now time.Time,
	passive bool,
	dispatch func(context.Context, uint64) error,
) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	v.mu.Lock()
	if v.closed {
		v.mu.Unlock()
		return denied()
	}
	switch kind {
	case "ack":
		v.mu.Unlock()
		v.window.Ack(now)
		return nil
	case "pause", "resume":
		v.mu.Unlock()
		v.window.Pause(kind == "pause")
		return nil
	case inputProbe:
		v.mu.Unlock()
		return v.window.Probe()
	case inputFrameCap:
		v.mu.Unlock()
		return nil
	}
	if v.mode != AttachOperate {
		v.mu.Unlock()
		if err := v.window.Control([]byte(`{"type":"error","code":"permission_denied"}`)); err != nil {
			return err
		}
		return denied()
	}
	c := v.hub.control
	switch kind {
	case inputTakeControl:
		defer v.mu.Unlock()
		return c.take(ctx, v.actor, v)
	case inputReleaseControl:
		defer v.mu.Unlock()
		return c.Release(ctx, v.actor)
	case inputWheel:
		v.mu.Unlock()
		return c.passive(ctx, &passiveInput{viewer: v, action: inputWheel, dispatch: dispatch})
	case inputMouse, fieldKey, "text":
		// A hover or late release must not claim the page, even if its owner just left.
		if passive {
			break
		}
		if err := c.takeInput(ctx, v.actor, v); err != nil {
			v.mu.Unlock()
			return err
		}
	case actionResize, opNavigate, actionDialog, inputSelectMenu:
	default:
		v.mu.Unlock()
		return failure(ErrorCodeInvalidRequest, "The browser stream message type is invalid.")
	}
	// Bind this frame to the current epoch before releasing the connection
	// lock. Disconnect can now cancel a blocked write without waiting for it.
	state := c.Observe()
	v.mu.Unlock()
	if state.Owner != v.actor.OwnerKey() || state.Draining {
		return denied()
	}
	return c.mutate(ctx, v.actor, state.Epoch, func(work context.Context, epoch uint64) error {
		// Check again after the mutation queue. Disconnect can still cancel an active dispatch.
		if err := v.input.LockContext(work); err != nil {
			return err
		}
		defer v.input.Unlock()
		select {
		case <-v.replaced:
			return shownElsewhere()
		default:
			return dispatch(work, epoch)
		}
	})
}

// Direct input can claim a free page. Only an explicit Take can interrupt its owner.
func (c *SessionControl) takeInput(ctx context.Context, a Actor, viewer *Viewer) error {
	if err := c.lockAdmission(ctx); err != nil {
		return err
	}
	if c.state.Draining || !c.sameScope(a) || c.state.Owner != Unclaimed && !c.owns(a) {
		c.mu.Unlock()
		return denied()
	}
	if c.owns(a) {
		if a.Kind == ActorHuman {
			c.humanInputLocked(viewer)
		}
		c.mu.Unlock()
		return nil
	}
	return c.transferFrom(ctx, a, viewer)
}

// Disconnect runs the same fence as explicit release. The driver releases
// all held keys and mouse buttons before another writer can act.
func (v *Viewer) Disconnect(ctx context.Context) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.closed {
		return nil
	}
	h := v.hub
	// Fill needs the viewer list to publish. Wait before locking the hub.
	if v.mode == AttachOperate {
		h.control.admission.Lock()
	}
	v.closed = true
	departed := v.forgetScreen(false)
	h.mu.Lock()
	delete(h.viewers, v)
	if v.mode != AttachOperate {
		h.mu.Unlock()
		if departed {
			return h.control.expireHuman(ctx, 0)
		}
		return nil
	}
	// A reconnect with the same identity must observe the release fence.
	// Let Fill see the remaining viewers before the transfer notifies it.
	c := h.control
	c.mu.Lock()
	h.mu.Unlock()
	c.admission.Unlock()
	if !c.owns(v.actor) || c.owner.Kind == ActorHuman && !departed {
		c.mu.Unlock()
		return nil
	}
	if c.state.Draining {
		// A failed takeover must not restore a disconnected owner on recovery.
		c.owner = Actor{}
		c.state.Owner = Unclaimed
		c.mu.Unlock()
		return nil
	}
	if c.owner.Kind == ActorHuman {
		c.mu.Unlock()
		return c.expireHuman(ctx, 0)
	}
	return c.transfer(ctx, Actor{})
}

func (h *StreamHub) BroadcastControl() error {
	return h.sendControl(nil)
}

// An agent can claim a released tab without advancing the epoch. Serialize
// each snapshot with its delivery, including the first message on attach.
func (h *StreamHub) sendControl(attaching *Viewer) error {
	h.controlMu.Lock()
	defer h.controlMu.Unlock()
	data, err := json.Marshal(struct {
		Type string `json:"type"`
		ControlState
		Features []string `json:"features"`
	}{opControl, h.control.Observe(), []string{"display", "frame_meta", "on_screen", inputPassive}})
	if err != nil {
		return err
	}
	if attaching != nil {
		return attaching.window.Control(data)
	}
	var first error
	for _, v := range h.Viewers() {
		if err := v.window.Control(data); err != nil && first == nil {
			first = err
		}
	}
	return first
}

type menuSelection struct {
	Index    *int    `json:"index,omitempty"`
	Value    *string `json:"value,omitempty"`
	Selector string  `json:"selector,omitempty"`
}

const selectMenuScript = `(({index,value,selector})=>{
 const select=document.activeElement;
 if(!(select instanceof HTMLSelectElement)||select.matches(':disabled'))return false;
 if(selector&&!select.matches(selector))return false;
 const option=index===undefined?Array.from(select.options).find(o=>o.value===value):select.options[index];
 if(!option||option.matches(':disabled')||(value!==undefined&&value!==option.value))return false;
 select.selectedIndex=option.index;
 for(const name of ['input','change'])select.dispatchEvent(new Event(name,{bubbles:true}));
 return true;
})`

func (t *liveTab) selectMenu(ctx context.Context, epoch uint64, selection menuSelection) error {
	if selection.Index == nil && selection.Value == nil || selection.Index != nil && *selection.Index < 0 {
		return invalidAction()
	}
	data, err := json.Marshal(selection)
	if err != nil {
		return err
	}
	params := map[string]any{
		fieldExpression:    selectMenuScript + "(" + string(data) + ")",
		fieldReturnByValue: true,
		fieldSilent:        true,
	}
	var reply evaluateReply
	if err := t.driver.Call(ctx, "", epoch, cdpEvaluate, params, &reply); err != nil {
		return err
	}
	if reply.ExceptionDetails != nil || string(reply.Result.Value) != cdpTrue {
		return invalidAction()
	}
	return nil
}

// All visible viewers share one Chromium subscription. Each viewer keeps at
// most one pending image. The socket writer owns encoding and frame credit.
type castFrame struct {
	data                 string
	revision, generation uint64
	scale                float64
}

type tabCast struct {
	mu          sync.Mutex
	readers     sync.RWMutex
	subscribers map[*Stream]struct{}
	cancel      context.CancelFunc
	done        chan struct{}
}

type screencastSource interface {
	SubscribeScreencast(context.Context) (<-chan CDPEvent, error)
}

func subscribeCast(ctx context.Context, page PageDriver) (<-chan CDPEvent, error) {
	if source, ok := page.(screencastSource); ok {
		return source.SubscribeScreencast(ctx)
	}
	return page.SubscribeEvents(ctx)
}

func (s *Stream) setCasting(ctx context.Context, active bool) error {
	t := s.tab
	cast := &t.hub.cast
	cast.mu.Lock()
	defer cast.mu.Unlock()
	_, attached := cast.subscribers[s]
	if attached == active {
		return nil
	}
	if !active {
		cast.readers.Lock()
		delete(cast.subscribers, s)
		cast.readers.Unlock()
		s.latest.Store(nil)
		if len(cast.subscribers) > 0 {
			return nil
		}
		cast.cancel()
		<-cast.done
		return headless.StopScreencast(ctx, t.driver)
	}
	if len(cast.subscribers) == 0 {
		life, cancel := context.WithCancel(t.media.life)
		events, err := subscribeCast(life, t.driver)
		if err != nil {
			cancel()
			return err
		}
		if err := headless.StartScreencast(ctx, t.driver); err != nil {
			cancel()
			return errors.Join(err, headless.StopScreencast(ctx, t.driver))
		}
		cast.subscribers = make(map[*Stream]struct{})
		cast.cancel = cancel
		cast.done = make(chan struct{})
		cast.subscribers[s] = struct{}{}
		go t.forwardCast(life, events, cast.done)
		return nil
	}
	cast.readers.Lock()
	cast.subscribers[s] = struct{}{}
	cast.readers.Unlock()
	return nil
}

func (t *liveTab) forwardCast(ctx context.Context, events <-chan CDPEvent, done chan struct{}) {
	defer close(done)
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-events:
			if !ok {
				t.hub.failCast(ctx)
				return
			}
			if e.SessionID != "" || e.Method != headless.ScreencastFrameEvent {
				continue
			}
			// Capture the revision before the ACK. Fill can publish during the call.
			rev, available := t.media.viewport.castRevision()
			generation := t.control.Refs().annotationSequence()
			data, err := headless.AcceptScreencastFrame(ctx, t.driver, e.Params)
			if err != nil {
				t.hub.failCast(ctx)
				return
			}
			if !available || t.vault.Tainted(t.id) {
				continue
			}
			frame := &castFrame{
				data:       data,
				revision:   rev,
				generation: generation,
				scale:      t.snapshot().Scale,
			}
			t.hub.cast.publish(frame)
		}
	}
}

func (c *tabCast) publish(frame *castFrame) {
	c.readers.RLock()
	defer c.readers.RUnlock()
	for stream := range c.subscribers {
		if !stream.window.Paused() {
			stream.latest.Store(frame)
			stream.window.Wake()
		}
	}
}

func (h *StreamHub) failCast(ctx context.Context) {
	h.cast.readers.RLock()
	defer h.cast.readers.RUnlock()
	if ctx.Err() != nil {
		return
	}
	for s := range h.cast.subscribers {
		s.castFailed.Store(true)
		s.window.Wake()
	}
}
