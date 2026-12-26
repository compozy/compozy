package subprocess

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/redact"
)

const (
	transportErrorKey  = "error"
	transportMethodKey = "method"
)

const (
	jsonRPCVersion = "2.0"
	jsonRPCCancel  = "$/cancelRequest"

	codeParseError       = -32700
	codeInvalidRequest   = -32600
	codeMethodNotFound   = -32601
	codeInvalidParams    = -32602
	codeInternalError    = -32603
	codeCapabilityDenied = -32001
	codeNotInitialized   = -32003
	codeShutdownProgress = -32004
)

// ErrTransportClosedBeforeResponse reports a subprocess transport that closed
// while an RPC call was still waiting for its response.
var ErrTransportClosedBeforeResponse = errors.New("subprocess: transport closed before response")

// ResponseDecodeError reports that a JSON-RPC response arrived but its result
// could not be materialized into the caller's negotiated response type.
type ResponseDecodeError struct {
	Method string
	Err    error
}

// Error implements error.
func (e *ResponseDecodeError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("subprocess: decode %q response: %v", e.Method, e.Err)
}

// Unwrap exposes the underlying JSON decode failure.
func (e *ResponseDecodeError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// HandlerFunc handles one inbound JSON-RPC request.
type HandlerFunc func(context.Context, json.RawMessage) (any, error)

// RPCError models a JSON-RPC 2.0 error object.
type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *RPCError) Error() string {
	if e == nil {
		return ""
	}
	if strings.TrimSpace(e.Message) == "" {
		return fmt.Sprintf("json-rpc error %d", e.Code)
	}
	return fmt.Sprintf("json-rpc error %d: %s", e.Code, e.Message)
}

// NewRPCError constructs a JSON-RPC error with optional structured data.
func NewRPCError(code int, message string, data any) *RPCError {
	err := &RPCError{
		Code:    code,
		Message: message,
	}
	if data == nil {
		return err
	}
	encoded, marshalErr := json.Marshal(data)
	if marshalErr == nil && string(encoded) != "null" {
		err.Data = encoded
	}
	return err
}

type transport struct {
	process         *Process
	maxMessageBytes int

	handlersMu sync.RWMutex
	handlers   map[string]HandlerFunc

	pendingMu    sync.Mutex
	initializing <-chan struct{}
	pending      map[string]chan callResult
	idle         chan struct{}
	inboundMu    sync.Mutex
	inbound      map[string]inboundCancel
	inboundSeq   atomic.Uint64
	trackInbound InboundTracker

	// writeSlot holds one token while a frame is on its way to the child.
	writeSlot chan struct{}
	handlerWG sync.WaitGroup

	readerDone chan struct{}
	seq        atomic.Int64
}

type callResult struct {
	result json.RawMessage
	err    *RPCError
}

type rpcEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitzero"`
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  any             `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitzero"`
}

type rpcCancelParams struct {
	ID json.RawMessage `json:"id"`
}

type rpcID struct {
	raw json.RawMessage
	key string
}

func newTransport(process *Process, maxMessageBytes int) *transport {
	return &transport{
		process:         process,
		maxMessageBytes: maxMessageBytes,
		handlers:        make(map[string]HandlerFunc),
		pending:         make(map[string]chan callResult),
		inbound:         make(map[string]inboundCancel),
		writeSlot:       make(chan struct{}, 1),
		readerDone:      make(chan struct{}),
	}
}

func (t *transport) start() {
	go t.readLoop()
}

func (t *transport) shutdown(waitErr error) {
	<-t.readerDone
	t.cancelInbound()
	t.handlerWG.Wait()
	if waitErr == nil {
		waitErr = t.process.currentTransportError()
	}
	t.closePending(waitErr)
}

func (t *transport) handleMethod(method string, handler HandlerFunc) error {
	if strings.TrimSpace(method) == "" {
		return errors.New("subprocess: method is required")
	}
	if handler == nil {
		return errors.New("subprocess: handler is required")
	}

	t.handlersMu.Lock()
	defer t.handlersMu.Unlock()
	t.handlers[method] = handler
	return nil
}

