package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	terminalwire "github.com/compozy/compozy/internal/terminal/wire"
	"github.com/gorilla/websocket"
	"golang.org/x/term"
)

func TestTerminalClientStreamShouldDetachWithoutReconnect(t *testing.T) {
	t.Parallel()
	t.Run("Should finish after the detach chord", func(t *testing.T) {
		t.Parallel()
		client, server := newTerminalClientTestPair(t)
		done := make(chan error, 1)
		input := strings.NewReader(string([]byte{terminalDetachByte, terminalDetachByte}))
		go func() {
			done <- runTerminalClientStream(
				t.Context(), client, terminalStreamModeWrite, input, io.Discard,
			)
		}()
		frame := readTerminalClientTestFrame(t, server)
		if frame.Op != terminalwire.ClientOpDetach {
			t.Fatalf("opcode = %d, want DETACH", frame.Op)
		}
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("runTerminalClientStream() error = %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("client did not finish after the detach chord")
		}
	})
	t.Run("Should preserve detach when the server closes before the input writer returns", func(t *testing.T) {
		t.Parallel()
		client, server, transport := newTerminalClientWritePair(t)
		transport.afterWrite = func() { <-transport.closed }
		done := make(chan error, 1)
		go func() {
			input := strings.NewReader(string([]byte{terminalDetachByte, terminalDetachByte}))
			done <- runTerminalClientStream(t.Context(), client, terminalStreamModeWrite, input, io.Discard)
		}()
		if frame := readTerminalClientTestFrame(t, server); frame.Op != terminalwire.ClientOpDetach {
			t.Fatalf("opcode = %d, want DETACH", frame.Op)
		}
		closeTerminalClientTestSocket(t, server)
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("completed detach returned a reconnect error: %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("client did not finish after the peer accepted detach")
		}
	})
}

func TestTerminalClientReadStream(t *testing.T) {
	t.Parallel()
	t.Run("Should detach without forwarding watched input", func(t *testing.T) {
		t.Parallel()
		client, server := newTerminalClientTestPair(t)
		done := make(chan error, 1)
		input := strings.NewReader("ignored" + string([]byte{terminalDetachByte, terminalDetachByte}))
		go func() {
			done <- runTerminalClientStream(
				t.Context(), client, terminalStreamModeRead, input, io.Discard,
			)
		}()
		frame := readTerminalClientTestFrame(t, server)
		if frame.Op != terminalwire.ClientOpDetach {
			t.Fatalf("opcode = %d, want DETACH without INPUT", frame.Op)
		}
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("runTerminalClientStream() error = %v", err)
			}
		case <-time.After(time.Second):
			t.Fatal("read client did not finish after the detach chord")
		}
	})
}

func TestTerminalClientStreamTargetShouldUseTicketAsProfileAuthority(t *testing.T) {
	t.Parallel()
	client, err := NewClient(LocalClientTarget("/tmp/compozy-terminal-profile-stream.sock"))
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	target, _, err := client.(*daemonClient).terminalStreamTarget(
		t.Context(),
		"workspace /a",
		"term /a",
		"ticket-a",
		TerminalAttachOptions{Mode: terminalStreamModeWrite, Flow: terminalStreamFlowAck},
	)
	if err != nil {
		t.Fatalf("terminalStreamTarget() error = %v", err)
	}
	parsed, err := url.Parse(target)
	if err != nil {
		t.Fatalf("url.Parse(%q) error = %v", target, err)
	}
	if got := parsed.Query().Get(profileFlagName); got != "" {
		t.Fatalf("terminal stream profile = %q, want ticket-only authority", got)
	}
	if got := parsed.Query().Get("ticket"); got != "ticket-a" {
		t.Fatalf("terminal stream ticket = %q, want ticket-a", got)
	}
	if _, _, err := client.(*daemonClient).terminalStreamTarget(
		t.Context(),
		"workspace-a",
		"term-a",
		"",
		TerminalAttachOptions{Mode: terminalStreamModeRead, Flow: terminalStreamFlowDrop},
	); err == nil {
		t.Fatal("terminalStreamTarget() accepted an empty ticket")
	}
}

