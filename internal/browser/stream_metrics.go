package browser

import (
	"bytes"
	"context"
	"image/jpeg"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

type latencySamples struct {
	values       [200]time.Duration
	index, count int
}

func (l *latencySamples) add(d time.Duration) {
	l.values[l.index] = d
	l.index = (l.index + 1) % len(l.values)
	l.count = min(l.count+1, len(l.values))
}

func (l *latencySamples) p95() int64 {
	if l.count == 0 {
		return 0
	}
	v := slices.Clone(l.values[:l.count])
	slices.Sort(v)
	return v[(95*l.count-1)/100].Milliseconds()
}

type streamMetrics struct {
	mu                   sync.Mutex
	start, queued        time.Time
	cssWidth             int
	capture, send, input latencySamples
	sent                 [320]time.Time
	dropped, stills      atomic.Uint64
	last                 StreamStats
}

func (m *streamMetrics) inputSince(start time.Time) {
	if start.IsZero() {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.input.add(time.Since(start))
}

func (m *streamMetrics) offered(start time.Time, width int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.queued = time.Now()
	m.cssWidth = width
	if !start.IsZero() {
		m.capture.add(m.queued.Sub(start))
	}
}

// RecordSent excludes empty probes and failed writes. Only the socket writer calls it.
func (s *Stream) RecordSent(data []byte, now time.Time) {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return
	}
	m := &s.metrics
	m.mu.Lock()
	defer m.mu.Unlock()
	m.last.Width, m.last.Height = cfg.Width, cfg.Height
	m.last.Density = float64(cfg.Width) / float64(max(1, m.cssWidth))
	m.sent[m.last.FramesSent%uint64(len(m.sent))] = now
	m.last.FramesSent++
	m.send.add(now.Sub(m.queued))
}

func (s *Stream) stats(now time.Time) StreamStats {
	s.viewer.mu.Lock()
	fps := s.fpsLocked()
	s.viewer.mu.Unlock()
	m := &s.metrics
	m.mu.Lock()
	defer m.mu.Unlock()
	v := m.last
	v.MaxFPS = fps
	v.Backlogged = s.window.Backlogged(now)
	v.FramesDropped = m.dropped.Load()
	v.Screenshots = m.stills.Load()
	for _, at := range &m.sent {
		if at.After(now.Add(-5 * time.Second)) {
			v.FPS++
		}
	}
	v.FPS /= 5
	v.CaptureP95MS = m.capture.p95()
	v.SendP95MS = m.send.p95()
	v.InputP95MS = m.input.p95()
	return v
}

func (h *StreamHub) stats(now time.Time) *StreamStats {
	var best *StreamStats
	n := 0
	for _, v := range h.Viewers() {
		if v.stream == nil || v.stream.window.Paused() {
			continue
		}
		n++
		a := v.stream.stats(now)
		if best == nil || a.FPS > best.FPS {
			best = &a
		}
	}
	if best != nil {
		best.Viewers = n
	}
	return best
}

func (s *Stream) logStats(ctx context.Context) {
	if s.metrics.start.IsZero() {
		return
	}
	v := s.stats(time.Now())
	slog.InfoContext(
		ctx,
		"browser.stream.closed",
		fieldTabID,
		s.tab.id,
		"duration_ms",
		time.Since(s.metrics.start).Milliseconds(),
		"frames_sent",
		v.FramesSent,
		"frames_dropped",
		v.FramesDropped,
		"stills",
		v.Screenshots,
		"capture_p95_ms",
		v.CaptureP95MS,
		"send_p95_ms",
		v.SendP95MS,
		"input_p95_ms",
		v.InputP95MS,
	)
}
