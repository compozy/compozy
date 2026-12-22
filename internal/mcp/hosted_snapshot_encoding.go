package mcp

import (
	"encoding/json"
	"sync"
	"weak"

	"github.com/compozy/compozy/internal/tools"
)

const hostedSnapshotEncodingLimit = 64

// hostedSnapshotKey names one immutable snapshot. A weak pointer never matches a later allocation.
type hostedSnapshotKey struct {
	first  weak.Pointer[tools.ToolView]
	count  int
	digest string
}

type hostedSnapshotEncoding struct {
	once sync.Once
	body []byte
	err  error
}

// hostedSnapshotEncodings shares the JSON of one snapshot between sessions that read it together.
// Entries are weak: the garbage collector frees the JSON after the last response is written.
type hostedSnapshotEncodings struct {
	mu      sync.Mutex
	entries map[hostedSnapshotKey]weak.Pointer[hostedSnapshotEncoding]
}

// EncodeSnapshot returns the JSON of a StreamSnapshotReadOnly response. Callers must not mutate it.
func (s *HostedService) EncodeSnapshot(response HostedProjectionResponse) ([]byte, error) {
	if len(response.Tools) == 0 || response.Digest == "" {
		return json.Marshal(response)
	}
	encoding := s.snapshotEncodings.entry(hostedSnapshotKey{
		first: weak.Make(&response.Tools[0]), count: len(response.Tools), digest: response.Digest,
	})
	encoding.once.Do(func() { encoding.body, encoding.err = json.Marshal(response) })
	return encoding.body, encoding.err
}

func (e *hostedSnapshotEncodings) entry(key hostedSnapshotKey) *hostedSnapshotEncoding {
	e.mu.Lock()
	defer e.mu.Unlock()
	if encoding := e.entries[key].Value(); encoding != nil {
		return encoding
	}
	if e.entries == nil || len(e.entries) >= hostedSnapshotEncodingLimit {
		e.entries = make(map[hostedSnapshotKey]weak.Pointer[hostedSnapshotEncoding])
	}
	encoding := new(hostedSnapshotEncoding)
	e.entries[key] = weak.Make(encoding)
	return encoding
}
