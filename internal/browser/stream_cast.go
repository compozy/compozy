package browser

import (
	"context"
	"encoding/base64"
	"errors"
	"image/jpeg"
	"log/slog"
	"math"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/browser/driver/headless"
	"github.com/compozy/compozy/internal/browser/wire"
)

// All visible viewers share one Chromium subscription. Each viewer keeps at
// most one pending image. The socket writer owns encoding and frame credit.
type castFrame struct {
	received             time.Time
	ackInterval          time.Duration
	data                 string
	quality, maxWidth    int
	initial              bool
	revision, generation uint64
	scale                float64
}

type tabCast struct {
	session, minimum int
	mu               sync.Mutex
	ready            chan struct{}
	lastAck          time.Time
	ackInterval      time.Duration
	pending          *castFrame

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
	var meta wire.FrameMeta
	width, height := s.frameSize(display, &info, limits.width, false, &meta)
	if width == 0 {
		vp := info.pageViewport()
		width, height = vp.Width, vp.Height
	}
	quality := min(DefaultStreamQuality, limits.jpegQuality())
	if width > 0 && s.window.Backlogged(time.Now()) {
		motion := meta.MotionWidth
		height = (height*motion + width - 1) / width
		width = motion
		quality = min(quality, jpeg.DefaultQuality)
	}
	return headless.ScreencastOptions{MaxWidth: width, MaxHeight: height, Quality: quality}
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
	return c.cancel == nil || next.Quality > prev.Quality || next.MaxWidth > prev.MaxWidth ||
		next.MaxHeight > prev.MaxHeight ||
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
		if err := ctx.Err(); err != nil {
			return err
		}
		opts = s.castOptions()
	}
	if prev, exists := c.subscribers[s]; exists == active && prev == opts {
		return nil
	}
	c.readers.Lock()
	if c.ready == nil {
		c.ready = make(chan struct{}, 1)
	}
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
	c.wake()
	next := c.target()
	if len(c.subscribers) > 0 && !c.needsStart(next) {
		return nil
	}
	return t.restartCastLocked(next)
}

// The cast belongs to the tab. A viewer can leave while Chromium starts the replacement.
func (t *liveTab) restartCastLocked(next headless.ScreencastOptions) error {
	c := &t.hub.cast
	restart := c.cancel != nil
	if restart {
		c.cancel()
		<-c.done
		c.cancel = nil
		c.minimum = max(c.minimum, c.session) + 1
		c.pending = nil
		for stream, demand := range c.subscribers {
			stream.pictureMu.Lock()
			stream.latest.Store(nil)
			restore := demand.MaxWidth > c.options.MaxWidth || demand.Quality > c.options.Quality
			stream.window.CastRestart(time.Now(), restore)
			stream.pictureMu.Unlock()
		}
		if err := headless.StopScreencast(t.media.life, t.driver); err != nil {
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
		ctx, stop := context.WithTimeout(t.media.life, 3*time.Second)
		err = t.withActivePage(ctx, 0, retrySameTab, func(work context.Context) error {
			return headless.StartScreencast(work, t.driver, next)
		})
		stop()
		if err != nil {
			err = errors.Join(err, headless.StopScreencast(t.media.life, t.driver))
		}
	}
	if err != nil {
		cancel()
		t.hub.failCast(t.media.life)
		return err
	}
	// The scroll trace correlates successful CDP starts with arrivals, including skipped pictures.
	if os.Getenv("COMPOZY_INTERNAL_BROWSER_STREAM_TRACE") == "1" {
		slog.InfoContext(life, "browser.cast.started", fieldTabID, t.id,
			"at_ms", time.Now().UnixMilli(), "width", next.MaxWidth, "restart", restart)
	}
	c.minimum = max(1, c.minimum)
	c.cancel = cancel
	c.options = next
	c.lastAck = time.Time{}
	c.ackInterval = 0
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
			if err := t.deliverCast(ctx, e); err != nil {
				t.hub.failCast(ctx)
				return
			}
		}
	}
}

