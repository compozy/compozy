package browser

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
)

const logCapacity = 200

type logRing struct {
	entries    [logCapacity]LogEntry
	next, size int
	dropped    uint64
}

func (r *logRing) append(e LogEntry) {
	if r.size == logCapacity {
		r.dropped = r.entries[r.next].Seq + 1
	} else {
		r.size++
	}
	r.entries[r.next] = e
	r.next = (r.next + 1) % logCapacity
}

func (r *logRing) collect(out []LogEntry, after uint64) []LogEntry {
	for i := range r.size {
		e := r.entries[(r.next+logCapacity-r.size+i)%logCapacity]
		if e.Seq > after {
			out = append(out, e)
		}
	}
	return out
}

type LogBuffers struct {
	mu                 sync.Mutex
	seq, documentStart uint64
	console, network   logRing
	consoleTimes       [logCapacity]float64
	tabID              string
	values             *RedactedValues
}

func NewLogBuffers(tabID string, values *RedactedValues) *LogBuffers {
	return &LogBuffers{tabID: tabID, values: values}
}

func capChars(s string, n int) string {
	for i := range s {
		if n == 0 {
			return strings.Clone(s[:i])
		}
		n--
	}
	return s
}

func (l *LogBuffers) scrub(e LogEntry) LogEntry {
	e.Stack = limitBytes(l.values.Scrub(e.Stack), 2048)
	e.Text = capChars(l.values.Scrub(e.Text), 2000)
	e.Method = l.values.Scrub(e.Method)
	e.Level = l.values.Scrub(e.Level)
	e.URL = l.values.Scrub(e.URL)
	e.ErrorText = capChars(l.values.Scrub(e.ErrorText), 2000)
	return e
}

func (l *LogBuffers) Append(e LogEntry) error {
	_, err := l.appendEntry(e, 0)
	return err
}

func (l *LogBuffers) newDocument() {
	l.mu.Lock()
	l.documentStart = l.seq
	l.mu.Unlock()
}

// Chromium replays stored events when DevTools returns the debugger. Keep the
// original CDP time with each ring slot, independent of the time of receipt.
func (l *LogBuffers) duplicate(e LogEntry, stamp float64) bool {
	ring := &l.console
	for i := range ring.size {
		index := (ring.next + logCapacity - i - 1) % logCapacity
		prev := &ring.entries[index]
		if prev.Seq <= l.documentStart {
			break
		}
		if prev.Level != e.Level || prev.Source != e.Source || prev.Text != e.Text || prev.URL != e.URL ||
			prev.Line != e.Line || prev.Column != e.Column || prev.Stack != e.Stack {
			continue
		}
		previous := l.consoleTimes[index]
		if stamp != 0 && previous != 0 {
			// CDP timestamps use milliseconds. Only errors have a one-second window.
			if stamp == previous || e.Level == eventError && math.Abs(stamp-previous) < 1000 {
				return true
			}
		} else if e.Level == eventError && e.Timestamp.Sub(prev.Timestamp).Abs() < time.Second {
			return true
		}
	}
	return false
}

func (l *LogBuffers) appendEntry(e LogEntry, stamp float64) (bool, error) {
	if e.Kind != logConsole && e.Kind != logNetwork {
		return false, failure(ErrorCodeInvalidRequest, "Select console or network.")
	}
	if e.Timestamp.IsZero() {
		e.Timestamp = time.Now().UTC()
	}
	e = l.scrub(e)
	l.mu.Lock()
	defer l.mu.Unlock()
	if e.Kind == logConsole {
		if e.Source == "" {
			e.Source = logConsole
		}
		if (stamp != 0 || e.Level == eventError) && l.duplicate(e, stamp) {
			return false, nil
		}
	}
	l.seq++
	e.Seq = l.seq
	if e.Kind == logConsole {
		l.consoleTimes[l.console.next] = stamp
		l.console.append(e)
	} else {
		l.network.append(e)
	}
	return true, nil
}

func consoleLevel(level string) string {
	if level == "warn" {
		return "warning"
	}
	return level
}

func (l *LogBuffers) Read(req LogsRequest) (LogsResult, error) {
	return l.page(req)
}

func (l *LogBuffers) page(req LogsRequest) (LogsResult, error) {
	if req.Kind != "" && req.Kind != logConsole && req.Kind != logNetwork && req.Kind != "all" || req.Limit < 0 ||
		req.Limit > logCapacity {
		return LogsResult{}, failure(ErrorCodeInvalidRequest, "Select a valid log type and a limit of at most 200.")
	}
	if req.Limit == 0 {
		req.Limit = 50
	}
	out := LogsResult{TabID: l.tabID, Entries: []LogEntry{}, NextAfterSeq: req.AfterSeq}
	var entries []LogEntry
	l.mu.Lock()
	if req.Kind != logNetwork {
		entries = l.console.collect(entries, req.AfterSeq)
		out.DroppedBeforeSeq = l.console.dropped
	}
	if req.Kind != logConsole {
		entries = l.network.collect(entries, req.AfterSeq)
		out.DroppedBeforeSeq = max(out.DroppedBeforeSeq, l.network.dropped)
	}
	high := l.seq
	l.mu.Unlock()
	slices.SortFunc(entries, func(a, b LogEntry) int { return cmp.Compare(a.Seq, b.Seq) })
	for _, e := range entries {
		if req.Level != "" && consoleLevel(e.Level) != consoleLevel(req.Level) || req.FailedOnly && !e.Failed {
			continue
		}
		if len(out.Entries) == req.Limit {
			out.NextAfterSeq = out.Entries[len(out.Entries)-1].Seq
			out.HasMore = true
			return out, nil
		}
		out.Entries = append(out.Entries, l.scrub(e))
	}
	out.NextAfterSeq = max(high, req.AfterSeq)
	return out, nil
}
