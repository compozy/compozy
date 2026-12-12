package acp

import (
	"context"
	"errors"
	"io"

	"github.com/compozy/compozy/internal/store"
)

func (a *activePromptState) failIngest(cause error) {
	if errors.Is(cause, ErrIngestClosed) {
		return
	}
	a.ingest.Close(cause)
	if a.cancel != nil {
		a.cancel()
	}
}

func (p *AgentProcess) forwardIngestEvents(ctx context.Context, active *activePromptState) {
	// Close the stream first and only then signal completion, so a waiter on
	// forwardDone can rely on the returned channel already being closed and all
	// buffered events still readable (#2220 review).
	defer func() {
		close(active.events)
		if active.forwardDone != nil {
			close(active.forwardDone)
		}
	}()
	// Process death must not discard events already accepted for durable append.
	// The session manager owns this consumer until the closed gate is drained.
	for {
		event, err := active.ingest.Next(ctx)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return
			}
			event = AgentEvent{
				Type: EventTypeError, SessionID: p.SessionID, TurnID: active.turnID,
				Timestamp: timeNowUTC(), Error: err.Error(),
				Failure: &store.SessionFailure{Kind: store.FailureTransport, Summary: err.Error()},
			}
		}
		// A non-blocking try preserves the drain path while the channel has
		// room. Once the buffer is full, a consumer that has permanently gone
		// (finish/teardown closes abandoned) must release this goroutine instead
		// of blocking forever. Terminal endPrompt closes detached, not
		// abandoned: the pump is still draining then, so detached must not drop
		// the trailing Done (#2220).
		select {
		case active.events <- event:
			if err != nil {
				return
			}
			continue
		default:
		}
		select {
		case active.events <- event:
		case <-active.abandoned:
			return
		}
		if err != nil {
			return
		}
	}
}

// IngestStats exposes the active transport backlog to session supervision.
func (p *AgentProcess) IngestStats() IngestStats {
	if p == nil {
		return IngestStats{}
	}
	active := p.currentPrompt()
	if active == nil || active.ingest == nil {
		return IngestStats{}
	}
	return active.ingest.Stats()
}
