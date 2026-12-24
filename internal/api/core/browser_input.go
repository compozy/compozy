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
	browserInputPause = "pause"
	browserInputWheel = "wheel"
)

type queuedBrowserInput struct {
	ctx                 context.Context
	received            time.Time
	data                []byte
	move, wheel, merged bool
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
	mu           sync.Mutex
	ready        chan struct{}
	items        []queuedBrowserInput
	active       bool
	parent, work context.Context
	stop         context.CancelFunc
}

func newBrowserInputQueue(ctx context.Context) *browserInputQueue {
	work, cancel := context.WithCancel(ctx)
	return &browserInputQueue{parent: ctx, work: work, stop: cancel, ready: make(chan struct{}, 1)}
}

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
	item := queuedBrowserInput{data: data, received: now, ctx: q.work}
	if kind == "navigate" {
		item.ctx, err = s.PrepareNavigation(item.ctx, data)
		if err != nil {
			return err
		}
	}
	if kind == "mouse" || kind == browserInputWheel || kind == "passive_action" {
		p := &item.pointer
		if err := json.Unmarshal(data, p); err != nil {
			return err
		}
		action := p.Action
		if action == "" {
			action = p.Event
		}
		item.move = kind == "mouse" && !p.Left && p.Button != "right" && action == "mouseMoved"
		item.wheel = !p.Left && (kind == browserInputWheel || kind == "passive_action" && action == browserInputWheel)
	}
	q.push(item)
	return nil
}

func (q *browserInputQueue) push(item queuedBrowserInput) {
	q.mu.Lock()
	defer q.mu.Unlock()
	n := len(q.items)
	if n > 0 && item.merge(&q.items[n-1]) {
		q.items[n-1] = item
		return
	}
	// The worker waits for passive dispatch too. Count that slot until it returns.
	if q.active {
		n++
	}
	if n >= browser.MaxWaitingInputs {
		if i := slices.IndexFunc(q.items, func(e queuedBrowserInput) bool { return e.move }); i >= 0 {
			q.items = slices.Delete(q.items, i, i+1)
		} else if item.move {
			return
		} else {
			q.stop()
			q.work, q.stop = context.WithCancel(q.parent)
			q.items = []queuedBrowserInput{{ctx: q.work}}
			return
		}
	}
	q.items = append(q.items, item)
	select {
	case q.ready <- struct{}{}:
	default:
	}
}

func (q *browserInputQueue) next() (queuedBrowserInput, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.active = len(q.items) > 0
	if !q.active {
		return queuedBrowserInput{}, false
	}
	item := q.items[0]
	q.items[0] = queuedBrowserInput{}
	q.items = q.items[1:]
	return item, true
}

func (q *browserInputQueue) run(ctx context.Context, s *browser.Stream) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-q.ready:
		}
		for ctx.Err() == nil {
			item, ok := q.next()
			if !ok {
				break
			}
			err := q.dispatch(ctx, s, item)
			if err != nil && item.ctx.Err() == nil &&
				!errors.Is(err, &browser.Error{Code: browser.ErrorCodePermissionDenied}) {
				return
			}
		}
	}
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
