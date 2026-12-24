package browser

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
)

// All visible viewers share one Chromium subscription. Each viewer keeps at
// most one pending image. The socket writer owns encoding and frame credit.
type castFrame struct {
	received             time.Time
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
				received: time.Now(), data: data,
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
			if stream.latest.Swap(frame) != nil {
				stream.metrics.dropped.Add(1)
			}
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
