package browser

import (
	"context"
	"errors"
	"math"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/browser/wire"
)

// All visible viewers share one Chromium subscription. Each viewer keeps at
// most one pending image. The socket writer owns encoding and frame credit.
type castFrame struct {
	received             time.Time
	data                 string
	quality              int
	revision, generation uint64
	scale                float64
}

type tabCast struct {
	mu sync.Mutex

	readers     sync.RWMutex
	subscribers map[*Stream]headless.ScreencastOptions
	options     headless.ScreencastOptions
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

func (s *Stream) castOptions() headless.ScreencastOptions {
	s.viewer.mu.Lock()
	limits := s.limits
	s.viewer.mu.Unlock()
	state := &s.tab.media.viewport
	state.mu.Lock()
	display := s.viewer.display
	info := s.tab.snapshot()
	state.mu.Unlock()
	width, height := s.frameSize(display, &info, limits.width, false, &wire.FrameMeta{})
	if width == 0 {
		vp := info.pageViewport()
		width, height = vp.Width, vp.Height
	}
	return headless.ScreencastOptions{
		MaxWidth:  width,
		MaxHeight: height,
		Quality:   min(DefaultStreamQuality, limits.jpegQuality()),
	}
}

func (c *tabCast) target() headless.ScreencastOptions {
	var next headless.ScreencastOptions
	for _, v := range c.subscribers {
		next.MaxWidth = max(next.MaxWidth, v.MaxWidth)
		next.MaxHeight = max(next.MaxHeight, v.MaxHeight)
		next.Quality = max(next.Quality, v.Quality)
	}
	return next
}
func (c *tabCast) needsStart(next headless.ScreencastOptions) bool {
	prev := c.options
	return c.cancel == nil || next.Quality > prev.Quality || next.MaxWidth > prev.MaxWidth || next.MaxHeight > prev.MaxHeight ||
		next.MaxWidth*100 < prev.MaxWidth*85 ||
		next.MaxHeight*100 < prev.MaxHeight*85
}

func (s *Stream) setCasting(ctx context.Context, active bool) error {
	t := s.tab
	c := &t.hub.cast
	c.mu.Lock()
	defer c.mu.Unlock()
	var opts headless.ScreencastOptions
	if active {
		opts = s.castOptions()
	}
	if prev, exists := c.subscribers[s]; exists == active && prev == opts {
		return nil
	}
	c.readers.Lock()
	if active {
		if c.subscribers == nil {
			c.subscribers = make(map[*Stream]headless.ScreencastOptions)
		}
		c.subscribers[s] = opts
	} else {
		delete(c.subscribers, s)
		s.latest.Store(nil)
	}
	c.readers.Unlock()
	next := c.target()
	if len(c.subscribers) > 0 && !c.needsStart(next) {
		return nil
	}
	if c.cancel != nil {
		c.cancel()
		<-c.done
		c.cancel = nil
		if err := headless.StopScreencast(ctx, t.driver); err != nil {
			t.hub.failCast(t.media.life)
			return err
		}
	}
	if len(c.subscribers) == 0 {
		return nil
	}
	life, cancel := context.WithCancel(t.media.life)
	events, err := subscribeCast(life, t.driver)
	if err == nil {
		err = headless.StartScreencast(ctx, t.driver, next)
		if err != nil {
			err = errors.Join(err, headless.StopScreencast(ctx, t.driver))
		}
	}
	if err != nil {
		cancel()
		t.hub.failCast(t.media.life)
		return err
	}
	c.cancel = cancel
	c.options = next
	c.done = make(chan struct{})
	go t.forwardCast(life, events, c.done)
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
			received := time.Now()
			pic, err := headless.DecodeScreencastFrame(e.Params)
			if err == nil {
				err = headless.AckScreencastFrame(ctx, t.driver, pic.Session)
			}
			if err != nil {
				t.hub.failCast(ctx)
				return
			}
			info := t.snapshot()
			vp := info.pageViewport()
			if !available || t.vault.Tainted(t.id) || info.VaultTainted || pic.Metadata.DeviceWidth > 0 &&
				(math.Abs(pic.Metadata.DeviceWidth-float64(vp.Width)) > 1 || math.Abs(pic.Metadata.DeviceHeight-float64(vp.Height)) > 1) {
				continue
			}
			frame := &castFrame{
				received: received, data: pic.Data, quality: t.hub.cast.options.Quality,
				revision:   rev,
				generation: generation,
				scale:      info.Scale,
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
			stream.window.Picture(frame.received)
			stream.window.CastAck(time.Now())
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