func (t *liveTab) deliverCast(ctx context.Context, e CDPEvent) error {
	c := &t.hub.cast
	received := time.Now()
	rev, available := t.media.viewport.castRevision()
	gen, painted := t.castStamp(e.Order)
	pic, err := headless.DecodeScreencastFrame(e.Params)
	if err != nil {
		return err
	}
	if pic.Session < c.minimum || pic.Session < c.session {
		return nil
	}
	initial := c.lastAck.IsZero() && c.minimum > 1
	c.session = pic.Session
	info := t.snapshot()
	vp := info.pageViewport()
	current := pic.Metadata.DeviceWidth == 0 ||
		math.Abs(pic.Metadata.DeviceWidth-float64(vp.Width)) <= 1 &&
			math.Abs(pic.Metadata.DeviceHeight-float64(vp.Height)) <= 1 &&
			!staleSurface(pic.Data, vp)
	c.pending = nil
	if current && available && painted && !t.vault.Tainted(t.id) && !info.VaultTainted {
		c.pending = &castFrame{
			received:    received,
			ackInterval: c.ackInterval,
			data:        pic.Data,
			quality:     c.options.Quality,
			maxWidth:    c.options.MaxWidth,
			initial:     initial,
			revision:    rev,
			generation:  gen,
			scale:       info.Scale,
		}
		c.publish(c.pending)
	}
	if err := c.pace(ctx); err != nil {
		return err
	}
	c.lastAck = time.Now()
	if err := headless.AckScreencastFrame(ctx, t.driver, pic.Session); err != nil {
		return err
	}
	c.readers.RLock()
	defer c.readers.RUnlock()
	for s := range c.subscribers {
		s.window.CastAck(time.Now(), initial)
	}
	c.pending = nil
	return nil
}

// Chromium can describe the new page size and still send the pixels of the previous surface.
// It keeps the proportions of the surface, so other proportions show an earlier size.
func staleSurface(data string, page Viewport) bool {
	cfg, err := jpeg.DecodeConfig(base64.NewDecoder(base64.StdEncoding, strings.NewReader(data)))
	if err != nil {
		// The viewer path reports a damaged picture.
		return false
	}
	// Each side of the picture and of the page can differ by one pixel after rounding.
	difference := cfg.Width*page.Height - cfg.Height*page.Width
	return max(difference, -difference) > 2*(cfg.Width+cfg.Height+page.Width+page.Height)
}

func (c *tabCast) wake() {
	c.readers.RLock()
	defer c.readers.RUnlock()
	select {
	case c.ready <- struct{}{}:
	default:
	}
}

// Only the cast goroutine owns pending and lastAck. A slow viewer cannot delay its peers.
func (c *tabCast) ackDelay(now time.Time) (time.Duration, time.Duration, bool) {
	c.readers.RLock()
	defer c.readers.RUnlock()
	fps, visible := 0, 0
	for s := range c.subscribers {
		if s.window.Paused() {
			continue
		}
		visible++
		if c.pending != nil && s.latest.Load() == c.pending {
			continue
		}
		s.viewer.mu.Lock()
		fps = max(fps, s.fpsLocked())
		s.viewer.mu.Unlock()
	}
	if fps == 0 {
		return 0, 0, visible == 0
	}
	if c.lastAck.IsZero() {
		return 0, 0, true
	}
	interval := time.Second / time.Duration(fps)
	return max(0, interval-now.Sub(c.lastAck)), interval, true
}

func (c *tabCast) pace(ctx context.Context) error {
	for {
		delay, interval, ok := c.ackDelay(time.Now())
		if ok && delay == 0 {
			// One picture is in flight. This ACK sets the pace of the next
			// picture, even if the fastest viewer leaves before it arrives.
			c.ackInterval = interval
			return ctx.Err()
		}
		var wake <-chan time.Time
		var timer *time.Timer
		if ok {
			timer = time.NewTimer(delay)
			wake = timer.C
		}
		select {
		case <-ctx.Done():
			if timer != nil {
				timer.Stop()
			}
			return ctx.Err()
		case <-wake:
		case <-c.ready:
			if timer != nil {
				timer.Stop()
			}
		}
	}
}

func (c *tabCast) publish(frame *castFrame) {
	c.readers.RLock()
	defer c.readers.RUnlock()
	for stream := range c.subscribers {
		if !stream.window.Paused() {
			stream.pictureMu.Lock()
			if !frame.initial {
				stream.window.Picture(frame.received)
			}
			if stream.latest.Swap(frame) != nil {
				stream.metrics.dropped.Add(1)
			}
			stream.pictureMu.Unlock()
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