func (t *transport) call(ctx context.Context, method string, params, result any) error {
	requestID := t.nextRequestID()
	responseCh := make(chan callResult, 1)

	t.pendingMu.Lock()
	t.pending[requestID.key] = responseCh
	t.pendingMu.Unlock()

	request := rpcRequest{
		JSONRPC: jsonRPCVersion,
		ID:      requestID.raw,
		Method:  method,
		Params:  params,
	}
	if err := t.writeJSON(ctx, request); err != nil {
		t.forgetPending(requestID.key)
		if errors.Is(err, errFrameStarted) {
			t.sendCancel(ctx, method, requestID.raw)
		}
		return err
	}

	select {
	case response, ok := <-responseCh:
		if !ok {
			return t.unansweredCallError(method)
		}
		if response.err != nil {
			return response.err
		}
		if result == nil || len(response.result) == 0 || bytes.Equal(response.result, []byte("null")) {
			return nil
		}
		if err := json.Unmarshal(response.result, result); err != nil {
			return &ResponseDecodeError{Method: method, Err: err}
		}
		return nil
	case <-ctx.Done():
		t.forgetPending(requestID.key)
		callErr := fmt.Errorf("subprocess: call %q: %w", method, ctx.Err())
		t.sendCancel(ctx, method, requestID.raw)
		return callErr
	case <-t.process.Done():
		waitErr := t.process.Wait()
		if waitErr != nil || method == shutdownMethod {
			return waitErr
		}
		// Only a shutdown request reads a clean exit as its answer.
		return t.unansweredCallError(method)
	}
}

func (t *transport) nextRequestID() rpcID {
	id := t.seq.Add(1)
	raw := json.RawMessage(strconv.AppendInt(nil, id, 10))
	return rpcID{raw: raw, key: "n:" + strconv.FormatInt(id, 10)}
}

type messageTooLargeError struct{ size, limit int }

func (e *messageTooLargeError) Error() string {
	return fmt.Sprintf("subprocess: message exceeds %d bytes (%d bytes)", e.limit, e.size)
}

func (t *transport) encodeJSONFrame(message any) ([]byte, error) {
	encoded, err := json.Marshal(message)
	if err != nil {
		return nil, fmt.Errorf("subprocess: encode message: %w", err)
	}
	if len(encoded) > t.maxMessageBytes {
		return nil, &messageTooLargeError{size: len(encoded), limit: t.maxMessageBytes}
	}
	return append(encoded, '\n'), nil
}

func (t *transport) readLoop() {
	defer close(t.readerDone)
	defer func() {
		if err := t.process.stdout.Close(); err != nil {
			t.failTransport(fmt.Errorf("subprocess: close stdout: %w", err))
		}
	}()

	scanner := bufio.NewScanner(t.process.stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), t.maxMessageBytes+1)
	warned := false
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}

		if line[0] != '{' && line[0] != '[' {
			if !warned {
				t.process.logger.Warn("The extension wrote text to stdout. Use stderr for logs.")
				warned = true
			}
			if err := t.process.stderrPipeline.logStdout(line); err != nil {
				t.process.logger.Warn("Cannot record extension stdout", transportErrorKey, err)
			}
			continue
		}
		var envelope rpcEnvelope
		if err := json.Unmarshal(line, &envelope); err != nil {
			t.failTransport(fmt.Errorf("subprocess: decode frame: %w", err))
			return
		}
		if envelope.JSONRPC != jsonRPCVersion {
			t.failTransport(fmt.Errorf("subprocess: unsupported jsonrpc version %q", envelope.JSONRPC))
			return
		}

		if strings.TrimSpace(envelope.Method) != "" {
			t.handleRequest(envelope)
			continue
		}
		t.handleResponse(envelope)
	}

	if err := scanner.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			t.failTransport(fmt.Errorf("subprocess: message exceeds %d bytes", t.maxMessageBytes))
			return
		}
		if !errors.Is(err, io.EOF) {
			t.failTransport(fmt.Errorf("subprocess: read frame: %w", err))
		}
	}
}