func TestTerminalErrorEnvelopeShouldPreserveCodeAcrossHTTPStreamAndStructuredOutput(t *testing.T) {
	t.Parallel()
	body := []byte(
		`{"error":{"code":"terminal_limit","message":"terminal limit reached","details":{"current":8,"max":8,"path":"/workspace","mode":"pty","platform":"windows"}}}`,
	)
	assertDetails := func(t *testing.T, terminalErr *terminalAPIError) {
		t.Helper()
		details := terminalErr.payload.Error.Details
		if details == nil || details.Current == nil || details.Max == nil || *details.Current != 8 ||
			*details.Max != 8 || details.Path != "/workspace" || details.Mode != "pty" ||
			details.Platform != "windows" {
			t.Fatalf("terminal error details = %#v, want typed limits, path, mode, and platform", details)
		}
	}

	t.Run("Should parse the HTTP envelope", func(t *testing.T) {
		t.Parallel()
		err := readAPIErrorBody(http.StatusForbidden, "403 Forbidden", body)
		terminalErr, ok := errors.AsType[*terminalAPIError](err)
		if !ok || terminalErr.payload.Error.Code != "terminal_limit" {
			t.Fatalf("readAPIErrorBody() = %#v, want terminal_limit", err)
		}
		assertDetails(t, terminalErr)
		if got := terminalErr.TerminalErrorEnvelope(); got.Error.Code != "terminal_limit" ||
			got.Error.Details == nil || got.Error.Details.Path != "/workspace" {
			t.Fatalf("TerminalErrorEnvelope() = %#v, want the parsed code and structured details", got)
		}
	})

	t.Run("Should parse the WebSocket ERROR frame", func(t *testing.T) {
		t.Parallel()
		err := terminalStreamFrameError(body)
		terminalErr, ok := errors.AsType[*terminalAPIError](err)
		if !ok || terminalErr.payload.Error.Code != "terminal_limit" {
			t.Fatalf("terminalStreamFrameError() = %#v, want terminal_limit", err)
		}
		assertDetails(t, terminalErr)
	})

	t.Run("Should emit the same nested structured envelope", func(t *testing.T) {
		t.Parallel()
		err := readAPIErrorBody(http.StatusForbidden, "403 Forbidden", body)
		encoded, ok := marshalStructuredExecutionError([]string{"terminal", "-o", "json"}, err)
		if !ok || !bytes.Equal(encoded, body) {
			t.Fatalf("structured terminal error = %s/%v, want %s", encoded, ok, body)
		}
	})

	unknownBody := []byte(`{"error":{"code":"terminal_future_error","message":"future refusal"}}`)
	for _, testCase := range []struct {
		name  string
		parse func() error
	}{
		{
			name: "Should preserve an unknown HTTP transport code",
			parse: func() error {
				return readAPIErrorBody(http.StatusConflict, "409 Conflict", unknownBody)
			},
		},
		{
			name: "Should preserve an unknown WebSocket transport code",
			parse: func() error {
				return terminalStreamFrameError(unknownBody)
			},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			err := testCase.parse()
			terminalErr, ok := errors.AsType[*terminalAPIError](err)
			if !ok || terminalErr.payload.Error.Code != "terminal_future_error" {
				t.Fatalf("terminal error = %#v, want preserved terminal_future_error transport code", err)
			}
		})
	}

	for _, testCase := range []struct {
		name     string
		err      error
		wantCode string
	}{
		{
			name: "Should classify local validation as invalid request",
			err:  terminalInvalidRequest("--lines must use A-B", nil), wantCode: terminalTransportCodeInvalidRequest,
		},
		{
			name:     "Should preserve the domain timeout code for yield",
			err:      terminalYieldRangeError("--yield must be between 250ms and 30s", nil),
			wantCode: string(terminalpkg.ErrorCodeTimeoutOutOfRange),
		},
		{
			name: "Should classify malformed yield syntax as invalid request",
			err: func() error {
				_, parseErr := terminalYieldMilliseconds("soon")
				return parseErr
			}(),
			wantCode: terminalTransportCodeInvalidRequest,
		},
		{
			name: "Should classify an unrecognized local failure as internal",
			err:  errors.New("unexpected local terminal failure"), wantCode: terminalTransportCodeInternal,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			encoded, ok := marshalStructuredExecutionError([]string{"terminal", "-o", "json"}, testCase.err)
			if !ok {
				t.Fatal("marshalStructuredExecutionError() did not handle terminal error")
			}
			var payload contract.TerminalErrorResponse
			if err := json.Unmarshal(encoded, &payload); err != nil {
				t.Fatalf("decode structured terminal error: %v", err)
			}
			if payload.Error.Code != testCase.wantCode {
				t.Fatalf("structured terminal code = %q, want %q", payload.Error.Code, testCase.wantCode)
			}
		})
	}
}

