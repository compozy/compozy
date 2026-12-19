package browser

import (
	"cmp"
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
	mu               sync.Mutex
	seq              uint64
	console, network logRing
	tabID            string
	values           *RedactedValues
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
	e.Text = capChars(l.values.Scrub(e.Text), 2000)
	e.Method = l.values.Scrub(e.Method)
	e.Level = l.values.Scrub(e.Level)
	e.URL = l.values.Scrub(e.URL)
	e.ErrorText = capChars(l.values.Scrub(e.ErrorText), 2000)
	return e
}

func (l *LogBuffers) Append(e LogEntry) error {
	if e.Kind != logConsole && e.Kind != logNetwork {
		return failure(ErrorCodeInvalidRequest, "Select console or network.")
	}
	if e.Timestamp.IsZero() {
		e.Timestamp = time.Now().UTC()
	}
	e = l.scrub(e)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.seq++
	e.Seq = l.seq
	if e.Kind == logConsole {
		l.console.append(e)
	} else {
		l.network.append(e)
	}
	return nil
}

func consoleLevel(level string) string {
	if level == "warn" {
		return "warning"
	}
	return level
}

type logPage struct {
	LogsResult
	HasMore bool `json:"has_more"`
}

func (l *LogBuffers) Read(req LogsRequest) (LogsResult, error) {
	page, err := l.page(req)
	return page.LogsResult, err
}

func (l *LogBuffers) page(req LogsRequest) (logPage, error) {
	if req.Kind != "" && req.Kind != logConsole && req.Kind != logNetwork && req.Kind != "all" || req.Limit < 0 ||
		req.Limit > logCapacity {
		return logPage{}, failure(ErrorCodeInvalidRequest, "Select a valid log type and a limit of at most 200.")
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
			return logPage{LogsResult: out, HasMore: true}, nil
		}
		out.Entries = append(out.Entries, l.scrub(e))
	}
	out.NextAfterSeq = max(high, req.AfterSeq)
	return logPage{LogsResult: out}, nil
}
