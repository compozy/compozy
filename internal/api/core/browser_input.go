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

const browserInputPause string = "pause"

type queuedBrowserInput struct {
	ctx                context.Context
	received           time.Time
	data               []byte
	move               bool
	buttons, modifiers int
	revision           *uint64
	generation         uint64
}

func (i queuedBrowserInput) replaces(prev queuedBrowserInput) bool {
	return i.move && prev.move && i.buttons == prev.buttons && i.modifiers == prev.modifiers &&
		i.generation == prev.generation &&
		(i.revision == nil && prev.revision == nil ||
			i.revision != nil && prev.revision != nil && *i.revision == *prev.revision)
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
	if kind == "mouse" {
		var mouse struct {
			Action, Event, Button string
			Buttons, Modifiers    int
			Revision              *uint64
			Generation            uint64
			Left                  bool
		}
		if err := json.Unmarshal(data, &mouse); err != nil {
			return err
		}
		item.move = !mouse.Left && mouse.Button != "right" &&
			(mouse.Action == "mouseMoved" || mouse.Action == "" && mouse.Event == "mouseMoved")
		item.buttons, item.modifiers = mouse.Buttons, mouse.Modifiers
		item.revision, item.generation = mouse.Revision, mouse.Generation
	}
	q.push(item)
	return nil
}

func (q *browserInputQueue) push(item queuedBrowserInput) {
	q.mu.Lock()
	defer q.mu.Unlock()
	n := len(q.items)
	if n > 0 && item.replaces(q.items[n-1]) {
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
	return s.HandleOrdered(item.ctx, item.data, item.received)
}
