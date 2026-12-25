package daemon

import (
	"bytes"
	"sync"
)

// loopGateCommandOutputLimit is the part of one stream that a gate result keeps. The end of the output
// holds the result of a test or a build, so the start is discarded.
const loopGateCommandOutputLimit = 1 << 20

// loopGateCommandOutput keeps the last complete lines of one stream. It is safe for concurrent use,
// because a descendant can still write after the runner stopped its wait.
type loopGateCommandOutput struct {
	mu     sync.Mutex
	limit  int
	needle []byte
	data   []byte
	// truncated reports that data does not hold the start of the stream.
	truncated bool
	// partial reports that the cut fell inside a line.
	partial   bool
	contained bool
}

// newLoopGateCommandOutput looks for needle in the complete stream, so the discarded part of a long
// output still counts for a stdout_contains check.
func newLoopGateCommandOutput(limit int, needle string) *loopGateCommandOutput {
	return &loopGateCommandOutput{limit: limit, needle: []byte(needle)}
}

func (o *loopGateCommandOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	written := len(p)
	for len(p) > 0 {
		// The buffer grows to twice the limit, so a cut moves each kept byte only one time.
		part := p[:min(len(p), 2*o.limit-len(o.data))]
		p = p[len(part):]
		searchFrom := max(0, len(o.data)-len(o.needle)+1)
		o.data = append(o.data, part...)
		if !o.contained && len(o.needle) > 0 {
			o.contained = bytes.Contains(o.data[searchFrom:], o.needle)
		}
		if len(o.data) == 2*o.limit {
			o.partial = o.data[o.limit-1] != '\n'
			o.data = append(o.data[:0], o.data[o.limit:]...)
			o.truncated = true
		}
	}
	return written, nil
}

// snapshot returns the kept output and reports a cut and a match of needle. A line that the cut
// divided is dropped, because the redaction cannot recognize a part of a credential.
func (o *loopGateCommandOutput) snapshot() (string, bool, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	kept, truncated, partial := o.data, o.truncated, o.partial
	if overflow := len(kept) - o.limit; overflow > 0 {
		truncated, partial = true, kept[overflow-1] != '\n'
		kept = kept[overflow:]
	}
	if partial {
		_, kept, _ = bytes.Cut(kept, []byte{'\n'})
	}
	return string(kept), truncated, o.contained
}