func TestTerminalRawInputShouldRestoreTheLocalTerminal(t *testing.T) {
	t.Parallel()
	runErr := errors.New("stream ended")
	makeRawCalls := 0
	restoreCalls := 0
	input := terminalFDTestReader{Reader: strings.NewReader(""), fd: 42}
	operations := terminalModeOperations{
		isTerminal: func(fd int) bool { return fd == 42 },
		makeRaw: func(fd int) (*term.State, error) {
			makeRawCalls++
			if fd != 42 {
				t.Fatalf("makeRaw fd = %d, want 42", fd)
			}
			return new(term.State), nil
		},
		restore: func(fd int, state *term.State) error {
			restoreCalls++
			if fd != 42 || state == nil {
				t.Fatalf("restore = %d/%v, want 42/non-nil", fd, state)
			}
			return nil
		},
	}
	err := withTerminalRawInputMode(input, operations, func() error { return runErr })
	if !errors.Is(err, runErr) {
		t.Fatalf("withTerminalRawInputMode() error = %v, want %v", err, runErr)
	}
	if makeRawCalls != 1 || restoreCalls != 1 {
		t.Fatalf("terminal mode calls = make %d/restore %d, want 1/1", makeRawCalls, restoreCalls)
	}
}

func TestTerminalClientInputDetachTiming(t *testing.T) {
	t.Parallel()
	t.Run("Should pass one detach byte through after the chord timeout", func(t *testing.T) {
		t.Parallel()
		client, server, transport := newTerminalClientWritePair(t)
		// Observe the first write on the copier's clock. Read the real WebSocket
		// outside the bubble so a network read cannot hold back the virtual timer.
		synctest.Test(t, func(t *testing.T) {
			written := make(chan struct{})
			transport.afterWrite = sync.OnceFunc(func() { close(written) })
			writer, done := startTerminalDetachInput(t, client)
			started := time.Now()
			if _, err := writer.Write([]byte{terminalDetachByte}); err != nil {
				t.Fatalf("write input pipe: %v", err)
			}
			select {
			case <-written:
				if elapsed := time.Since(started); elapsed != terminalDetachTimeout {
					t.Fatalf("single chord sent after %s, want %s", elapsed, terminalDetachTimeout)
				}
			case <-time.After(time.Second):
				t.Fatal("input copier did not forward the single byte before EOF")
			}
			if err := writer.Close(); err != nil {
				t.Fatalf("close input pipe: %v", err)
			}
			waitForTerminalDetach(t, done)
		})
		frame := readTerminalClientTestFrame(t, server)
		if frame.Op != terminalwire.ClientOpInput || !bytes.Equal(frame.Payload, []byte{terminalDetachByte}) {
			t.Fatalf("single chord frame = %#v", frame)
		}
		if frame := readTerminalClientTestFrame(t, server); frame.Op != terminalwire.ClientOpDetach {
			t.Fatalf("EOF opcode = %d, want DETACH", frame.Op)
		}
	})

	t.Run("Should prefer a queued second detach byte when the timeout fires", func(t *testing.T) {
		t.Parallel()
		client, server := newTerminalClientTestPair(t)
		reads := make(chan terminalInputRead, 1)
		reads <- terminalInputRead{data: []byte{terminalDetachByte}}
		state := terminalDetachState{pending: true, forwardInput: true}
		var writes sync.Mutex

		err := state.expireOrForwardQueuedRead(client, &writes, reads)
		if !errors.Is(err, errTerminalDetached) {
			t.Fatalf("expireOrForwardQueuedRead() error = %v, want detach", err)
		}
		if frame := readTerminalClientTestFrame(t, server); frame.Op != terminalwire.ClientOpDetach {
			t.Fatalf("queued chord opcode = %d, want DETACH", frame.Op)
		}
	})

	t.Run("Should recognize a human detach chord across moderate reader delay", func(t *testing.T) {
		t.Parallel()
		client, server := newTerminalClientTestPair(t)
		synctest.Test(t, func(t *testing.T) {
			writer, done := startTerminalDetachInput(t, client)
			if _, err := writer.Write([]byte{terminalDetachByte}); err != nil {
				t.Fatalf("write first detach byte: %v", err)
			}
			synctest.Wait()
			time.Sleep(250 * time.Millisecond)
			if _, err := writer.Write([]byte{terminalDetachByte}); err != nil {
				t.Fatalf("write second detach byte: %v", err)
			}
			waitForTerminalDetach(t, done)
		})
		if frame := readTerminalClientTestFrame(t, server); frame.Op != terminalwire.ClientOpDetach {
			t.Fatalf("delayed chord opcode = %d, want DETACH", frame.Op)
		}
	})
}

