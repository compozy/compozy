package browser

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/browser/wire"
	"github.com/compozy/compozy/internal/ctxlock"
)

// ViewerWindow is the per-socket flow controller implemented by wire.FrameWindow.
type ViewerWindow interface {
	Offer(jpeg []byte, motion bool, now time.Time) error
	Control(data []byte) error
	PageNotice(tabID string, logger *slog.Logger) error
	DiscardFrames()
	Pause(paused bool)
	Ack(now time.Time)
	Probe() error
	CheckBuffer(bytes int) error
}

type StreamHub struct {
	incarnation                   uint64
	cast                          tabCast
	still                         streamStill
	mu                            sync.Mutex
	controlMu                     sync.Mutex
	tickets                       *AttachTickets
	control                       *SessionControl
	profileID, workspaceID, tabID string
	viewers                       map[*Viewer]struct{}
	closed                        bool
}

type Viewer struct {
	stream   *Stream
	hub      *StreamHub
	actor    Actor
	mode     string
	window   ViewerWindow
	replaced chan struct{}
	input    ctxlock.Mutex
	display  displayRequest // Protected by the tab viewport lock.
	mu       sync.Mutex
	closed   bool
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
	requireOwner bool,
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
		// A hover, late release or key from an older viewport cannot claim the page.
		if requireOwner {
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
	return v.dispatchOwned(ctx, kind, state, dispatch)
}

func (v *Viewer) dispatchOwned(
	ctx context.Context,
	kind string,
	state ControlState,
	dispatch func(context.Context, uint64) error,
) error {
	c := v.hub.control
	if state.Owner != v.actor.OwnerKey() || state.Draining {
		return denied()
	}
	if kind == actionDialog {
		return c.dispatchDialog(ctx, v.actor, state.Epoch, func(work context.Context, epoch uint64) error {
			select {
			case <-v.replaced:
				return shownElsewhere()
			default:
				return dispatch(work, epoch)
			}
		})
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

// Only one operate stream can attach per owner. Match it under the same
// lock as the epoch, then release the lock before writing to any window.
func (h *StreamHub) controlSnapshot(viewers []*Viewer) (ControlState, *Viewer) {
	c := h.control
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, v := range viewers {
		if v.mode == AttachOperate && c.owns(v.actor) {
			return c.state, v
		}
	}
	return c.state, nil
}

// An agent can claim a released tab without advancing the epoch. Serialize
// each snapshot with its delivery, including the first message on attach.
func (h *StreamHub) sendControl(attaching *Viewer) error {
	h.controlMu.Lock()
	defer h.controlMu.Unlock()
	viewers := []*Viewer{attaching}
	if attaching == nil {
		viewers = h.Viewers()
	}
	state, driver := h.controlSnapshot(viewers)
	event := struct {
		Type string `json:"type"`
		ControlState
		Driving  bool     `json:"driving"`
		Features []string `json:"features"`
	}{
		Type:         opControl,
		ControlState: state,
		Features:     wire.ControlFeatures(),
	}
	var first error
	for _, v := range viewers {
		event.Driving = v == driver
		data, err := json.Marshal(event)
		if err != nil {
			return err
		}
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
