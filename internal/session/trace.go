package session

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/transcript"
)

// SessionTrace returns one page of the turns and tool calls of a session, without their input and
// output. The caller must admit the session first.
func (m *Manager) SessionTrace(ctx context.Context, query transcript.TraceQuery) (transcript.TracePage, error) {
	if err := query.Validate(); err != nil {
		return transcript.TracePage{}, err
	}
	started := time.Now()
	query.SessionID = strings.TrimSpace(query.SessionID)
	epoch, err := m.storedTranscriptEpoch(ctx, query.SessionID)
	if err != nil {
		return transcript.TracePage{}, err
	}
	request := transcript.TraceRequest{
		Query: query, Epoch: epoch,
		ActiveTurn: func() string {
			active, ok := m.Get(query.SessionID)
			if !ok {
				return ""
			}
			return active.CurrentTurnID()
		},
	}
	var page transcript.TracePage
	err = m.withTranscriptReader(ctx, query.SessionID, func(reader transcript.Reader) error {
		trace, ok := reader.(transcript.TraceReader)
		if !ok {
			return fmt.Errorf("%w: trace reads", errTranscriptProjectionUnavailable)
		}
		var readErr error
		page, readErr = trace.SessionTrace(ctx, request)
		return readErr
	})
	if err != nil {
		return transcript.TracePage{}, err
	}
	m.logSessionTrace(ctx, &page, time.Since(started))
	return page, nil
}

func (m *Manager) logSessionTrace(ctx context.Context, page *transcript.TracePage, elapsed time.Duration) {
	if m.logger == nil || !m.logger.Enabled(ctx, slog.LevelDebug) {
		return
	}
	calls := 0
	for index := range page.Turns {
		calls += len(page.Turns[index].Calls)
	}
	body, err := json.Marshal(page)
	if err != nil {
		m.logger.DebugContext(ctx, "session.trace.read", "session_id", page.SessionID, "error", err)
		return
	}
	m.logger.DebugContext(ctx, "session.trace.read", "session_id", page.SessionID,
		"calls", calls, "bytes", len(body), "duration_ms", elapsed.Milliseconds())
}
