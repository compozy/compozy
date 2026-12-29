package acp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
)

const (
	// maxConnectionFrameBytes is the longest line that the ACP SDK reads. A longer line ends its
	// connection, and a session that loads its history would meet the same line again.
	maxConnectionFrameBytes = 10 << 20
	// maxHeldFrameBytes bounds the memory for a line above that limit. It is the limit of the
	// reference ACP SDK, so a correct adapter sends no longer line.
	maxHeldFrameBytes = 32 << 20
	// maxTrimmedUpdateBytes keeps a trimmed update below the limit of the queue of a turn. A larger
	// event ends the turn.
	maxTrimmedUpdateBytes = defaultIngestMaxBytes - 64<<10
	frameReadBytes        = 64 << 10

	// outboundFailureWait is how long a caller waits for the result of its own write.
	outboundFailureWait = 250 * time.Millisecond
	// maxPendingOutbound* bound the messages for an agent that does not read its input.
	maxPendingOutboundFrames = 256
	maxPendingOutboundBytes  = 64 << 20
)

var errAgentInputStalled = errors.New("acp: agent does not read its input")

var _ acpsdk.FrameReader = (*agentFrameReader)(nil)

// agentFrameReader gives the ACP connection one message at a time and keeps each message above the
// limit of the SDK away from it. The connection survives such a message.
type agentFrameReader struct {
	// ready closes when the connection has its logger. The SDK starts to read in its constructor.
	ready  <-chan struct{}
	source *bufio.Reader
	reply  io.Writer
	logger *slog.Logger
	frame  []byte
	err    error
}

func newAgentFrameReader(
	source io.Reader,
	reply io.Writer,
	ready <-chan struct{},
	logger *slog.Logger,
) *agentFrameReader {
	if logger == nil {
		logger = slog.Default()
	}
	return &agentFrameReader{
		ready:  ready,
		source: bufio.NewReaderSize(agentOutputSource{source}, frameReadBytes),
		reply:  reply,
		logger: logger,
	}
}

// ReadSlice reserves ErrBufferFull for its own fragments. Preserve a transport error with the same cause.
type agentOutputSource struct{ io.Reader }

func (r agentOutputSource) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if n < 0 || n > len(p) {
		return 0, bufio.ErrBadReadCount
	}
	if err == bufio.ErrBufferFull {
		return n, fmt.Errorf("acp: read agent output: %w", err)
	}
	return n, err
}

// ReadACPFrame lends the SDK one line until its next read. This avoids a second buffer and reassembly.
func (r *agentFrameReader) ReadACPFrame() ([]byte, error) {
	<-r.ready
	for {
		frame, err := r.next()
		if len(frame) != 0 || err != nil {
			return frame, err
		}
	}
}

func (r *agentFrameReader) Read(p []byte) (int, error) {
	if len(r.frame) == 0 && r.err == nil {
		r.frame, r.err = r.ReadACPFrame()
	}
	if len(r.frame) == 0 {
		r.frame = nil
		return 0, r.err
	}
	n := copy(p, r.frame)
	r.frame = r.frame[n:]
	if len(r.frame) == 0 {
		// A provider can stay quiet for hours after a large result.
		r.frame = nil
	}
	return n, nil
}

// next reads one line. The line stays valid until the next call.
func (r *agentFrameReader) next() ([]byte, error) {
	part, err := r.source.ReadSlice('\n')
	if err != bufio.ErrBufferFull {
		return part, err
	}
	line, size := bytes.Clone(part), len(part)
	for err == bufio.ErrBufferFull {
		part, err = r.source.ReadSlice('\n')
		size += len(part)
		if size <= maxHeldFrameBytes {
			if size > cap(line) {
				grown := make([]byte, len(line), min(maxHeldFrameBytes, 2*cap(line)))
				copy(grown, line)
				line = grown
			}
			line = append(line, part...)
		} else if len(line) > frameReadBytes {
			line = bytes.Clone(line[:frameReadBytes])
		}
	}
	if size <= defaultIngestMaxBytes {
		return line, err
	}
	head := readFrameHead(line)
	limit := maxConnectionFrameBytes
	if head.id == nil && head.method == acpsdk.ClientMethodSessionUpdate {
		limit = defaultIngestMaxBytes
	}
	if size <= limit {
		return line, err
	}
	return r.replace(head, line, size, limit), err
}

// replace returns the message that the connection reads in the place of a message above its limit, or
// nil when there is none. line holds only the first part of a message above maxHeldFrameBytes.
func (r *agentFrameReader) replace(head frameHead, line []byte, size, limit int) []byte {
	var replacement []byte
	outcome := "dropped"
	switch {
	case head.id != nil && head.method == "":
		replacement = oversizedFrameError(head.id, size)
		outcome = "failed_request"
	case head.id != nil:
		outcome = "refused"
		if _, err := r.reply.Write(oversizedFrameError(head.id, size)); err != nil {
			r.logger.Warn("acp.oversized_message_reply_failed", "method", head.method, "error", err)
		}
	case head.method == acpsdk.ClientMethodSessionUpdate && len(line) == size:
		if replacement = trimToolUpdate(line); replacement != nil {
			outcome = "trimmed"
		}
	}
	r.logger.Warn(
		"acp.oversized_message",
		"method", head.method,
		"bytes", size,
		"max_bytes", limit,
		"outcome", outcome,
	)
	return replacement
}

type frameHead struct {
	id     json.RawMessage
	method string
}

