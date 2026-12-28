package compozysdk

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/sdk/go/contracts"
)

func TestStdioTransportLifecycle(t *testing.T) {
	t.Parallel()

	t.Run("Should write the active reply before the shutdown acknowledgement", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			var output bytes.Buffer
			transport := NewStdioTransport(StdioTransportOptions{Output: &output})
			extension := &Extension{transport: transport, initialized: true, session: &ExtensionSession{}}
			release := make(chan struct{})
			transport.Handle(
				"example",
				func(_ context.Context, _ json.RawMessage, _ JSONRPCRequestEnvelope) (any, error) {
					<-release
					return "finished", nil
				},
			)
			transport.Handle(shutdownMethod, extension.dispatch)
			transport.processLine(t.Context(), []byte(`{"jsonrpc":"2.0","id":1,"method":"example"}`))
			synctest.Wait()
			transport.processLine(
				t.Context(),
				[]byte(`{"jsonrpc":"2.0","id":2,"method":"shutdown","params":{"deadline_ms":1000}}`),
			)
			synctest.Wait()
			if output.Len() != 0 {
				t.Fatalf("unexpected early reply = %s", output.String())
			}
			close(release)
			synctest.Wait()
			reader := bufio.NewReader(&output)
			for _, want := range []int{1, 2} {
				msg := readTestMessage(t, reader)
				if numericMessageID(t, msg) != want || msg["result"] == nil {
					t.Fatalf("reply = %v, want result %d", msg, want)
				}
			}
		})
	})

	t.Run("Should fail every in-flight call when the daemon closes stdin", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			input := newControlledLineReader()
			var output bytes.Buffer
			transport := NewStdioTransport(StdioTransportOptions{Input: input, Output: &output})
			errs := make(chan error, 2)
			for range 2 {
				go func() { errs <- transport.Call(t.Context(), "sessions/list", nil, nil) }()
			}
			input.WaitForRead(t)
			synctest.Wait()
			if count := bytes.Count(output.Bytes(), []byte{'\n'}); count != 2 {
				t.Fatalf("wrote %d requests, want two", count)
			}
			input.Close()
			for range 2 {
				if err := <-errs; !errors.Is(err, io.EOF) {
					t.Fatalf("pending request error = %v, want EOF", err)
				}
			}
		})
	})

	t.Run("Should deliver an accepted result when the context ends before the writer returns", func(t *testing.T) {
		t.Parallel()
		input := newControlledLineReader()
		defer input.Close()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var transport *StdioTransport
		writer := transportTestWriter(func(value []byte) (int, error) {
			transport.processLine(t.Context(), []byte(`{"jsonrpc":"2.0","id":1,"result":"accepted"}`))
			cancel()
			return len(value), nil
		})
		transport = NewStdioTransport(StdioTransportOptions{Input: input, Output: writer})
		var result string
		if err := transport.Call(ctx, "create", nil, &result); err != nil || result != "accepted" {
			t.Fatalf("Call() = %q, %v", result, err)
		}
	})

	for _, tc := range []struct {
		name string
		err  error
	}{
		{"canceled write", context.Canceled},
		{"stale revision", NewRPCError(-32603, "Internal error", map[string]string{"code": "view_revision_mismatch"})},
	} {
		t.Run("Should recover a panel after a "+tc.name, func(t *testing.T) {
			t.Parallel()
			transport := &panelRevisionTransport{err: tc.err}
			state := &panelSessionState{host: newHostAPI(transport, nil), revision: 1}
			updates := panelUpdates{state: state, ctx: t.Context()}
			if err := updates.Append("log"); !errors.Is(err, ErrPanelResetRequired) || !errors.Is(err, tc.err) {
				t.Fatalf("Append() error = %v, want reset and original failure", err)
			}
			if err := updates.Patch(
				contracts.PatchOp{},
			); !errors.Is(err, ErrPanelResetRequired) ||
				len(transport.frames) != 1 {
				t.Fatalf("Patch() error = %v, frames = %v", err, transport.frames)
			}
			if err := updates.Reset(Panel{}); err != nil {
				t.Fatal(err)
			}
			if err := updates.Append("log"); err != nil {
				t.Fatal(err)
			}
			if transport.frames[1].Revision != "3" || transport.frames[1].Payload == nil ||
				transport.frames[2].Collection.From != "3" {
				t.Fatalf("frames = %+v", transport.frames)
			}
		})
	}
	t.Run("Should reject a canceled context before starting the transport", func(t *testing.T) {
		t.Parallel()

		var output bytes.Buffer
		transport := NewStdioTransport(StdioTransportOptions{Input: strings.NewReader(""), Output: &output})
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		host := newHostAPI(transport, nil)
		for _, err := range []error{transport.Call(ctx, "patch", nil, nil), host.Request(ctx, "patch", nil, nil)} {
			if !errors.Is(err, context.Canceled) || !errors.Is(err, ErrCanceledBeforeDispatch) || output.Len() != 0 {
				t.Fatalf("canceled request error = %v, output = %q", err, output.String())
			}
		}
	})

	t.Run("Should isolate panics, early exits and oversized replies from later requests", func(t *testing.T) {
		t.Parallel()

		output, writer := io.Pipe()
		defer closeTestPipe(t, output)
		defer closeTestPipe(t, writer)
		reader := bufio.NewReader(output)
		transport := NewStdioTransport(StdioTransportOptions{Output: writer, MaxMessageBytes: 512})
		transport.stderr = io.Discard
		transport.Handle(
			"example",
			func(_ context.Context, params json.RawMessage, _ JSONRPCRequestEnvelope) (any, error) {
				switch string(params) {
				case `"panic"`:
					panic("private state")
				case `"exit"`:
					runtime.Goexit()
				case `"large"`:
					return strings.Repeat("a", 512), nil
				case `"error"`:
					return nil, NewInternalError(strings.Repeat("a", 512))
				}
				return "ok", nil
			},
		)
		for id, action := range []string{"panic", "exit", "large", "error", "normal"} {
			line := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"example","params":%q}`, id, action)
			transport.processLine(t.Context(), []byte(line))
			response := readTestMessage(t, reader)
			if numericMessageID(t, response) != id {
				t.Fatalf("%s reply id = %v, want %d", action, response["id"], id)
			}
			if action == "normal" {
				if response["result"] != "ok" {
					t.Fatalf("normal reply = %v", response)
				}
				continue
			}
			failure, ok := response["error"].(map[string]any)
			if !ok || failure["code"] != float64(-32603) || strings.Contains(fmt.Sprint(failure), "private state") {
				t.Fatalf("%s error reply = %v", action, response)
			}
		}
	})

	t.Run("Should keep lazy transport read loop alive after first call cancellation", func(t *testing.T) {
		t.Parallel()

		input := newControlledLineReader()
		outputReader, outputWriter := io.Pipe()
		transport := NewStdioTransport(StdioTransportOptions{
			Input:  input,
			Output: outputWriter,
		})
		t.Cleanup(func() {
			if err := transport.Close(); err != nil {
				t.Errorf("transport.Close() error = %v", err)
			}
			input.Close()
			closeTestPipe(t, outputReader)
			closeTestPipe(t, outputWriter)
		})

		firstCtx, cancelFirst := context.WithCancel(t.Context())
		firstErr := make(chan error, 1)
		go func() {
			var result map[string]string
			firstErr <- transport.Call(firstCtx, "slow", nil, &result)
		}()
		input.WaitForRead(t)
		firstRequest := readTestMessage(t, bufio.NewReader(outputReader))
		firstID := numericMessageID(t, firstRequest)
		cancelFirst()
		select {
		case err := <-firstErr:
			if !errors.Is(err, context.Canceled) || errors.Is(err, ErrCanceledBeforeDispatch) {
				t.Fatalf("first Call() error = %v, want context.Canceled", err)
			}
		case <-time.After(time.Second):
			t.Fatal("first Call() did not return after cancellation")
		}
		cancelRequest := readTestMessage(t, bufio.NewReader(outputReader))
		if got, want := cancelRequest["method"], jsonRPCCancelMethod; got != want {
			t.Fatalf("cancel method = %#v, want %q", got, want)
		}
		params, ok := cancelRequest["params"].(map[string]any)
		cancelID, idOK := params["id"].(float64)
		if !ok || !idOK || int(cancelID) != firstID {
			t.Fatalf("cancel params = %#v, want id %d", cancelRequest["params"], firstID)
		}
		input.WriteLine(t, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"value":"ignored"}}`, firstID))
		select {
		case <-input.readStarted:
		case <-transport.done:
			t.Fatal("transport closed after first call cancellation; want read loop to stay alive")
		case <-time.After(time.Second):
			t.Fatal("transport did not continue reading after first call cancellation")
		}

		secondErr := make(chan error, 1)
		go func() {
			var result map[string]string
			if err := transport.Call(
				t.Context(),
				"echo",
				map[string]string{"value": "beta"},
				&result,
			); err != nil {
				secondErr <- err
				return
			}
			if got, want := result["echo"], "beta"; got != want {
				secondErr <- fmt.Errorf("second Call() response = %#v, want echo %q", result, want)
				return
			}
			secondErr <- nil
		}()
		secondRequest := readTestMessage(t, bufio.NewReader(outputReader))
		secondID := numericMessageID(t, secondRequest)
		input.WriteLine(t, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"echo":"beta"}}`, secondID))
		select {
		case err := <-secondErr:
			if err != nil {
				t.Fatalf("second Call() error = %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("second Call() did not return")
		}
	})

	t.Run("Should reject an oversized unterminated frame when it crosses the limit", func(t *testing.T) {
		t.Parallel()

		inputReader, inputWriter := io.Pipe()
		transport := NewStdioTransport(StdioTransportOptions{
			Input:           inputReader,
			Output:          io.Discard,
			MaxMessageBytes: 64,
		})
		t.Cleanup(func() {
			closeTestPipe(t, inputWriter)
			closeTestPipe(t, inputReader)
		})

		runErr := make(chan error, 1)
		go func() {
			runErr <- transport.Run(t.Context())
		}()
		writeErr := make(chan error, 1)
		go func() {
			_, err := inputWriter.Write(bytes.Repeat([]byte("x"), 65))
			writeErr <- err
		}()

		select {
		case err := <-writeErr:
			if err != nil {
				t.Fatalf("write oversized frame error = %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("oversized frame writer remained blocked")
		}

		select {
		case err := <-runErr:
			if err == nil || err.Error() != "message exceeds 64 bytes" {
				t.Fatalf("Run() error = %v, want message size error", err)
			}
		case <-time.After(time.Second):
			t.Fatal("Run() did not reject oversized frame before newline or EOF")
		}
	})

	t.Run("Should tell absent response members from null ones", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name    string
			members string
			want    string
			wantErr string
		}{
			{name: "Should accept a null result", members: `,"result":null`, want: "null"},
			{name: "Should accept a result", members: `,"result":{"value":1}`, want: `{"value":1}`},
			{name: "Should reject a missing result", wantErr: "response must include result or error"},
			{
				name: "Should reject a null error", members: `,"error":null`,
				wantErr: "response error must be an object",
			},
			{
				name: "Should reject a null result with an error", members: `,"result":null,"error":{"code":1,"message":"x"}`,
				wantErr: "response must not include both result and error",
			},
			{name: "Should report an error", members: `,"error":{"code":1,"message":"broken"}`, wantErr: "broken"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				transport := NewStdioTransport(StdioTransportOptions{
					Input: bytes.NewReader(nil), Output: io.Discard,
				})
				call := pendingCall{result: make(chan json.RawMessage, 1), err: make(chan error, 1)}
				transport.pending["7"] = call
				transport.processLine(t.Context(), []byte(`{"jsonrpc":"2.0","id":7`+tc.members+`}`))
				select {
				case got := <-call.result:
					if tc.wantErr != "" || string(got) != tc.want {
						t.Fatalf("result = %s, want %q or error %q", got, tc.want, tc.wantErr)
					}
				case err := <-call.err:
					rpcErr, ok := errors.AsType[*RPCError](err)
					if !ok || tc.wantErr == "" || !strings.Contains(rpcErr.Message+string(rpcErr.Data), tc.wantErr) {
						t.Fatalf("error = %#v, want %q", err, tc.wantErr)
					}
				default:
					t.Fatalf("response settled no call, transport error = %v", transport.err)
				}
			})
		}
	})

	t.Run("Should preserve a final partial frame at EOF", func(t *testing.T) {
		t.Parallel()

		reader := newTransportReader(bytes.NewBufferString("partial"), 64)
		line, err := readBoundedTransportLine(reader, 64)
		if !errors.Is(err, io.EOF) {
			t.Fatalf("readBoundedTransportLine() error = %v, want io.EOF", err)
		}
		if got, want := string(line), "partial"; got != want {
			t.Fatalf("readBoundedTransportLine() = %q, want %q", got, want)
		}
	})
}

func TestStdioTransportInboundOwnership(t *testing.T) {
	t.Parallel()

	t.Run("Should keep newer inbound cancellation after superseded request finishes", func(t *testing.T) {
		t.Parallel()

		inputReader, inputWriter := io.Pipe()
		outputReader, outputWriter := io.Pipe()
		transport := NewStdioTransport(StdioTransportOptions{
			Input:  inputReader,
			Output: outputWriter,
		})
		firstStarted := make(chan struct{})
		firstRelease := make(chan struct{})
		firstDone := make(chan struct{})
		secondStarted := make(chan struct{})
		secondCanceled := make(chan struct{})
		var generation atomic.Int32
		transport.Handle(
			"slow",
			func(ctx context.Context, _ json.RawMessage, _ JSONRPCRequestEnvelope) (any, error) {
				switch generation.Add(1) {
				case 1:
					close(firstStarted)
					<-firstRelease
					close(firstDone)
					return map[string]any{"generation": 1}, nil
				default:
					close(secondStarted)
					<-ctx.Done()
					close(secondCanceled)
					return nil, ctx.Err()
				}
			},
		)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() {
			done <- transport.Run(ctx)
		}()
		t.Cleanup(func() {
			cancel()
			closeTestPipe(t, inputReader)
			closeTestPipe(t, inputWriter)
			closeTestPipe(t, outputReader)
			closeTestPipe(t, outputWriter)
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("transport did not stop")
			}
		})

		if _, err := io.WriteString(
			inputWriter,
			`{"jsonrpc":"2.0","id":7,"method":"slow","params":{}}`+"\n",
		); err != nil {
			t.Fatalf("write first request: %v", err)
		}
		select {
		case <-firstStarted:
		case <-time.After(time.Second):
			t.Fatal("first inbound request did not start")
		}
		if _, err := io.WriteString(
			inputWriter,
			`{"jsonrpc":"2.0","id":7,"method":"slow","params":{}}`+"\n",
		); err != nil {
			t.Fatalf("write second request: %v", err)
		}
		select {
		case <-secondStarted:
		case <-time.After(time.Second):
			t.Fatal("second inbound request did not start")
		}
		close(firstRelease)
		select {
		case <-firstDone:
		case <-time.After(time.Second):
			t.Fatal("first inbound request did not finish")
		}
		if _, err := io.WriteString(
			inputWriter,
			`{"jsonrpc":"2.0","method":"$/cancelRequest","params":{"id":7}}`+"\n",
		); err != nil {
			t.Fatalf("write cancel: %v", err)
		}
		select {
		case <-secondCanceled:
		case <-time.After(time.Second):
			t.Fatal("second inbound request lost cancellation after superseded cleanup")
		}
	})
}

type controlledLineReader struct {
	lines       chan []byte
	readStarted chan struct{}
}

func newControlledLineReader() *controlledLineReader {
	return &controlledLineReader{
		lines:       make(chan []byte, 4),
		readStarted: make(chan struct{}, 4),
	}
}

func (r *controlledLineReader) Read(p []byte) (int, error) {
	r.readStarted <- struct{}{}
	line, ok := <-r.lines
	if !ok {
		return 0, io.EOF
	}
	copy(p, line)
	return len(line), nil
}

func (r *controlledLineReader) WaitForRead(t *testing.T) {
	t.Helper()

	select {
	case <-r.readStarted:
	case <-time.After(time.Second):
		t.Fatal("transport read loop did not start reading")
	}
}

func (r *controlledLineReader) WriteLine(t *testing.T, line string) {
	t.Helper()

	select {
	case r.lines <- []byte(line + "\n"):
	case <-time.After(time.Second):
		t.Fatal("transport test reader did not accept line")
	}
}

func (r *controlledLineReader) Close() {
	close(r.lines)
}

func readTestMessage(t *testing.T, reader *bufio.Reader) map[string]any {
	t.Helper()

	line, err := reader.ReadBytes('\n')
	if err != nil {
		t.Fatalf("read message error = %v", err)
	}
	var message map[string]any
	if err := json.Unmarshal(line, &message); err != nil {
		t.Fatalf("json.Unmarshal(message %s) error = %v", string(line), err)
	}
	return message
}

func numericMessageID(t *testing.T, message map[string]any) int {
	t.Helper()

	id, ok := message["id"].(float64)
	if !ok {
		t.Fatalf("message id = %#v, want numeric id", message["id"])
	}
	return int(id)
}

func closeTestPipe(t *testing.T, pipe interface{ Close() error }) {
	t.Helper()

	if err := pipe.Close(); err != nil && !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("pipe.Close() error = %v", err)
	}
}

type transportTestWriter func([]byte) (int, error)

func (f transportTestWriter) Write(value []byte) (int, error) { return f(value) }

type panelRevisionTransport struct {
	Transport
	err    error
	frames []contracts.ViewFrame
}

func (p *panelRevisionTransport) Call(_ context.Context, _ string, params any, _ any) error {
	p.frames = append(p.frames, params.(contracts.ViewFrame))
	err := p.err
	p.err = nil
	return err
}