func startTerminalDetachInput(t *testing.T, client *websocket.Conn) (*io.PipeWriter, <-chan error) {
	t.Helper()
	reader, writer := io.Pipe()
	t.Cleanup(func() {
		if err := writer.Close(); err != nil {
			t.Errorf("close input pipe: %v", err)
		}
	})
	done := make(chan error, 1)
	ctx := t.Context()
	go func() {
		var writes sync.Mutex
		done <- copyTerminalInput(ctx, client, &writes, terminalInputReads(ctx, reader), true)
	}()
	return writer, done
}

func waitForTerminalDetach(t *testing.T, done <-chan error) {
	t.Helper()
	select {
	case err := <-done:
		if !errors.Is(err, errTerminalDetached) {
			t.Fatalf("copyTerminalInput() error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("input copier did not finish after detach")
	}
}

func TestTerminalClientStreamShouldAckOnlyWrittenOutput(t *testing.T) {
	t.Parallel()
	client, server := newTerminalClientTestPair(t)
	done := make(chan error, 1)
	var output bytes.Buffer
	go func() {
		done <- runTerminalClientStream(
			t.Context(), client, terminalStreamModeRead, nil, &output,
		)
	}()
	payload := bytes.Repeat([]byte("x"), terminalwire.AckGrainBytes)
	writeTerminalServerTestFrame(t, server, terminalwire.Frame{Op: terminalwire.ServerOpOutput, Payload: payload})
	ack := readTerminalClientTestFrame(t, server)
	ackedBytes, err := terminalwire.AckBytes(ack)
	if err != nil || ackedBytes != terminalwire.AckGrainBytes {
		t.Fatalf("ACK frame = %#v", ack)
	}
	if !bytes.Equal(output.Bytes(), payload) {
		t.Fatal("output bytes differ from the acknowledged payload")
	}
	writeTerminalServerTestFrame(t, server, terminalwire.Frame{Op: terminalwire.ServerOpExit, Payload: []byte(`{}`)})
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runTerminalClientStream() error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("client did not finish after EXIT")
	}
}

func TestTerminalClientStreamShouldReconnectOnlyTransientFailures(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name string
		err  error
		want bool
	}{
		{name: "network EOF", err: io.EOF, want: true},
		{name: "daemon shutdown", err: &websocket.CloseError{Code: websocket.CloseGoingAway}, want: true},
		{name: "server unavailable", err: &daemonAPIError{statusCode: http.StatusServiceUnavailable}, want: true},
		{name: "invalid ticket", err: &daemonAPIError{statusCode: http.StatusForbidden}, want: false},
		{name: "protocol failure", err: terminalPermanentError(terminalwire.ErrInvalidFrame), want: false},
		{name: "protocol close", err: &websocket.CloseError{Code: websocket.CloseProtocolError}, want: false},
		{name: "policy close", err: &websocket.CloseError{Code: websocket.ClosePolicyViolation}, want: false},
		{name: "normal close", err: &websocket.CloseError{Code: websocket.CloseNormalClosure}, want: false},
	} {
		t.Run("Should classify "+testCase.name, func(t *testing.T) {
			t.Parallel()
			if got := terminalReconnectableError(testCase.err); got != testCase.want {
				t.Fatalf("terminalReconnectableError(%v) = %v, want %v", testCase.err, got, testCase.want)
			}
		})
	}
}

func TestTerminalClientStreamShouldPreserveTransientServerClose(t *testing.T) {
	t.Parallel()
	client, server := newTerminalClientTestPair(t)
	done := make(chan error, 1)
	go func() {
		done <- runTerminalClientStream(
			t.Context(), client, terminalStreamModeRead, nil, io.Discard,
		)
	}()
	deadline := time.Now().Add(time.Second)
	if err := server.WriteControl(
		websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.CloseGoingAway, "daemon shutdown"),
		deadline,
	); err != nil {
		t.Fatalf("WriteControl(close) error = %v", err)
	}
	select {
	case err := <-done:
		if !terminalReconnectableError(err) {
			t.Fatalf("stream error = %v, want reconnectable", err)
		}
	case <-time.After(time.Second):
		t.Fatal("client stream did not return after server close")
	}
}

