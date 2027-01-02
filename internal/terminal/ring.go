package terminal

import (
	"bytes"
	"sync"
	"unicode/utf8"
)

const resetSequence = "\x1bc"

type Replay struct {
	Preamble  []byte
	Segments  []SequencedOutputSegment
	Seq       uint64
	Truncated bool
}

type SequencedOutputSegment struct {
	Seq     uint64
	End     uint64
	Segment OutputSegment
}

func (r Replay) Bytes() []byte {
	content := append([]byte(nil), r.Preamble...)
	for _, segment := range r.Segments {
		content = append(content, RenderOutputSegment(segment.Segment)...)
	}
	return content
}

type Ring struct {
	mu           sync.RWMutex
	segments     []retainedOutputSegment
	bytes        int
	capacity     int
	base, oldest uint64
	next         uint64
	preamble     []byte
	modes        *modePreambleTracker
	modeHistory  []screenModes
}

type retainedOutputSegment struct {
	seq, end   uint64
	kind       OutputSegmentKind
	data       []byte
	head       int
	characters int
	// Absolute cursors survive head moves and compaction of the backing slice.
	oscScanned, dcsScanned uint64
}

func (s retainedOutputSegment) retained() []byte {
	return s.data[s.head:]
}

func (s *retainedOutputSegment) appendBytes(input []byte) {
	if len(input) > cap(s.data)-len(s.data) {
		live := s.retained()
		// Amortize compaction over discarded bytes, even when writes are tiny.
		if s.head >= len(live)/8 && len(input) <= cap(s.data)-len(live) {
			s.data = s.data[:copy(s.data, live)]
		} else {
			s.data = live
		}
		s.head = 0
	}
	s.data = append(s.data, input...)
}

func (s retainedOutputSegment) output() OutputSegment {
	if s.kind == OutputSegmentBytes {
		return OutputSegment{Kind: s.kind, Text: string(s.retained())}
	}
	return RedactedInputMarker(s.characters)
}

func (s retainedOutputSegment) cost() int {
	if s.kind == OutputSegmentBytes {
		return len(s.retained())
	}
	return len(RenderOutputSegment(s.output()))
}

func NewRing(capacity int) *Ring {
	return newRingAt(capacity, 0)
}

// The screen actor can read the first snapshot as soon as it starts.
func newRingAt(capacity int, base uint64) *Ring {
	if capacity < 1 {
		capacity = 1
	}
	return &Ring{
		base: base, oldest: base, next: base,
		capacity: capacity, segments: make([]retainedOutputSegment, 0, 8), modes: newModePreambleTracker(),
	}
}

func (r *Ring) Append(input []byte) (start uint64, end uint64) {
	if len(input) == 0 {
		r.mu.RLock()
		defer r.mu.RUnlock()
		return r.next, r.next
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	start = r.next
	r.next += uint64(len(input))
	r.appendSegmentLocked(retainedOutputSegment{
		seq: start, end: r.next, kind: OutputSegmentBytes, data: input,
	})
	r.trim()
	return start, r.next
}

func (r *Ring) AppendRedactedInput(characters int) (start uint64, end uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	start = r.next
	r.next++
	r.appendSegmentLocked(retainedOutputSegment{
		seq: start, end: r.next, kind: OutputSegmentRedactedInput, characters: max(characters, 0),
	})
	r.trim()
	return start, r.next
}

func (r *Ring) appendSegmentLocked(segment retainedOutputSegment) {
	cost := segment.cost()
	if segment.kind == OutputSegmentBytes && len(r.segments) > 0 {
		last := &r.segments[len(r.segments)-1]
		if last.kind == OutputSegmentBytes && last.end == segment.seq {
			last.end = segment.end
			last.appendBytes(segment.data)
			r.bytes += cost
			return
		}
	}
	segment.data = bytes.Clone(segment.data)
	r.segments = append(r.segments, segment)
	r.bytes += cost
}

func (r *Ring) SetModePreamble(preamble []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.modes.carry) == 0 && bytes.IndexByte(preamble, 0x1b) == -1 {
		return
	}
	r.preamble = append(r.preamble[:0], r.modes.Observe(preamble)...)
	r.rememberScreenModes(preamble)
}

func (r *Ring) ReplayFrom(seq uint64) Replay {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var preamble []byte
	truncated := seq < r.oldest
	if truncated {
		preamble = r.replayPreambleLocked()
	}
	seq = min(seq, r.next)
	segments := make([]SequencedOutputSegment, 0, len(r.segments))
	for _, segment := range r.segments {
		if segment.end <= seq {
			continue
		}
		if segment.kind == OutputSegmentBytes && seq > segment.seq {
			offset := min(seq-segment.seq, uint64(len(segment.retained())))
			// #nosec G115 -- offset is bounded by the segment data length.
			segment.head += int(offset)
			segment.seq = seq
		}
		segments = append(segments, SequencedOutputSegment{
			Seq: segment.seq, End: segment.end, Segment: segment.output(),
		})
	}
	return Replay{Preamble: preamble, Segments: segments, Seq: r.next, Truncated: truncated}
}

// Copy the final line and its cursor together. Marker sequences need the normal replay path.
func (r *Ring) lastLineSnapshot() (line string, seq uint64, ok bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if len(r.segments) != 1 || r.segments[0].kind != OutputSegmentBytes {
		return "", 0, false
	}
	data := r.segments[0].retained()
	start := bytes.LastIndexByte(data, '\n') + 1
	return string(data[start:]), r.next, true
}