func (t *transport) handleResponse(envelope rpcEnvelope) {
	id, err := parseRPCID(envelope.ID)
	if err != nil {
		t.failTransport(fmt.Errorf("subprocess: invalid response id: %w", err))
		return
	}

	t.pendingMu.Lock()
	validated := t.initializing
	responseCh, ok := t.pending[id.key]
	if ok {
		t.forgetPendingLocked(id.key)
	}
	t.pendingMu.Unlock()
	if !ok {
		return
	}

	responseCh <- callResult{
		result: envelope.Result,
		err:    redactedRPCError(envelope.Error),
	}
	close(responseCh)
	// The next wire frame can be the first Host API call from OnReady.
	if validated != nil {
		select {
		case <-validated:
		case <-t.process.lifecycleCtx.Done():
		}
	}
}

func redactedRPCError(rpcErr *RPCError) *RPCError {
	if rpcErr == nil {
		return nil
	}

	redacted := &RPCError{
		Code:    rpcErr.Code,
		Message: diagnostics.Redact(rpcErr.Message),
	}
	if len(rpcErr.Data) == 0 {
		return redacted
	}

	data, err := diagnostics.RedactJSON(rpcErr.Data)
	if err != nil {
		// Untrusted error details are optional; dropping malformed data is safer than exposing it.
		return redacted
	}
	redacted.Data = data
	return redacted
}

func (t *transport) sendResult(id json.RawMessage, result any) error {
	return t.writeJSON(context.Background(), rpcResponse{
		JSONRPC: jsonRPCVersion,
		ID:      id,
		Result:  result,
	})
}

func (t *transport) sendError(id json.RawMessage, err *RPCError) error {
	return t.writeJSON(context.Background(), rpcResponse{
		JSONRPC: jsonRPCVersion,
		ID:      id,
		Error:   sanitizeRPCErrorForWire(err),
	})
}

func sanitizeRPCErrorForWire(err *RPCError) *RPCError {
	if err == nil {
		return nil
	}
	message := redact.ClaimTokens(err.Message)
	data := redact.ClaimTokensJSON(err.Data)
	if message == err.Message && bytes.Equal(data, err.Data) {
		return err
	}
	return &RPCError{Code: err.Code, Message: message, Data: data}
}

func (t *transport) failTransport(err error) {
	if closeErr := t.process.closeInput(); closeErr != nil {
		err = errors.Join(err, closeErr)
	}
	t.closePending(err)
}

func (t *transport) sendErrorOrFail(id json.RawMessage, rpcErr *RPCError, operation string) {
	err := t.sendError(id, rpcErr)
	if _, large := errors.AsType[*messageTooLargeError](err); large {
		err = t.sendError(id, NewRPCError(codeInternalError, "Error exceeds the message limit", nil))
	}
	if err != nil {
		t.failTransport(fmt.Errorf("%s: %w", operation, err))
	}
}

func (t *transport) sendResultOrFail(id json.RawMessage, result any, operation string) {
	if err := t.sendResult(id, result); err != nil {
		if size, large := errors.AsType[*messageTooLargeError](err); large {
			t.sendErrorOrFail(
				id,
				NewRPCError(
					codeInternalError,
					fmt.Sprintf(
						"The result is %d bytes. The limit is %d bytes. Request a smaller page.",
						size.size,
						size.limit,
					),
					nil,
				),
				operation,
			)
			return
		}
		t.failTransport(fmt.Errorf("%s: %w", operation, err))
	}
}

func parseRPCID(raw json.RawMessage) (rpcID, error) {
	if len(raw) == 0 {
		return rpcID{}, errors.New("missing id")
	}

	if raw[0] == '"' {
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return rpcID{}, fmt.Errorf("decode string id: %w", err)
		}
		if value == "" {
			return rpcID{}, errors.New("string id must not be empty")
		}
		return rpcID{raw: append(json.RawMessage(nil), raw...), key: "s:" + value}, nil
	}

	text := strings.TrimSpace(string(raw))
	if strings.Contains(text, ".") {
		return rpcID{}, errors.New("fractional numeric ids are not supported")
	}
	if _, err := strconv.ParseInt(text, 10, 64); err != nil {
		return rpcID{}, fmt.Errorf("decode numeric id: %w", err)
	}
	return rpcID{raw: append(json.RawMessage(nil), raw...), key: "n:" + text}, nil
}