func TestTerminalClientStreamShouldAdvanceOnlyWrittenSequence(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name        string
		initial     uint64
		attached    uint64
		outputSeq   uint64
		outputBytes int
		want        uint64
	}{
		{name: "live output", initial: 10, attached: 10, outputSeq: 10, outputBytes: 3, want: 13},
		{name: "truncated resync", initial: 5, attached: 20, outputSeq: 0, outputBytes: 30, want: 20},
		{name: "first part of a replay", initial: 0, attached: 20, outputSeq: 0, outputBytes: 8, want: 8},
	} {
		t.Run("Should advance "+testCase.name, func(t *testing.T) {
			t.Parallel()
			client, server := newTerminalClientTestPair(t)
			type result struct {
				seq uint64
				err error
			}
			done := make(chan result, 1)
			go func() {
				seq, err := runTerminalClientStreamWithInput(
					t.Context(), client, nil, io.Discard, testCase.initial, false,
				)
				done <- result{seq: seq, err: err}
			}()
			writeTerminalServerTestFrame(t, server, terminalwire.Frame{
				Op: terminalwire.ServerOpAttached,
				Payload: fmt.Appendf(nil, `{"seq":"%d","truncated":%t}`,
					testCase.attached, testCase.attached > testCase.initial),
			})
			writeTerminalServerTestFrame(t, server, terminalwire.Frame{
				Op: terminalwire.ServerOpOutput, Seq: testCase.outputSeq,
				Payload: bytes.Repeat([]byte("x"), testCase.outputBytes),
			})
			writeTerminalServerTestFrame(t, server, terminalwire.Frame{
				Op: terminalwire.ServerOpExit, Payload: []byte(`{}`),
			})
			select {
			case got := <-done:
				if got.err != nil || got.seq != testCase.want {
					t.Fatalf("stream result = %d/%v, want %d/nil", got.seq, got.err, testCase.want)
				}
			case <-time.After(time.Second):
				t.Fatal("client stream did not finish")
			}
		})
	}
}

func TestTerminalClientInputShouldSurviveConnectionReplacement(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	reader, writer := io.Pipe()
	t.Cleanup(func() {
		if err := reader.Close(); err != nil {
			t.Errorf("close input reader: %v", err)
		}
	})
	inputReads := terminalInputReads(ctx, reader)

	firstClient, firstServer := newTerminalClientTestPair(t)
	firstDone := make(chan error, 1)
	go func() {
		_, err := runTerminalClientStreamWithInput(ctx, firstClient, inputReads, io.Discard, 0, true)
		firstDone <- err
	}()
	if err := firstServer.WriteControl(
		websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.CloseGoingAway, "daemon shutdown"),
		time.Now().Add(time.Second),
	); err != nil {
		t.Fatalf("first WriteControl(close) error = %v", err)
	}
	if err := <-firstDone; !terminalReconnectableError(err) {
		t.Fatalf("first stream error = %v, want reconnectable", err)
	}

	secondClient, secondServer := newTerminalClientTestPair(t)
	secondDone := make(chan error, 1)
	go func() {
		_, err := runTerminalClientStreamWithInput(ctx, secondClient, inputReads, io.Discard, 0, true)
		secondDone <- err
	}()
	if _, err := writer.Write([]byte("continued")); err != nil {
		t.Fatalf("write replacement input: %v", err)
	}
	frame := readTerminalClientTestFrame(t, secondServer)
	if frame.Op != terminalwire.ClientOpInput || string(frame.Payload) != "continued" {
		t.Fatalf("replacement input frame = %#v", frame)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close replacement input: %v", err)
	}
	if frame := readTerminalClientTestFrame(t, secondServer); frame.Op != terminalwire.ClientOpDetach {
		t.Fatalf("replacement EOF opcode = %d, want DETACH", frame.Op)
	}
	select {
	case err := <-secondDone:
		if err != nil {
			t.Fatalf("second stream error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("second stream did not finish after EOF")
	}
}

type terminalClientTestUpgrade struct {
	conn *websocket.Conn
	err  error
}

type terminalFDTestReader struct {
	io.Reader
	fd uintptr
}

func (r terminalFDTestReader) Fd() uintptr { return r.fd }

func newTerminalClientWritePair(t *testing.T) (*websocket.Conn, *websocket.Conn, *terminalTestWriteConn) {
	t.Helper()
	var transport *terminalTestWriteConn
	dialer := *websocket.DefaultDialer
	dialer.NetDialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := (&net.Dialer{}).DialContext(ctx, network, address)
		if err != nil {
			return nil, err
		}
		transport = &terminalTestWriteConn{Conn: conn, closed: make(chan struct{})}
		return transport, nil
	}
	client, server := newTerminalClientTestPairWithDialer(t, &dialer)
	return client, server, transport
}