func (r *Ring) Snapshot() ([]byte, uint64) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	content := make([]byte, 0, r.bytes)
	for _, segment := range r.segments {
		if segment.kind == OutputSegmentBytes {
			content = append(content, segment.retained()...)
		} else {
			content = append(content, RenderOutputSegment(segment.output())...)
		}
	}
	return content, r.next
}

// SnapshotSegments captures content, its cursor and truncation under the same read lock.
func (r *Ring) SnapshotSegments() (segments []OutputSegment, seq uint64, truncated bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	segments = make([]OutputSegment, 0, len(r.segments))
	for _, segment := range r.segments {
		segments = append(segments, segment.output())
	}
	return segments, r.next, r.oldest > r.base
}

func (r *Ring) Bounds() (oldest uint64, next uint64) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.oldest, r.next
}

func (r *Ring) trim() {
	for r.bytes > r.capacity && len(r.segments) > 0 {
		excess := r.bytes - r.capacity
		first := &r.segments[0]
		cost := first.cost()
		if cost <= excess || first.kind != OutputSegmentBytes {
			r.bytes -= cost
			r.oldest = first.end
			*first = retainedOutputSegment{}
			r.segments = r.segments[1:]
			continue
		}
		data := first.retained()
		cut := first.safeTrimIndex(excess)
		first.head += cut
		if len(data)-r.capacity > r.capacity {
			first.data = bytes.Clone(first.retained())
			first.head = 0
		}
		// #nosec G115 -- cut is bounded by the segment text length.
		first.seq += uint64(cut)
		r.oldest = first.seq
		r.bytes -= cut
	}
}

func (s *retainedOutputSegment) safeTrimIndex(minimum int) int {
	data := s.retained()
	if minimum >= len(data) {
		return len(data)
	}
	cut := trimBoundary(data, minimum, s)
	window := data[cut:min(cut+256, len(data))]
	for start := 0; start < len(window); {
		newline := bytes.IndexByte(window[start:], '\n')
		if newline < 0 {
			break
		}
		// A terminator can lie beyond the line search window. Only the full
		// segment can establish that a raw C1 introducer is orphaned.
		next := trimBoundary(window[start:], newline, nil)
		if next == newline {
			return cut + start + newline + 1
		}
		start += next
	}
	return cut
}

// Skip a whole rune or control when the requested cut would expose only its suffix.
func trimBoundary(data []byte, minimum int, segment *retainedOutputSegment) int {
	prefix := data[:minimum]
	if utf8.RuneStart(data[minimum]) && bytes.IndexByte(prefix, 0x1b) < 0 &&
		bytes.IndexByte(prefix, 0x9d) < 0 && bytes.IndexByte(prefix, 0x90) < 0 && bytes.IndexByte(prefix, 0x9b) < 0 {
		return minimum
	}
	offset := 0
	for offset < minimum {
		// At a unit boundary only ESC can start a multibyte unit in ASCII.
		if b := data[offset]; b < utf8.RuneSelf && b != 0x1b {
			offset++
			continue
		}
		offset += replayUnitSize(data[offset:], segment)
	}
	return offset
}

func replayUnitSize(data []byte, segment *retainedOutputSegment) int {
	value, width := utf8.DecodeRune(data)
	if value == utf8.RuneError && width == 1 {
		value = rune(data[0])
	}
	if value == 0x1b && len(data) > 1 && data[1] < utf8.RuneSelf {
		width++
		switch data[1] {
		case ']':
			value = 0x9d
		case 'P':
			value = 0x90
		case '[':
			value = 0x9b
		default:
			return width
		}
	}
	switch value {
	case 0x9d, 0x90:
		kind := byte('o')
		if value == 0x90 {
			kind = 'd'
		}
		if width == 1 && segment != nil {
			return segment.rawControlSize(data, kind)
		}
		end, terminator := controlEnd(data[width:], kind)
		if end < 0 {
			return len(data)
		}
		return width + end + terminator
	case 0x9b:
		for width < len(data) {
			b := data[width]
			width++
			if b >= 0x40 && b <= 0x7e {
				break
			}
		}
	}
	return width
}

// A lone raw C1 byte can be a stray UTF-8 continuation. Keep the following
// text when no terminator exists, scanning each suffix only once per kind.
func (s *retainedOutputSegment) rawControlSize(data []byte, kind byte) int {
	scanned := &s.oscScanned
	if kind == 'd' {
		scanned = &s.dcsScanned
	}
	if *scanned == s.end {
		return 1
	}
	start := 1
	if pending := s.end - *scanned; pending < uint64(len(data)) {
		// #nosec G115 -- pending is smaller than the current suffix.
		start = len(data) - int(pending)
	}
	// A later append can complete ESC \ or a rune containing a 0x9c byte.
	_, partial := splitCompleteUTF8(data[max(start, len(data)-utf8.UTFMax+1):])
	if end, size := controlEnd(data[start:len(data)-len(partial)], kind); end >= 0 {
		return start + end + size
	}
	*scanned = s.end - uint64(len(partial))
	if data[len(data)-1] == 0x1b {
		*scanned = s.end - 1
	}
	return 1
}
