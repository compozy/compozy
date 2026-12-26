package extensiontest

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	methodField  = "method"
	jsonRPCField = "jsonrpc"
)

// Runner starts an extension with the given stdin, stdout and stderr.
type Runner func(context.Context, io.Reader, io.Writer, io.Writer) error

// HostOptions supplies mock responses. Initialize must also grant each method.
type HostOptions struct {
	Handlers map[sdk.HostAPIMethod]sdk.TransportHandler
	Stderr   io.Writer
	Now      func() time.Time
}

// Host exchanges real JSON-RPC frames with an extension in the test process.
type Host struct {
	input       *io.PipeWriter
	writeMu     sync.Mutex
	mu          sync.Mutex
	next        int
	pending     map[int]*call
	calls       map[string]context.CancelFunc
	handlers    map[sdk.HostAPIMethod]sdk.TransportHandler
	now         func() time.Time
	limits      [2]bucket
	revisions   map[string]string
	permissions []sdk.HostAPIMethod
	ready       bool
	stopping    bool
	done        chan struct{}
	err         error
}

type call struct {
	method string
	result any
	done   chan error
}

// NewHost starts run. The test owns the lifetime of the pipes and the extension.
func NewHost(t testing.TB, run Runner, options HostOptions) *Host {
	t.Helper()
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.Stderr == nil {
		options.Stderr = io.Discard
	}
	input, writer := io.Pipe()
	reader, output := io.Pipe()
	h := &Host{
		input: writer, handlers: maps.Clone(options.Handlers), now: options.Now,
		pending: make(map[int]*call), calls: make(map[string]context.CancelFunc), done: make(chan struct{}),
		revisions: make(map[string]string), limits: [2]bucket{{rate: 10, tokens: 20}, {rate: 60, tokens: 120}},
	}
	ctx, cancel := context.WithCancel(context.WithoutCancel(t.Context()))
	go h.read(ctx, reader)
	go func() {
		err := run(ctx, input, output, options.Stderr)
		_ = input.CloseWithError(err)
		_ = output.CloseWithError(err)
	}()
	t.Cleanup(func() {
		defer cancel()
		_ = writer.Close()
		select {
		case <-h.done:
			if !errors.Is(h.err, io.EOF) {
				t.Errorf("extension stopped: %v", h.err)
			}
		case <-time.After(2 * time.Second):
			cancel()
			_ = reader.Close()
			t.Error("the extension did not stop after stdin closed")
		}
	})
	return h
}

// Initialize offers the daemon capabilities and records the accepted permissions.
func (h *Host) Initialize(ctx context.Context, offer sdk.InitializeRequest) (sdk.InitializeResponse, error) {
	var result sdk.InitializeResponse
	err := h.Call(ctx, "initialize", offer, &result)
	return result, err
}

// CallTool runs the named tool through the real SDK dispatcher.
func (h *Host) CallTool(ctx context.Context, request sdk.ExtensionToolCallRequest) (sdk.ToolResult, error) {
	var response sdk.ExtensionToolCallResponse
	err := h.Call(ctx, "tools/call", request, &response)
	return response.Result, err
}

// OpenPanel registers the first revision before the extension can publish an update.
func (h *Host) OpenPanel(ctx context.Context, request contracts.ViewOpenRequest) (contracts.ViewFrame, error) {
	var frame contracts.ViewFrame
	err := h.Call(ctx, "view/open", request, &frame)
	return frame, err
}

// SendEvent delivers one panel event under the view deadline.
func (h *Host) SendEvent(ctx context.Context, event contracts.ViewEvent) error {
	return h.Call(ctx, "view/event", event, nil)
}

// Shutdown requests cooperative drain and closes stdin after the response.
func (h *Host) Shutdown(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var response sdk.ShutdownResponse
	if err := h.Call(ctx, "shutdown", sdk.ShutdownRequest{Reason: "test", DeadlineMS: 10000}, &response); err != nil {
		return err
	}
	if !response.Acknowledged {
		return errors.New("the extension did not acknowledge shutdown")
	}
	return h.input.Close()
}

