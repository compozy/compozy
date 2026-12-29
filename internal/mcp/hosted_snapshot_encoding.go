package mcp

import (
	"encoding/json"
	"runtime"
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

// newHostedSnapshotKey names a response that has at least one tool.
func newHostedSnapshotKey(response HostedProjectionResponse) hostedSnapshotKey {
	return hostedSnapshotKey{
		first: weak.Make(&response.Tools[0]), count: len(response.Tools), digest: response.Digest,
	}
}

type hostedSnapshotEncoding struct {
	once sync.Once
	body []byte
	err  error
}

// hostedSnapshotEncodings shares the JSON of one snapshot between sessions that read it together.
// Entries are weak. Each EncodeSnapshot call holds its entry until its write returns. After the last
// write, an entry serves later calls only until the next garbage collection, which frees the JSON.
type hostedSnapshotEncodings struct {
	mu      sync.Mutex
	entries map[hostedSnapshotKey]weak.Pointer[hostedSnapshotEncoding]
}

// EncodeSnapshot passes the JSON of a projection response to write, and does not call write after an error.
// Other sessions can share the JSON, so write must not mutate it.
func (s *HostedService) EncodeSnapshot(response HostedProjectionResponse, write func(body []byte)) error {
	if len(response.Tools) == 0 || response.Digest == "" {
		body, err := json.Marshal(response)
		if err != nil {
			return err
		}
		write(body)
		return nil
	}
	encoding := s.snapshotEncodings.entry(newHostedSnapshotKey(response))
	encoding.once.Do(func() { encoding.body, encoding.err = json.Marshal(response) })
	if encoding.err != nil {
		return encoding.err
	}
	write(encoding.body)
	// The body alone does not keep the weak entry that other sessions look up.
	runtime.KeepAlive(encoding)
	return nil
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
