package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type cursorPoint struct{ x, y float64 }

// Keep only the latest position while the page is busy or the next lookup is not due.
func (s *Stream) queueCursor(point cursorPoint) {
	select {
	case <-s.cursorMoves:
	default:
	}
	select {
	case s.cursorMoves <- point:
	default:
	}
}

// A dialog can block Runtime.evaluate. The socket reader must remain free to answer it.
func (s *Stream) startCursor(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	s.cursorMoves = make(chan cursorPoint, 1)
	done := make(chan struct{})
	s.stopCursor = func() {
		cancel()
		<-done
	}
	go func() {
		defer close(done)
		timer := time.NewTimer(0)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
			select {
			case <-ctx.Done():
				return
			case point := <-s.cursorMoves:
				timer.Reset(100 * time.Millisecond)
				s.sendCursor(ctx, point)
			}
		}
	}()
}

func (s *Stream) sendCursor(ctx context.Context, point cursorPoint) {
	if ctx.Err() != nil || s.tab.vault.Tainted(s.tab.id) || s.window.Paused() {
		return
	}
	var css string
	// At an iframe boundary, elementFromPoint returns the frame element.
	const query = `(()=>{
  const element=document.elementFromPoint(%f,%f)
  return element ? getComputedStyle(element).cursor : "default"
})()`
	expr := fmt.Sprintf(query, point.x, point.y)
	work, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	if err := s.tab.read(work, expr, &css); err != nil || len(css) > 32 || strings.ContainsAny(css, "(,") {
		return
	}
	if work.Err() != nil || css == s.cursor || s.tab.vault.Tainted(s.tab.id) {
		return
	}
	data, err := json.Marshal(map[string]string{fieldType: "cursor", "css": css})
	if err == nil && s.window.Control(data) == nil {
		s.cursor = css
	}
}