type terminalTestWriteConn struct {
	net.Conn
	afterWrite func()
	closed     chan struct{}
	closeOnce  sync.Once
}

func (c *terminalTestWriteConn) Write(payload []byte) (int, error) {
	count, err := c.Conn.Write(payload)
	if c.afterWrite != nil {
		c.afterWrite()
	}
	return count, err
}

func (c *terminalTestWriteConn) Close() error {
	c.closeOnce.Do(func() { close(c.closed) })
	return c.Conn.Close()
}

func newTerminalClientTestPair(t *testing.T) (*websocket.Conn, *websocket.Conn) {
	t.Helper()
	return newTerminalClientTestPairWithDialer(t, websocket.DefaultDialer)
}

func newTerminalClientTestPairWithDialer(t *testing.T, dialer *websocket.Dialer) (*websocket.Conn, *websocket.Conn) {
	t.Helper()
	upgraded := make(chan terminalClientTestUpgrade, 1)
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	httpServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		conn, err := upgrader.Upgrade(writer, request, nil)
		upgraded <- terminalClientTestUpgrade{conn: conn, err: err}
	}))
	t.Cleanup(httpServer.Close)
	target := "ws" + strings.TrimPrefix(httpServer.URL, terminalClientHTTPProtocol)
	client, response, err := dialer.Dial(target, nil)
	if response != nil && response.Body != nil {
		if closeErr := response.Body.Close(); closeErr != nil {
			t.Fatalf("close upgrade response: %v", closeErr)
		}
	}
	if err != nil {
		t.Fatalf("dial test WebSocket: %v", err)
	}
	result := <-upgraded
	if result.err != nil {
		t.Fatalf("upgrade test WebSocket: %v", result.err)
	}
	t.Cleanup(func() {
		closeTerminalClientTestSocket(t, client)
		closeTerminalClientTestSocket(t, result.conn)
	})
	return client, result.conn
}

func readTerminalClientTestFrame(t *testing.T, conn *websocket.Conn) terminalwire.Frame {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatalf("set test read deadline: %v", err)
	}
	messageType, payload, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read test client frame: %v", err)
	}
	if messageType != websocket.BinaryMessage {
		t.Fatalf("message type = %d, want binary", messageType)
	}
	frame, err := terminalwire.DecodeClient(payload)
	if err != nil {
		t.Fatalf("decode test client frame: %v", err)
	}
	return frame
}

func writeTerminalServerTestFrame(t *testing.T, conn *websocket.Conn, frame terminalwire.Frame) {
	t.Helper()
	payload, err := terminalwire.EncodeServer(frame)
	if err != nil {
		t.Fatalf("encode test server frame: %v", err)
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, payload); err != nil {
		t.Fatalf("write test server frame: %v", err)
	}
}

func closeTerminalClientTestSocket(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	if conn == nil {
		return
	}
	if err := conn.Close(); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
		t.Errorf("close test WebSocket: %v", err)
	}
}

