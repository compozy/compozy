package profiling

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"runtime/trace"
	"sync"
)

// Go 1.27 emits the 1.26 trace format. Reject unknown formats before publication.
// These are the structural events in internal/trace/tracev2.
const (
	traceKind     = "trace"
	traceHeader   = "go 1.26 trace\x00\x00\x00"
	eventBatch    = 1
	stacksBatch   = 2
	stringsBatch  = 4
	stringEntry   = 5
	generationEnd = 52
	maxTraceBytes = 64 << 20
)

var errTrace = errors.New("profiling: cannot save execution trace")
var errLimit = errors.New("profiling: capture exceeds the size limit")

// Both trace consumers receive a header, then one complete batch per write.
// The flight recorder shares the input bytes. Edit only the private copy.
type traceBuffer struct {
	mu      sync.Mutex
	data    bytes.Buffer
	err     error
	symbols map[uint64]bool
	strings map[uint64][2]int
}

func (b *traceBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.err != nil {
		return 0, b.err
	}
	offset := b.data.Len()
	if len(p) > maxTraceBytes-offset {
		b.err = errLimit
		return 0, b.err
	}
	if offset == 0 {
		if string(p) != traceHeader {
			b.err = errTrace
			return 0, b.err
		}
		b.symbols = make(map[uint64]bool)
		b.strings = make(map[uint64][2]int)
	} else if !b.batch(p, offset) {
		b.err = errTrace
		return 0, b.err
	}
	return b.data.Write(p)
}

func (b *traceBuffer) batch(p []byte, offset int) bool {
	if len(p) == 1 && p[0] == generationEnd {
		b.scrub()
		return true
	}
	if len(p) < 2 || p[0] != eventBatch {
		return false
	}
	r := bytes.NewReader(p[1:])
	for range 3 { // generation, thread and clock
		if _, err := binary.ReadUvarint(r); err != nil {
			return false
		}
	}
	n, err := binary.ReadUvarint(r)
	if err != nil || n != uint64(r.Len()) {
		return false
	}
	if n == 0 {
		return true
	}
	kind, err := r.ReadByte()
	if err != nil {
		return false
	}
	if kind != stringsBatch && kind != stacksBatch {
		return true
	}
	for r.Len() > 0 {
		typ, err := r.ReadByte()
		if err != nil || typ != kind+1 {
			return false
		}
		id, err := binary.ReadUvarint(r)
		if err != nil {
			return false
		}
		size, err := binary.ReadUvarint(r)
		if err != nil || size > uint64(r.Len()) {
			return false
		}
		if typ == stringEntry {
			start := offset + len(p) - r.Len()
			b.strings[id] = [2]int{start, start + int(size)}
			if _, err := r.Seek(int64(size), io.SeekCurrent); err != nil {
				return false
			}
			continue
		}
		for range size {
			// Each frame contains PC, function, source file and line.
			for field := range 4 {
				value, err := binary.ReadUvarint(r)
				if err != nil {
					return false
				}
				if field == 1 {
					b.symbols[value] = true
				}
			}
		}
	}
	return true
}

// Keep only function names from stack records. Replace file names and annotation
// text without changing dictionary IDs, lengths or batch offsets.
func (b *traceBuffer) scrub() {
	for id, span := range b.strings {
		if !b.symbols[id] {
			for i := span[0]; i < span[1]; i++ {
				b.data.Bytes()[i] = '_'
			}
		}
	}
	clear(b.strings)
	clear(b.symbols)
}

func (b *traceBuffer) save(dst io.Writer) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.err != nil {
		return b.err
	}
	if b.data.Len() <= len(traceHeader) {
		return errTrace
	}
	b.scrub()
	_, err := b.data.WriteTo(dst)
	return err
}

func captureTrace(ctx context.Context, dst io.Writer, seconds int) error {
	var buf traceBuffer
	if err := trace.Start(&buf); err != nil {
		return ErrBusy
	}
	err := wait(ctx, seconds)
	trace.Stop()
	if err != nil {
		return err
	}
	return buf.save(dst)
}

// Snapshot copies the pre-trigger window without interrupting the recorder.
func Snapshot(fr *trace.FlightRecorder, dst io.Writer) error {
	var buf traceBuffer
	if _, err := fr.WriteTo(&buf); err != nil {
		return err
	}
	return buf.save(dst)
}
