package mobilebridge

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

const (
	minStreamBackoff = 250 * time.Millisecond
	maxStreamBackoff = 10 * time.Second
)

// StreamSink receives stream callbacks on one goroutine, in order.
// OnEvent receives every event that the computer sends, unchanged: a transcript snapshot can repeat or
// lower the event ID. id is empty for an event that does not move the resume position.
// OnError with a transient code means the stream is reconnecting. OnClose is always the last call.
type StreamSink interface {
	OnEvent(id string, event string, data []byte)
	OnError(code string, message string)
	OnClose()
}

// Stream is one SSE stream from a computer. It reconnects after tunnel loss with the ID of the last
// delivered event in Last-Event-ID. The computer sends only later events, or a snapshot that replaces
// the state when it cannot continue, so the sink sees no gap and no repeated event.
type Stream struct {
	client     *Client
	computerID string
	target     string
	sink       StreamSink
	cancel     context.CancelFunc
	reason     atomic.Pointer[Error]

	mu     sync.Mutex
	lastID string
}

// Stream opens an SSE stream at path (GET, starts with /api/). lastEventID resumes after that event;
// empty starts at the live edge. Events arrive through sink until Close, Forget, or a terminal error.
// A stream that starts while the client is suspended opens on Resume.
func (c *Client) Stream(computerID, path, lastEventID string, sink StreamSink) (*Stream, error) {
	if sink == nil {
		return nil, failure(CodeInvalidRequest, "The stream sink is missing.")
	}
	target, err := requestTarget(path)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if c.computers[computerID] == nil {
		c.mu.Unlock()
		return nil, errNotConnected()
	}
	ctx, cancel := context.WithCancel(c.life)
	s := &Stream{client: c, computerID: computerID, target: target, sink: sink, cancel: cancel, lastID: lastEventID}
	c.streams[s] = struct{}{}
	c.mu.Unlock()
	go s.run(ctx)
	return s, nil
}

// Close ends the stream. The sink receives OnClose after its current callback returns.
func (s *Stream) Close() { s.cancel() }

// LastEventID returns the ID of the last delivered event.
func (s *Stream) LastEventID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastID
}

func (s *Stream) run(ctx context.Context) {
	defer func() {
		s.client.mu.Lock()
		delete(s.client.streams, s)
		s.client.mu.Unlock()
		s.cancel()
		s.sink.OnClose()
	}()
	backoff := minStreamBackoff
	for {
		if err := s.client.waitResumed(ctx); err != nil {
			s.reportStop()
			return
		}
		position, started := s.LastEventID(), time.Now()
		failed := s.attempt(ctx)
		if ctx.Err() != nil {
			s.reportStop()
			return
		}
		suspended, changed := s.client.phase()
		if suspended || failed.Code == CodeSuspended {
			backoff = minStreamBackoff
			continue
		}
		s.sink.OnError(failed.Code, failed.Message)
		if !transient(failed.Code) {
			return
		}
		// A computer that accepts the stream and ends it at once, such as for a stopped session,
		// must not cause a fast reconnect loop.
		if s.LastEventID() != position || time.Since(started) >= maxStreamBackoff {
			backoff = minStreamBackoff
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			s.reportStop()
			return
		case <-changed:
			// Suspend started during the wait. Resume reconnects without the rest of the backoff.
			timer.Stop()
			backoff = minStreamBackoff
		case <-timer.C:
			backoff = min(backoff*2, maxStreamBackoff)
		}
	}
}

func (s *Stream) reportStop() {
	if reason := s.reason.Load(); reason != nil {
		s.sink.OnError(reason.Code, reason.Message)
	}
}

// attempt opens the stream once, reads it until it ends, and returns why it ended.
func (s *Stream) attempt(ctx context.Context) *Error {
	staleCredential := ""
	for retry := 0; ; retry++ {
		call, err := s.client.attach(s.computerID)
		if err != nil {
			return classify(err)
		}
		current, err := s.client.ensure(call, staleCredential)
		if err != nil {
			return classify(err)
		}
		expired, failed := s.follow(ctx, current)
		if stopped := s.client.interrupted(current.scope); stopped != nil {
			return stopped
		}
		if retry == 0 && expired {
			staleCredential = current.credential
			continue
		}
		return failed
	}
}

// follow sends the stream request and reads events until the response ends. It reports whether the
// computer refused the credential as expired.
func (s *Stream) follow(ctx context.Context, current lease) (bool, *Error) {
	// Suspend ends the scope, but the tunnel can stay open for a write.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	release := context.AfterFunc(current.ctx, cancel)
	defer release()
	response, failed := s.open(ctx, current)
	if failed != nil {
		return false, failed
	}
	defer closeBody(response.Body)
	if response.StatusCode == http.StatusOK {
		return false, s.read(ctx, response.Body)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxFailureBody))
	if err != nil {
		return false, transportFailure(current.tunnel, err)
	}
	return expiredCredential(response.StatusCode, body), statusFailure(response.StatusCode, body)
}

func (s *Stream) open(ctx context.Context, current lease) (*http.Response, *Error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.target, http.NoBody)
	if err != nil {
		return nil, failure(CodeInvalidRequest, err.Error())
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Cache-Control", "no-cache")
	if last := s.LastEventID(); last != "" {
		req.Header.Set("Last-Event-ID", last)
	}
	response, err := current.tunnel.Do(ctx, req, current.credential, current.signer)
	if err != nil {
		return nil, transportFailure(current.tunnel, err)
	}
	return response, nil
}

func (s *Stream) read(ctx context.Context, body io.Reader) *Error {
	parser := newEventParser(body)
	for {
		event, err := parser.next()
		switch {
		case ctx.Err() != nil:
			// The parser can hold events that arrived before Close or Forget. Do not deliver them.
			return failure(CodeStreamClosed, "The stream was closed.")
		case errors.Is(err, errEventTooLarge):
			return failure(CodeResponseTooLarge, "The computer sent an event that is too large.")
		case err != nil:
			return failure(CodeStreamEnded, "The stream ended. Reconnecting.")
		}
		s.sink.OnEvent(event.id, event.name, event.data)
		if event.id != "" {
			s.mu.Lock()
			s.lastID = event.id
			s.mu.Unlock()
		}
	}
}

func statusFailure(status int, body []byte) *Error {
	var payload struct {
		Code    string `json:"code"`
		Message string `json:"error"`
	}
	if json.Unmarshal(body, &payload) == nil && errorCodePattern.MatchString(payload.Code) {
		if status >= http.StatusInternalServerError && !transient(payload.Code) {
			return failure(CodeRequestFailed, payload.Message)
		}
		return failure(payload.Code, payload.Message)
	}
	if status >= http.StatusInternalServerError || status == http.StatusTooManyRequests {
		return failure(CodeRequestFailed, "The computer answered "+strconv.Itoa(status)+".")
	}
	return failure("http_"+strconv.Itoa(status), "The computer refused the stream.")
}

func closeBody(body io.Closer) {
	if err := body.Close(); err != nil {
		slog.Debug("mobilebridge: could not close a response body", "error", err)
	}
}