func TestTerminalCLIStructuredFailureExitCodes(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name         string
		args         []string
		statusCode   int
		responseBody string
		wantExitCode int
		wantCode     string
	}{
		{
			name: "Should reject conflicting profile selectors with exit 1",
			args: []string{
				"terminal",
				"list",
				"--workspace",
				"ws-a",
				"--profile",
				"default",
				"--all-profiles",
				"-o",
				"json",
			},
			wantExitCode: 1,
			wantCode:     "profile_selection_conflict",
		},
		{
			name: "Should map invalid_cwd 422 to exit 78",
			args: []string{
				"terminal",
				"open",
				"--workspace",
				"ws-a",
				"--cwd",
				"services/gone",
				"--detach",
				"-o",
				"json",
			},
			statusCode:   http.StatusUnprocessableEntity,
			responseBody: `{"error":{"code":"invalid_cwd","message":"cwd does not exist"}}`,
			wantExitCode: 78,
			wantCode:     "invalid_cwd",
		},
		{
			name: "Should reject out-of-range yield with exit 1",
			args: []string{
				"terminal",
				"exec",
				"--workspace",
				"ws-a",
				"--yield",
				"100ms",
				"-o",
				"json",
				"--",
				"true",
			},
			wantExitCode: 1,
			wantCode:     "timeout_out_of_range",
		},
		{
			name:         "Should map terminal_not_found 404 to exit 69",
			args:         []string{"terminal", "get", "term-doesnotexist", "--workspace", "ws-a", "-o", "json"},
			statusCode:   http.StatusNotFound,
			responseBody: `{"error":{"code":"terminal_not_found","message":"terminal not found"}}`,
			wantExitCode: 69,
			wantCode:     "terminal_not_found",
		},
		{
			name:         "Should map recording_already_started 409 to exit 65",
			args:         []string{"terminal", "record", "start", "term-a", "--workspace", "ws-a", "-o", "json"},
			statusCode:   http.StatusConflict,
			responseBody: `{"error":{"code":"recording_already_started","message":"recording already started"}}`,
			wantExitCode: 65,
			wantCode:     "recording_already_started",
		},
		{
			name:         "Should map recording_not_active 409 to exit 65",
			args:         []string{"terminal", "record", "stop", "term-a", "--workspace", "ws-a", "-o", "json"},
			statusCode:   http.StatusConflict,
			responseBody: `{"error":{"code":"recording_not_active","message":"recording not active"}}`,
			wantExitCode: 65,
			wantCode:     "recording_not_active",
		},
		{
			name: "Should map terminal_exited 409 on signal to exit 65",
			args: []string{
				"terminal",
				"signal",
				"term-a",
				"--signal",
				"INT",
				"--workspace",
				"ws-a",
				"-o",
				"json",
			},
			statusCode:   http.StatusConflict,
			responseBody: `{"error":{"code":"terminal_exited","message":"terminal has exited"}}`,
			wantExitCode: 65,
			wantCode:     "terminal_exited",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			client := &daemonClient{
				target: LocalClientTarget("/tmp/compozy.sock"),
				httpClient: &http.Client{
					Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
						if req.Method == http.MethodGet && req.URL.Path == "/api/profiles" {
							return newHTTPResponse(
								http.StatusOK,
								`[{"id":"00000000000000000000000000","name":"default","status":"active"}]`,
							), nil
						}
						if req.Method == http.MethodGet && req.URL.Path == "/api/profiles/selection" {
							return newHTTPResponse(http.StatusOK, `[]`), nil
						}
						if req.Method == http.MethodGet && req.URL.Path == "/api/workspaces/ws-a" {
							return newHTTPResponse(
								http.StatusOK,
								`{"workspace":{"id":"ws-a","name":"ws-a","root_dir":"/tmp/ws-a"}}`,
							), nil
						}
						if testCase.statusCode == 0 {
							t.Fatalf("unexpected HTTP request %s %s", req.Method, req.URL.String())
						}
						return newHTTPResponse(testCase.statusCode, testCase.responseBody), nil
					}),
				},
			}
			exitCode, stdout, stderr := executeRootCommandWithExit(t, newTestDeps(t, client), testCase.args...)
			if exitCode != testCase.wantExitCode || stdout != "" {
				t.Fatalf(
					"exit/stdout = %d/%q, want %d/empty; stderr=%s",
					exitCode,
					stdout,
					testCase.wantExitCode,
					stderr,
				)
			}
			var envelope struct {
				Code  string `json:"code"`
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			if err := json.Unmarshal([]byte(stderr), &envelope); err != nil {
				t.Fatalf("json.Unmarshal(stderr) error = %v; stderr=%s", err, stderr)
			}
			gotCode := envelope.Code
			if gotCode == "" {
				gotCode = envelope.Error.Code
			}
			if gotCode != testCase.wantCode {
				t.Fatalf("structured error code = %q, want %q; stderr=%s", gotCode, testCase.wantCode, stderr)
			}
		})
	}
}

