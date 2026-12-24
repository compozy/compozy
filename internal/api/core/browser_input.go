package core

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/browser/wire"
)

const (
	browserInputMouse = "mouse"
	browserInputPause = "pause"
	browserInputWheel = "wheel"
	browserInputTake  = "take_control"
)

type queuedBrowserInput struct {
	ctx                 context.Context
	received            time.Time
	data                []byte
	move, wheel, merged bool
	control, take       bool
	operatorInput       bool
	pointer             browserPointer
}

type browserPointer struct {
	wire.PointerState
	Type       string  `json:"type"`
	Action     string  `json:"action,omitempty"`
	Event      string  `json:"event,omitempty"`
	Button     string  `json:"button,omitempty"`
	Left       bool    `json:"left,omitempty"`
	ClickCount int     `json:"clickCount,omitempty"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
}

func (i *queuedBrowserInput) merge(prev *queuedBrowserInput) bool {
	if i.move && prev.move {
		return i.pointer.Matches(prev.pointer.PointerState)
	}
	if !i.wheel || !prev.wheel || i.pointer.Type != prev.pointer.Type ||
		!i.pointer.AddWheel(prev.pointer.PointerState) {
		return false
	}
	i.received = prev.received
	i.merged = true
	return true
}

type browserInputQueue struct {
	mu                        sync.Mutex
	ready, controlReady       chan struct{}
	items                     []queuedBrowserInput
	controls                  int
	active, answering         bool
	canInterrupt, interrupted bool
	mergeTail                 bool
	parent, work              context.Context
	cancel                    context.CancelCauseFunc
}

func newBrowserInputQueue(ctx context.Context) *browserInputQueue {
	work, cancel := context.WithCancelCause(ctx)
	return &browserInputQueue{
		parent: ctx, work: work, cancel: cancel,
		ready: make(chan struct{}, 1), controlReady: make(chan struct{}, 1),
	}
}

func (q *browserInputQueue) stop() { q.cancel(nil) }

// The reader handles flow control directly. A navigation reserves its place
// before the worker waits on any previous page command.
func (q *browserInputQueue) receive(s *browser.Stream, w *wire.FrameWindow, data []byte, now time.Time) error {
	kind, _, err := wire.DecodeClient(data)
	if err != nil {
		return err
	}
	switch kind {
	case "ack":
		w.Ack(now)
		return nil
	case "probe":
		return w.Probe()
	case browserInputPause, "resume":
		w.Pause(kind == browserInputPause)
		return nil
	}
	item := queuedBrowserInput{
		data: data, received: now, ctx: q.work,
		control: kind == "dialog" || kind == browserInputTake, take: kind == browserInputTake,
		operatorInput: operatorBrowserInput(kind),
	}
	if kind == "navigate" {
		item.ctx, err = s.PrepareNavigation(item.ctx, data)
		if err != nil {
			return err
		}
	}
	if kind == browserInputMouse || kind == browserInputWheel || kind == "passive_action" {
		p := &item.pointer
		if err := json.Unmarshal(data, p); err != nil {
			return err
		}
		action := p.Action
		if action == "" {
			action = p.Event
		}
		item.move = kind == browserInputMouse && !p.Left && p.Button != "right" && action == "mouseMoved"
		item.wheel = !p.Left && (kind == browserInputWheel || kind == "passive_action" && action == browserInputWheel)
	}
	q.push(item)
	return nil
}

func operatorBrowserInput(kind string) bool {
	return kind == browserInputMouse || kind == "key" || kind == "text"
}

func (q *browserInputQueue) push(item queuedBrowserInput) {
	q.mu.Lock()
	defer q.mu.Unlock()
	n := len(q.items)
	if q.mergeTail && n > 0 && item.merge(&q.items[n-1]) {
		q.items[n-1] = item
		return
	}
	// In-flight commands still count against the shared socket limit.
	if q.active {
		n++
	}
	if q.answering {
		n++
	}
	if n >= browser.MaxWaitingInputs {
		if i := slices.IndexFunc(q.items, func(e queuedBrowserInput) bool { return e.move }); i >= 0 {
			q.items = slices.Delete(q.items, i, i+1)
		} else if item.move {
			return
		} else {
			q.cancel(browser.ErrInputOverflow)
			q.work, q.cancel = context.WithCancelCause(q.parent)
			q.items = []queuedBrowserInput{{ctx: q.work}}
			q.controls = 0
			// New controls must wait for the release fence in the new context.
			q.canInterrupt = false
			signalBrowserInput(q.ready)
			return
		}
	}
	q.items = append(q.items, item)
	// Removing a control from the tail must not merge moves or wheels across it.
	q.mergeTail = item.move || item.wheel
	if item.control {
		q.controls++
		if q.canInterrupt {
			signalBrowserInput(q.controlReady)
		}
	}
	signalBrowserInput(q.ready)
}

func signalBrowserInput(ready chan struct{}) {
	select {
	case ready <- struct{}{}:
	default:
	}
}

func (q *browserInputQueue) next() (queuedBrowserInput, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.active = !q.answering && len(q.items) > 0
	q.canInterrupt, q.interrupted = false, false
	if !q.active {
		return queuedBrowserInput{}, false
	}
	item := q.items[0]
	q.items[0] = queuedBrowserInput{}
	q.items = q.items[1:]
	q.canInterrupt = !item.control && item.data != nil
	if item.control {
		q.controls--
	}
	if q.canInterrupt && q.controls > 0 {
		signalBrowserInput(q.controlReady)
	}
	return item, true
}

// A page command can wait for the very dialog answer behind it. Only the
// second worker can pass that command. The two workers never answer together.
func (q *browserInputQueue) nextControl() (queuedBrowserInput, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.answering = false
	if !q.canInterrupt {
		if !q.active && len(q.items) > 0 {
			signalBrowserInput(q.ready)
		}
		return queuedBrowserInput{}, false
	}
	if q.controls == 0 {
		return queuedBrowserInput{}, false
	}
	i := slices.IndexFunc(q.items, func(item queuedBrowserInput) bool { return item.control })
	item := q.items[i]
	q.controls--
	q.items = slices.Delete(q.items, i, i+1)
	q.answering = true
	q.interrupted = q.interrupted || item.take
	return item, true
}

func (q *browserInputQueue) start(ctx context.Context, s *browser.Stream, cancel context.CancelFunc) func() {
	var workers sync.WaitGroup
	workers.Go(func() {
		defer cancel()
		q.run(ctx, s, q.ready, q.next)
	})
	workers.Go(func() {
		defer cancel()
		q.run(ctx, s, q.controlReady, q.nextControl)
	})
	return func() {
		cancel()
		q.stop()
		workers.Wait()
	}
}

func (q *browserInputQueue) run(
	ctx context.Context,
	s *browser.Stream,
	ready <-chan struct{},
	next func() (queuedBrowserInput, bool),
) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-ready:
		}
		for ctx.Err() == nil {
			item, ok := next()
			if !ok {
				break
			}
			err := q.dispatch(ctx, s, item)
			if err != nil && item.ctx.Err() == nil && !q.recoverable(item, err) {
				return
			}
		}
	}
}

func (q *browserInputQueue) recoverable(item queuedBrowserInput, err error) bool {
	// A frame sent before the operator started an annotation can arrive after
	// the page froze. Reject the input without disconnecting its viewer.
	if errors.Is(err, &browser.Error{Code: browser.ErrorCodePermissionDenied}) ||
		item.operatorInput && errors.Is(err, &browser.Error{Code: browser.ErrorCodeAnnotating}) {
		return true
	}
	// Taking control cancels mutations from the previous epoch, including a waiting wheel.
	q.mu.Lock()
	defer q.mu.Unlock()
	return !item.control && q.interrupted && errors.Is(err, &browser.Error{Code: browser.ErrorCodeControlLost})
}

func (q *browserInputQueue) dispatch(ctx context.Context, s *browser.Stream, item queuedBrowserInput) error {
	if item.data == nil {
		return s.CancelInputs(ctx)
	}
	if item.merged {
		data, err := json.Marshal(item.pointer)
		if err != nil {
			return err
		}
		item.data = data
	}
	return s.HandleOrdered(item.ctx, item.data, item.received)
}