// readFrameHead reads the id and the method of a message that can end early.
func readFrameHead(line []byte) frameHead {
	var head frameHead
	decoder := jsontext.NewDecoder(
		bytes.NewBuffer(line),
		jsontext.AllowDuplicateNames(true),
		jsontext.AllowInvalidUTF8(true),
	)
	if tok, err := decoder.ReadToken(); err != nil || tok.Kind() != '{' {
		return head
	}
	for decoder.PeekKind() == '"' {
		key, err := decoder.ReadToken()
		if err != nil {
			return head
		}
		switch key.String() {
		case "id":
			value, err := decoder.ReadValue()
			if err != nil {
				return head
			}
			if !bytes.Equal(value, []byte(jsonNull)) {
				head.id = bytes.Clone(value)
			}
		case "method":
			value, err := decoder.ReadValue()
			if err != nil || json.Unmarshal(value, &head.method) != nil {
				return head
			}
		default:
			if err := decoder.SkipValue(); err != nil {
				return head
			}
		}
	}
	return head
}

func oversizedFrameError(id json.RawMessage, size int) []byte {
	return fmt.Appendf(
		nil,
		`{"jsonrpc":"2.0","id":%s,"error":{"code":-32600,"message":"The message has %d bytes. The limit is %d bytes."}}`+"\n",
		id,
		size,
		maxConnectionFrameBytes,
	)
}

// Borrow field spans from the original frame until the trimmed response is encoded.
func frameFields(data []byte) map[string]json.RawMessage {
	d := jsontext.NewDecoder(bytes.NewBuffer(data), jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
	if start, err := d.ReadToken(); err != nil || start.Kind() != '{' {
		return nil
	}
	fields := make(map[string]json.RawMessage)
	for d.PeekKind() == '"' {
		key, err := d.ReadToken()
		if err != nil {
			return nil
		}
		name := key.String()
		v, err := d.ReadValue()
		if err != nil {
			return nil
		}
		end := d.InputOffset()
		fields[name] = data[end-int64(len(v)) : end]
	}
	if end, err := d.ReadToken(); err != nil || end.Kind() != '}' || len(bytes.TrimSpace(data[d.InputOffset():])) != 0 {
		return nil
	}
	return fields
}

// trimToolUpdate removes the copies of a tool result until the message fits. The adapters send an
// image twice, in the content and in the raw output. The status stays, so the tool call can end.
func trimToolUpdate(line []byte) []byte {
	frame := frameFields(line)
	params := frameFields(frame["params"])
	update := frameFields(params["update"])
	if _, isToolCall := update["toolCallId"]; !isToolCall {
		return nil
	}
	wire := struct {
		JSONRPC string         `json:"jsonrpc"`
		Method  string         `json:"method"`
		Params  map[string]any `json:"params"`
	}{Params: make(map[string]any, len(params))}
	if json.Unmarshal(frame["jsonrpc"], &wire.JSONRPC) != nil || json.Unmarshal(frame["method"], &wire.Method) != nil {
		return nil
	}
	for key, value := range params {
		wire.Params[key] = value
	}
	wire.Params["update"] = update
	for _, field := range []string{"rawOutput", contentField, "rawInput", "_meta"} {
		if _, exists := update[field]; !exists {
			continue
		}
		delete(update, field)
		trimmed, err := json.Marshal(wire)
		if err != nil {
			return nil
		}
		if len(trimmed) < maxTrimmedUpdateBytes {
			return append(trimmed, '\n')
		}
	}
	return nil
}

// agentInputWriter writes the messages of the ACP connection to the agent in order. The SDK holds one
// lock for the time of a write and passes no context, so an agent that stops reading its input would
// block each later caller, also the cancel and the stop of its session.
type agentInputWriter struct {
	out io.Writer

	mu      sync.Mutex
	queue   []outboundFrame
	pending int
	writing bool
	failure error
}

type outboundFrame struct {
	data    []byte
	written chan error
}

// Write queues one complete message. It reports a failure that comes at once. A message that the agent
// does not read yet stays in the queue, and the caller waits for the answer with its own context.
func (w *agentInputWriter) Write(message []byte) (int, error) {
	frame := outboundFrame{data: bytes.Clone(message), written: make(chan error, 1)}
	stalled, err := w.enqueue(frame)
	if err != nil {
		return 0, err
	}
	if stalled {
		return len(message), nil
	}
	timer := time.NewTimer(outboundFailureWait)
	defer timer.Stop()
	select {
	case err := <-frame.written:
		if err != nil {
			return 0, err
		}
	case <-timer.C:
	}
	return len(message), nil
}

// enqueue reports whether an earlier message still waits for the agent.
func (w *agentInputWriter) enqueue(frame outboundFrame) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.failure != nil {
		return false, w.failure
	}
	stalled := w.writing
	if stalled && (len(w.queue) >= maxPendingOutboundFrames ||
		w.pending+len(frame.data) > maxPendingOutboundBytes) {
		return true, errAgentInputStalled
	}
	w.queue = append(w.queue, frame)
	w.pending += len(frame.data)
	if !stalled {
		w.writing = true
		// The goroutine ends with the queue. The exit of the agent closes its input and ends a blocked write.
		go w.flush()
	}
	return stalled, nil
}

func (w *agentInputWriter) flush() {
	for {
		w.mu.Lock()
		frame, failure := w.queue[0], w.failure
		w.queue = w.queue[1:]
		w.mu.Unlock()
		if failure == nil {
			_, failure = w.out.Write(frame.data)
		}
		w.mu.Lock()
		w.failure = failure
		w.pending -= len(frame.data)
		finished := len(w.queue) == 0
		if finished {
			w.queue = nil
			w.writing = false
		}
		w.mu.Unlock()
		frame.written <- failure
		if finished {
			return
		}
	}
}