func TestTerminalStreamLanguage(t *testing.T) {
	t.Run("Should count hidden characters without changing the sequence", func(t *testing.T) {
		for _, item := range []struct {
			language string
			count    int
			want     string
		}{
			{"", 1, "hidden input · 1 characters"},
			{cliPortuguese, 1, "entrada oculta · 1 caractere"},
			{cliPortuguese, 1234, "entrada oculta · 1.234 caracteres"},
		} {
			t.Setenv("COMPOZY_LANG", item.language)
			var output bytes.Buffer
			var after uint64
			payload := fmt.Appendf(nil, "{\"seq\":\"40\",\"characters\":%d}", item.count)
			err := consumeTerminalRedactedInput(&output, payload, &after)
			if err != nil || after != 41 || output.String() != item.want {
				t.Fatalf("hidden input = %q, sequence %d, error %v", output.String(), after, err)
			}
		}
	})

	t.Run("Should leave preamble bytes intact and stop retries after a bad sequence", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		var output bytes.Buffer
		var after, attached uint64
		frame := []byte("{\"seq\":\"1234\",\"preamble\":\"active\"}")
		if err := consumeTerminalAttached(&output, frame, &after, &attached); err != nil ||
			output.String() != "active" || attached != 1234 {
			t.Fatalf("attached = %d, output %q, error %v", attached, output.String(), err)
		}
		err := consumeTerminalGap([]byte("{\"to_seq\":\"active\"}"), &after)
		assertErrorContains(t, err, "decode GAP to_seq")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "falha ao decodificar GAP to_seq") || terminalReconnectableError(err) {
			t.Fatalf("human gap error = %q", got)
		}
	})
}

func TestTerminalResponseLanguage(t *testing.T) {
	t.Run("Should keep signal values and response field names", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, err := terminalExecResultFromContract(contract.TerminalExecResponse{
			CommandID: "cmd-1", Signal: new(contract.TerminalSignal("active")),
		})
		assertErrorContains(t, err, "unsupported signal \"active\"")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "sinal incompatível: \"active\"") {
			t.Fatalf("signal error = %q", got)
		}
		_, err = terminalExecResultFromContract(contract.TerminalExecResponse{CommandID: "cmd-1", StillRunning: true})
		got, ok = renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "não contém terminal_id") {
			t.Fatalf("running command error = %q", got)
		}
	})

	t.Run("Should retain invalid envelope identity and the frame type", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		err := terminalStreamFrameError([]byte("{}"))
		assertErrorContains(t, err, "decode terminal stream ERROR frame: terminal error envelope is invalid")
		got, ok := renderHumanExecutionError(err)
		if !ok || !errors.Is(err, errInvalidTerminalErrorEnvelope) || terminalReconnectableError(err) ||
			!strings.Contains(
				got,
				"frame ERROR do terminal (stream): o formato da resposta de erro do terminal é inválido",
			) {
			t.Fatalf("frame error = %q", got)
		}
	})
}

func TestTerminalInputLanguage(t *testing.T) {
	t.Run("Should keep the invalid environment entry in the original error and JSON", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, err := terminalEnvironment([]string{"active"})
		assertErrorContains(t, err, "invalid --env \"active\"; expected K=V")
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "valor inválido para --env: \"active\". Use K=V") {
			t.Fatalf("environment error = %q", got)
		}
		data, ok := marshalStructuredExecutionError([]string{"terminal", "exec", "-o", "json"}, err)
		var payload contract.TerminalErrorResponse
		if !ok || json.Unmarshal(data, &payload) != nil || payload.Error.Message != err.Error() ||
			payload.Error.Code != terminalTransportCodeInvalidRequest {
			t.Fatalf("environment JSON = %s", data)
		}
	})

	t.Run("Should retain the terminal ID and request flag on selection failures", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, err := selectTerminalRequestID("active", nil)
		got, ok := renderHumanExecutionError(err)
		if !ok || !errors.Is(err, terminalpkg.ErrInputNotFound) ||
			!strings.Contains(got, "não há solicitações de entrada pendentes no terminal active") {
			t.Fatalf("empty selection = %q", got)
		}
		_, err = selectTerminalRequestID("active", []terminalpkg.PendingInputRequest{{ID: "1"}, {ID: "2"}})
		assertErrorContains(t, err, "terminal active has multiple pending input requests")
		got, ok = renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, "terminal active tem várias") || !strings.HasSuffix(got, "com --request") {
			t.Fatalf("ambiguous selection = %q", got)
		}
	})
}
