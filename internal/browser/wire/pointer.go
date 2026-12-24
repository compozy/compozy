package wire

import "math"

// PointerState identifies the frame and input state shared by both browser queues.
type PointerState struct {
	Buttons    int     `json:"buttons"`
	Modifiers  int     `json:"modifiers"`
	Revision   *uint64 `json:"revision,omitempty"`
	Generation uint64  `json:"generation"`
	DeltaX     float64 `json:"deltaX"`
	DeltaY     float64 `json:"deltaY"`
}

func (p PointerState) Matches(next PointerState) bool {
	return p.Buttons == next.Buttons && p.Modifiers == next.Modifiers && p.Generation == next.Generation &&
		(p.Revision == nil && next.Revision == nil ||
			p.Revision != nil && next.Revision != nil && *p.Revision == *next.Revision)
}

// AddWheel preserves direction on each axis. The caller keeps the latest point.
func (p *PointerState) AddWheel(next PointerState) bool {
	if !p.Matches(next) || !compatibleDelta(p.DeltaX, next.DeltaX) || !compatibleDelta(p.DeltaY, next.DeltaY) {
		return false
	}
	p.DeltaX += next.DeltaX
	p.DeltaY += next.DeltaY
	return true
}

func compatibleDelta(a, b float64) bool {
	return (a == 0 || b == 0 || (a < 0) == (b < 0)) && !math.IsInf(a+b, 0)
}
