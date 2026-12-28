package compozysdk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
)

const (
	transportErrorKey = "error"
)

// ErrCanceledBeforeDispatch marks a cancellation before the SDK sent the request.
// Use errors.Is to check this marker and the original context error.
var ErrCanceledBeforeDispatch = errors.New("request canceled before dispatch")

// DefaultMaxMessageBytes is the default JSON-RPC line size limit.
const DefaultMaxMessageBytes = 10 * 1024 * 1024

const jsonRPCCancelMethod = "$/cancelRequest"

// JSONRPCVersion is the JSON-RPC protocol version used by the subprocess runtime.
const JSONRPCVersion = "2.0"

// JSONRPCRequestEnvelope is the public request metadata visible to handlers.
type JSONRPCRequestEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// TransportHandler handles one inbound JSON-RPC request.
type TransportHandler func(context.Context, json.RawMessage, JSONRPCRequestEnvelope) (any, error)

// Transport is the bidirectional JSON-RPC runtime used by Extension.
type Transport interface {
	Handle(method string, handler TransportHandler)
	Call(ctx context.Context, method string, params any, result any) error
	Run(ctx context.Context) error
	Close() error
}

type pendingCall struct {
	result chan json.RawMessage
	err    chan error
}

type requestFrame struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  any             `json:"params,omitempty"`
}

type responseFrame struct {
	JSONRPC string              `json:"jsonrpc"`
	ID      json.RawMessage     `json:"id"`
	Result  json.RawMessage     `json:"result,omitempty"`
	Error   *JSONRPCErrorObject `json:"error,omitzero"`
}

// responseErrorField keeps the presence of an error member, so a null error stays distinct from an absent one.
type responseErrorField struct {
	present bool
	object  *JSONRPCErrorObject
}

func (f *responseErrorField) UnmarshalJSON(raw []byte) error {
	f.present = true
	return json.Unmarshal(raw, &f.object)
}

type cancelRequestParams struct {
	ID json.RawMessage `json:"id"`
}

// StdioTransport is a newline-delimited JSON-RPC 2.0 transport over stdio.
type StdioTransport struct {
	initialized     func()
	stderr          io.Writer
	input           io.Reader
	output          io.Writer
	maxMessageBytes int

	mu       sync.Mutex
	handlers map[string]TransportHandler
	pending  map[string]pendingCall
	inbound  map[string]*inboundCancel
	nextID   int64
	started  bool
	closed   bool
	err      error
	done     chan struct{}
	cancel   context.CancelFunc
	once     sync.Once
	writeMu  sync.Mutex
}

// StdioTransportOptions configures a StdioTransport.
type StdioTransportOptions struct {
	Input           io.Reader
	Output          io.Writer
	MaxMessageBytes int
}

// NewStdioTransport creates a stdio JSON-RPC transport.
func NewStdioTransport(options StdioTransportOptions) *StdioTransport {
	input := options.Input
	if input == nil {
		input = os.Stdin
	}
	output := options.Output
	if output == nil {
		output = os.Stdout
	}
	maxBytes := options.MaxMessageBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxMessageBytes
	}
	return &StdioTransport{
		stderr:          os.Stderr,
		input:           input,
		output:          output,
		maxMessageBytes: maxBytes,
		handlers:        make(map[string]TransportHandler),
		pending:         make(map[string]pendingCall),
		inbound:         make(map[string]*inboundCancel),
		done:            make(chan struct{}),
	}
}

// Handle registers or replaces an inbound method handler.
func (t *StdioTransport) Handle(method string, handler TransportHandler) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.handlers[strings.TrimSpace(method)] = handler
}

// Run starts the transport read loop and blocks until close or context cancellation.
func (t *StdioTransport) Run(ctx context.Context) error {
	if ctx == nil {
		return errors.New("transport: context is required")
	}
	if err := t.start(ctx); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		t.fail(ctx.Err())
		return ctx.Err()
	case <-t.done:
		t.mu.Lock()
		err := t.err
		t.mu.Unlock()
		if err == nil || errors.Is(err, io.EOF) {
			return nil
		}
		return err
	}
}

// Close closes the transport and rejects pending calls.
func (t *StdioTransport) Close() error {
	t.fail(errors.New("transport closed"))
	return nil
}