// Call sends one daemon request. Cancel its context to cancel this request alone.
func (h *Host) Call(ctx context.Context, method string, params, result any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	switch method {
	case "view/open", "view/event", "view/close":
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
	}
	h.mu.Lock()
	if h.stopping {
		h.mu.Unlock()
		return sdk.NewShutdownInProgressError(10000)
	}
	if method == "shutdown" {
		h.stopping = true
	}
	if method == "initialize" {
		offer, ok := params.(sdk.InitializeRequest)
		if !ok || h.ready {
			h.mu.Unlock()
			return sdk.NewInvalidParamsError("Initialize requires one offer.", nil)
		}
		h.permissions = slices.Clone(offer.Capabilities.GrantedPermissions)
	}
	h.next++
	id := h.next
	pending := &call{method: method, result: result, done: make(chan error, 1)}
	h.pending[id] = pending
	h.mu.Unlock()
	request := map[string]any{jsonRPCField: sdk.JSONRPCVersion, "id": id, methodField: method, "params": params}
	if err := h.write(request); err != nil {
		h.mu.Lock()
		delete(h.pending, id)
		h.mu.Unlock()
		return err
	}
	select {
	case err := <-pending.done:
		return err
	case <-ctx.Done():
		h.cancel(id, ctx.Err())
	case <-h.done:
	}
	return <-pending.done
}

// Cancel cancels all pending daemon requests. Each call receives context.Canceled.
func (h *Host) Cancel() {
	h.mu.Lock()
	ids := slices.Collect(maps.Keys(h.pending))
	h.mu.Unlock()
	for _, id := range ids {
		h.cancel(id, context.Canceled)
	}
}

func (h *Host) cancel(id int, err error) {
	h.mu.Lock()
	pending := h.pending[id]
	delete(h.pending, id)
	h.mu.Unlock()
	if pending == nil {
		return
	}
	pending.done <- err
	h.writeOrClose(map[string]any{
		jsonRPCField: sdk.JSONRPCVersion, methodField: "$/cancelRequest", "params": map[string]int{"id": id},
	})
}

// A failed final reply or cancellation must unblock a peer that is waiting on its input.
func (h *Host) writeOrClose(value any) {
	if err := h.write(value); err != nil {
		_ = h.input.CloseWithError(err)
	}
}

func (h *Host) write(value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(raw) > sdk.DefaultMaxMessageBytes {
		return fmt.Errorf("message exceeds %d bytes", sdk.DefaultMaxMessageBytes)
	}
	h.writeMu.Lock()
	defer h.writeMu.Unlock()
	_, err = h.input.Write(append(raw, '\n'))
	return err
}

func (h *Host) read(ctx context.Context, reader *io.PipeReader) {
	defer func() {
		_ = reader.Close()
		h.mu.Lock()
		for _, p := range h.pending {
			p.done <- h.err
		}
		clear(h.pending)
		for _, cancel := range h.calls {
			cancel()
		}
		close(h.done)
		h.mu.Unlock()
	}()
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(nil, sdk.DefaultMaxMessageBytes+1)
	for scanner.Scan() {
		line := scanner.Bytes()
		var request sdk.JSONRPCRequestEnvelope
		if err := json.Unmarshal(line, &request); err != nil || request.JSONRPC != sdk.JSONRPCVersion {
			h.err = errors.New("invalid extension response")
			return
		}
		if request.Method != "" {
			h.accept(ctx, request)
			continue
		}
		if err := h.response(line); err != nil {
			h.err = err
			return
		}
	}
	h.err = scanner.Err()
	if h.err == nil {
		h.err = io.EOF
	}
}

func (h *Host) response(line []byte) error {
	var reply struct {
		ID     int                     `json:"id"`
		Result json.RawMessage         `json:"result"`
		Error  *sdk.JSONRPCErrorObject `json:"error"`
	}
	if err := json.Unmarshal(line, &reply); err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	p := h.pending[reply.ID]
	if p == nil {
		return nil
	}
	delete(h.pending, reply.ID)
	var err error
	switch {
	case reply.Error != nil:
		err = &sdk.RPCError{Code: reply.Error.Code, Message: reply.Error.Message, Data: reply.Error.Data}
	case reply.Result == nil:
		err = sdk.NewInvalidRequestError("The response needs a result or error.")
	case p.result != nil:
		err = json.Unmarshal(reply.Result, p.result)
	}
	if err == nil {
		switch p.method {
		case "initialize":
			var ack sdk.InitializeResponse
			err = json.Unmarshal(reply.Result, &ack)
			if err == nil && ack.ProtocolVersion != sdk.ProtocolVersion {
				err = errors.New("unexpected protocol version")
			}
			if err == nil {
				h.ready = true
				h.permissions = slices.DeleteFunc(h.permissions, func(method sdk.HostAPIMethod) bool {
					return !slices.Contains(ack.AcceptedCapabilities.Permissions, method)
				})
			}
		case "view/open":
			var frame contracts.ViewFrame
			err = json.Unmarshal(reply.Result, &frame)
			if err == nil {
				h.revisions[frame.ViewSession] = frame.Revision
			}
		}
	}
	p.done <- err
	return nil
}