// Call sends one JSON-RPC request and decodes its response into result.
func (t *StdioTransport) Call(ctx context.Context, method string, params any, result any) error {
	if ctx == nil {
		return errors.New("transport: context is required")
	}
	if err := ctx.Err(); err != nil {
		return errors.Join(ErrCanceledBeforeDispatch, err)
	}
	cleanMethod := strings.TrimSpace(method)
	if cleanMethod == "" {
		return NewInvalidParamsError("method is required", nil)
	}
	if err := t.start(context.Background()); err != nil {
		return err
	}

	t.mu.Lock()
	if t.closed {
		err := t.err
		t.mu.Unlock()
		if err == nil {
			err = errors.New("transport closed")
		}
		return err
	}
	t.nextID++
	idBytes, err := json.Marshal(t.nextID)
	if err != nil {
		t.mu.Unlock()
		return wrapTransportError("transport: marshal request id", err)
	}
	id := json.RawMessage(idBytes)
	key := pendingKey(id)
	pending := pendingCall{result: make(chan json.RawMessage, 1), err: make(chan error, 1)}
	t.pending[key] = pending
	t.mu.Unlock()

	frame := requestFrame{
		JSONRPC: JSONRPCVersion,
		ID:      id,
		Method:  cleanMethod,
		Params:  params,
	}
	if err := t.writeFrame(frame); err != nil {
		t.removePending(key)
		return err
	}

	select {
	case raw := <-pending.result:
		return decodeCallResult(raw, result)
	case err := <-pending.err:
		return err
	case <-ctx.Done():
		if t.removePending(key) {
			t.sendCancel(id)
			return ctx.Err()
		}
	case <-t.done:
	}
	// A response or transport failure already owns this slot. It must deliver exactly one answer.
	select {
	case raw := <-pending.result:
		return decodeCallResult(raw, result)
	case err := <-pending.err:
		return err
	}
}

func decodeCallResult(raw json.RawMessage, result any) error {
	if result == nil || len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, result); err != nil {
		return wrapTransportError("transport: decode response", err)
	}
	return nil
}

func (t *StdioTransport) start(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		if t.err != nil {
			return t.err
		}
		return errors.New("transport closed")
	}
	if t.started {
		return nil
	}
	if ctx == nil {
		return errors.New("transport: context is required")
	}
	loopCtx, cancel := context.WithCancel(ctx)
	started := false
	defer func() {
		if !started {
			cancel()
		}
	}()
	t.started = true
	t.cancel = cancel
	go t.readLoop(loopCtx)
	started = true
	return nil
}

func (t *StdioTransport) readLoop(ctx context.Context) {
	reader := newTransportReader(t.input, t.maxMessageBytes)
	for {
		select {
		case <-ctx.Done():
			t.fail(ctx.Err())
			return
		default:
		}
		line, err := readBoundedTransportLine(reader, t.maxMessageBytes)
		if err != nil {
			if len(line) > 0 {
				t.processLine(ctx, line)
			}
			t.fail(err)
			return
		}
		t.processLine(ctx, line)
	}
}

func (t *StdioTransport) processLine(ctx context.Context, line []byte) {
	trimmed := bytes.TrimSpace(line)
	if len(trimmed) == 0 {
		return
	}
	if len(trimmed) > t.maxMessageBytes {
		t.fail(fmt.Errorf("message exceeds %d bytes", t.maxMessageBytes))
		return
	}

	var envelope struct {
		JSONRPC string             `json:"jsonrpc"`
		ID      json.RawMessage    `json:"id"`
		Method  string             `json:"method"`
		Params  json.RawMessage    `json:"params"`
		Result  json.RawMessage    `json:"result"`
		Error   responseErrorField `json:"error"`
	}
	if err := json.Unmarshal(trimmed, &envelope); err != nil {
		t.fail(NewRPCError(-32700, "Parse error", map[string]any{transportErrorKey: err.Error()}))
		return
	}
	if envelope.JSONRPC != JSONRPCVersion {
		t.fail(NewInvalidRequestError("jsonrpc must be 2.0"))
		return
	}
	if envelope.Method != "" {
		if envelope.Method == jsonRPCCancelMethod {
			t.cancelInbound(envelope.Params)
			return
		}
		request := JSONRPCRequestEnvelope{
			JSONRPC: envelope.JSONRPC,
			ID:      cloneRawMessage(envelope.ID),
			Method:  envelope.Method,
			Params:  cloneRawMessage(envelope.Params),
		}
		if len(envelope.ID) == 0 || bytes.Equal(envelope.ID, []byte("null")) {
			t.dispatchNotification(ctx, request)
			return
		}
		t.startRequest(ctx, request)
		return
	}
	if len(envelope.ID) > 0 {
		// A present null result decodes to the raw bytes "null", so only an absent result is nil.
		t.dispatchResponse(
			envelope.ID, envelope.Result, envelope.Error.object, envelope.Result != nil, envelope.Error.present,
		)
		return
	}
	t.fail(NewInvalidRequestError("invalid json-rpc envelope"))
}

func (t *StdioTransport) dispatchResponse(
	id json.RawMessage,
	result json.RawMessage,
	rpcErr *JSONRPCErrorObject,
	hasResult bool,
	hasError bool,
) {
	key := pendingKey(id)
	t.mu.Lock()
	pending, ok := t.pending[key]
	if ok {
		delete(t.pending, key)
	}
	t.mu.Unlock()
	if !ok {
		return
	}
	switch {
	case rpcErr != nil && hasResult:
		pending.err <- NewInvalidRequestError("response must not include both result and error")
		return
	case rpcErr != nil:
		pending.err <- rpcErrorFromObject(*rpcErr)
		return
	case hasError:
		pending.err <- NewInvalidRequestError("response error must be an object")
		return
	case !hasResult:
		pending.err <- NewInvalidRequestError("response must include result or error")
		return
	default:
		pending.result <- cloneRawMessage(result)
	}
}

type frameSizeError struct{ length, limit int }

func (e *frameSizeError) Error() string { return fmt.Sprintf("message exceeds %d bytes", e.limit) }

func (t *StdioTransport) sendResult(id json.RawMessage, result any) bool {
	raw, err := json.Marshal(result)
	if err != nil {
		t.sendError(id, NewInternalError(err.Error()))
		return false
	}
	err = t.writeFrame(responseFrame{JSONRPC: JSONRPCVersion, ID: cloneRawMessage(id), Result: raw})
	if size, ok := errors.AsType[*frameSizeError](err); ok {
		t.sendError(
			id,
			NewInternalError(fmt.Sprintf("The result is %d bytes. The limit is %d bytes.", size.length, size.limit)),
		)
		return false
	}
	if err != nil {
		t.fail(err)
		return false
	}
	return true
}

func (t *StdioTransport) sendError(id json.RawMessage, rpc *RPCError) {
	obj := rpc.object()
	frame := responseFrame{JSONRPC: JSONRPCVersion, ID: cloneRawMessage(id), Error: &obj}
	err := t.writeFrame(frame)
	if _, large := errors.AsType[*frameSizeError](err); large {
		frame.Error = &JSONRPCErrorObject{Code: -32603, Message: "Error exceeds the message limit"}
		err = t.writeFrame(frame)
	}
	if err != nil {
		t.fail(err)
	}
}

func (t *StdioTransport) writeFrame(frame any) error {
	encoded, err := json.Marshal(frame)
	if err != nil {
		return wrapTransportError("transport: marshal frame", err)
	}
	if len(encoded) > t.maxMessageBytes {
		return &frameSizeError{length: len(encoded), limit: t.maxMessageBytes}
	}
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	if _, err := t.output.Write(append(encoded, '\n')); err != nil {
		return wrapTransportError("transport: write frame", err)
	}
	return nil
}

func (t *StdioTransport) fail(err error) {
	t.once.Do(func() {
		t.mu.Lock()
		t.closed = true
		t.err = err
		cancel := t.cancel
		t.cancel = nil
		pending := t.pending
		t.pending = make(map[string]pendingCall)
		inbound := t.inbound
		t.inbound = make(map[string]*inboundCancel)
		close(t.done)
		t.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		for _, call := range pending {
			call.err <- err
		}
		for _, entry := range inbound {
			if entry != nil {
				entry.cancel()
			}
		}
	})
}

func (t *StdioTransport) removePending(key string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	_, owned := t.pending[key]
	delete(t.pending, key)
	return owned
}

func pendingKey(id json.RawMessage) string {
	return string(bytes.TrimSpace(id))
}
