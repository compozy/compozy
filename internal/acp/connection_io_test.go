package acp

import (
	"bufio"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/testutil"
)

// recordedInputHandle is a process whose input the test can read.
type recordedInputHandle struct {
	*fakeHandle
	input lockedBuffer
}

func (h *recordedInputHandle) Stdin() io.WriteCloser {
	return struct {
		io.Writer
		io.Closer
	}{&h.input, io.NopCloser(nil)}
}

func (h *recordedInputHandle) send(t *testing.T, message string) {
	t.Helper()
	if _, err := io.WriteString(h.stdoutWriter, message+"\n"); err != nil {
		t.Fatalf("write agent message: %v", err)
	}
}

type invalidAgentOutput int

func (n invalidAgentOutput) Read([]byte) (int, error) { return int(n), nil }

// Owner: the boundary between an agent and the ACP SDK. The SDK ends its connection at a line above
// 10 MiB, and a session that loads its history meets the same line again.
func TestAgentConnectionSurvivesAnOversizedMessage(t *testing.T) {
	t.Parallel()

	connect := func(t *testing.T) (*AgentProcess, *recordedInputHandle) {
		t.Helper()
		proc := newDirectProcess(t, compozyconfig.PermissionModeApproveAll)
		handle := &recordedInputHandle{fakeHandle: newFakeHandle(proc.Cwd)}
		t.Cleanup(func() {
			if err := handle.finish(); err != nil {
				t.Error(err)
			}
		})
		New(WithLogger(testDiscardLogger())).configureAgentConnection(proc, handle, nil)
		return proc, handle
	}

	t.Run("Should preserve terminal errors and reject invalid read counts", func(t *testing.T) {
		t.Parallel()
		ready := make(chan struct{})
		close(ready)
		for _, tc := range []struct {
			source io.Reader
			want   error
		}{
			{invalidAgentOutput(-1), bufio.ErrBadReadCount},
			{invalidAgentOutput(frameReadBytes + 1), bufio.ErrBadReadCount},
			{iotest.ErrReader(bufio.ErrBufferFull), bufio.ErrBufferFull},
		} {
			reader := newAgentFrameReader(tc.source, io.Discard, ready, testDiscardLogger())
			if line, err := reader.ReadACPFrame(); len(line) != 0 || !errors.Is(err, tc.want) {
				t.Fatalf("invalid source returned %d bytes, %v, want %v", len(line), err, tc.want)
			}
		}
	})

	t.Run(
		"Should lend complete frames after a dropped notification and return the final unterminated reply",
		func(t *testing.T) {
			t.Parallel()
			ready := make(chan struct{})
			close(ready)
			drop := `{"method":"ignored","params":"` + strings.Repeat("x", maxConnectionFrameBytes) + `"}` + "\n"
			want := `{"id":2,"result":"` + strings.Repeat("y", frameReadBytes+8) + `"}`
			reader := newAgentFrameReader(strings.NewReader(drop+want), io.Discard, ready, testDiscardLogger())
			frame, err := reader.ReadACPFrame()
			if !errors.Is(err, io.EOF) || string(frame) != want || reader.frame != nil {
				t.Fatalf("borrowed %d bytes, error %v, retained %d bytes", len(frame), err, len(reader.frame))
			}
		},
	)

	t.Run("Should preserve late identifiers and partial headers", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct{ line, id, method string }{
			{`{"params":[{"id":7}],"id":9007199254740993,"method":"fs/read_text_file"}`, "9007199254740993", "fs/read_text_file"},
			{`{"method":"session/update","id":null,"params":{"update":`, "", "session/update"},
			{`{"id":"a\\b","method":"fs/write_text_file","params":"partial`, `"a\\b"`, "fs/write_text_file"},
			{`{"params":{"id":1},"result":false}`, "", ""},
		} {
			line := []byte(tc.line)
			head := readFrameHead(line)
			clear(line)
			if string(head.id) != tc.id || head.method != tc.method {
				t.Fatalf("header for %s = %s, %s", tc.line, head.id, head.method)
			}
		}
	})

	t.Run("Should preserve raw metadata during tool result reduction", func(t *testing.T) {
		t.Parallel()
		line := []byte(`{"params": {"update": {"toolCallId": "a", "status": "completed", "rawOutput": "drop",` +
			` "content": ["ação"], "_meta": {"counter": 9007199254740993}}, "sessionId": "s", "extra": true},` +
			` "method":"session/update", "jsonrpc":"2.0"}`)
		got := string(trimToolUpdate(line))
		const want = `{"jsonrpc":"2.0","method":"session/update","params":{"extra":true,"sessionId":"s",` +
			`"update":{"_meta":{"counter":9007199254740993},"content":["ação"],"status":"completed","toolCallId":"a"}}}` + "\n"
		if got != want {
			t.Fatalf("reduced tool result = %s, want %s", got, want)
		}
		if trimToolUpdate(append(line, 'x')) != nil || trimToolUpdate(line[:len(line)-1]) != nil {
			t.Fatal("accepted an invalid frame")
		}
	})

	t.Run("Should trim a nine MiB tool update before admission and preserve unrelated replies", func(t *testing.T) {
		t.Parallel()
		raw := strings.Repeat("x", 9<<20)
		update := `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s","update":{"sessionUpdate":"tool_call_update","toolCallId":"large","status":"completed","rawOutput":"` + raw + `"}}}` + "\n"
		reply := `{"jsonrpc":"2.0","id":2,"result":"` + raw + `"}` + "\n"
		ready := make(chan struct{})
		close(ready)
		reader := newAgentFrameReader(strings.NewReader(update+reply), io.Discard, ready, testDiscardLogger())
		data, err := io.ReadAll(reader)
		if err != nil {
			t.Fatal(err)
		}
		first, second, ok := strings.Cut(string(data), "\n")
		if !ok || len(first) > defaultIngestMaxBytes || !strings.Contains(first, `"status":"completed"`) ||
			strings.Contains(first, "rawOutput") ||
			second != reply ||
			cap(reader.frame) != 0 {
			t.Fatalf("update bytes=%d reply bytes=%d retained=%d", len(first), len(second), cap(reader.frame))
		}
	})

	t.Run("Should trim a tool result, refuse a request and drop a longer message", func(t *testing.T) {
		t.Parallel()

		proc, handle := connect(t)
		active := beginACPTestRun(t, proc, "turn-oversized")
		image := strings.Repeat("A", 6<<20)
		const update = `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"sess-direct","update":`
		handle.send(t, update+
			`{"sessionUpdate":"tool_call","toolCallId":"image","title":"Take a screenshot","status":"pending"}}}`)
		handle.send(t, update+`{"sessionUpdate":"tool_call_update","toolCallId":"image","status":"completed",`+
			`"content":[{"type":"content","content":{"type":"image","mimeType":"image/png","data":"`+image+`"}}],`+
			`"rawOutput":{"result":"`+image+`"}}}}`)
		handle.send(t, `{"jsonrpc":"2.0","id":41,"method":"fs/write_text_file","params":{"sessionId":"sess-direct",`+
			`"path":"/tmp/large.txt","content":"`+image+image+`"}}`)
		handle.send(t, update+`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"`+
			strings.Repeat("B", maxHeldFrameBytes)+`"}}}}`)
		handle.send(t, update+
			`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"still connected"}}}}`)

		sawTool := false
		timeout := time.After(testutil.Scaled(t, 20*time.Second))
		for connected := false; !connected; {
			select {
			case event := <-active.events:
				sawTool = sawTool || (event.Type == EventTypeToolResult && event.ToolCallID == "image")
				if event.Type == EventTypeAgentMessage {
					if event.Text != "still connected" {
						t.Fatalf("message has %d bytes, want only the short one", len(event.Text))
					}
					connected = true
				}
			case <-proc.conn.Done():
				t.Fatal("the connection ended at an oversized message")
			case <-timeout:
				t.Fatal("timed out waiting for the message after the oversized ones")
			}
		}
		if !sawTool {
			t.Fatal("the tool result vanished, want its status without the raw copy")
		}
		testutil.Eventually(t, "the refusal of the oversized request", 10*time.Second, func() bool {
			input := handle.input.String()
			return strings.Contains(input, `"id":41,"error"`) && strings.Contains(input, "The limit is 10485760 bytes")
		})
	})

	t.Run("Should fail only the request with an oversized answer", func(t *testing.T) {
		t.Parallel()

		proc, handle := connect(t)
		request := func(id, answer string) (map[string]any, error) {
			t.Helper()
			ctx, cancel := context.WithTimeout(t.Context(), testutil.Scaled(t, 20*time.Second))
			defer cancel()
			type outcome struct {
				result map[string]any
				err    error
			}
			answered := make(chan outcome, 1)
			go func() {
				result, err := acpsdk.SendRequest[map[string]any](proc.conn, ctx, "test/request", nil)
				answered <- outcome{result: result, err: err}
			}()
			testutil.Eventually(t, "the request on the input of the agent", 10*time.Second, func() bool {
				return strings.Contains(handle.input.String(), `"id":`+id)
			})
			handle.send(t, `{"jsonrpc":"2.0","id":`+id+`,"result":{"text":"`+answer+`"}}`)
			got := <-answered
			return got.result, got.err
		}
		if _, err := request("1", strings.Repeat("A", maxConnectionFrameBytes)); err == nil ||
			!strings.Contains(err.Error(), "The limit is 10485760 bytes") {
			t.Fatalf("oversized answer error = %v, want the size limit", err)
		}
		result, err := request("2", "short")
		if err != nil || result["text"] != "short" {
			t.Fatalf("next answer = %v, %v, want the short text", result, err)
		}
	})
}

// Owner: the same boundary for the input of the agent. The SDK writes under one lock without a context.
func TestAgentInputWriterOutlivesAnAgentThatStopsReading(t *testing.T) {
	t.Parallel()

	t.Run("Should keep the order and never cut a message", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			reader, writer := io.Pipe()
			input := &agentInputWriter{out: writer}
			started := time.Now()
			for _, message := range []string{"prompt\n", "cancel\n"} {
				if _, err := input.Write([]byte(message)); err != nil {
					t.Fatalf("Write(%q) error = %v", message, err)
				}
			}
			if waited := time.Since(started); waited > outboundFailureWait {
				t.Fatalf("writes took %s, want at most one wait of %s", waited, outboundFailureWait)
			}
			got := make([]byte, len("prompt\ncancel\n"))
			if _, err := io.ReadFull(reader, got); err != nil || string(got) != "prompt\ncancel\n" {
				t.Fatalf("agent input = %q, %v", got, err)
			}
			synctest.Wait()
			if err := reader.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := input.Write([]byte("late\n")); !errors.Is(err, io.ErrClosedPipe) {
				t.Fatalf("Write() after the agent closed its input = %v, want io.ErrClosedPipe", err)
			}
		})
	})

	t.Run("Should refuse more messages when the queue is full", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			reader, writer := io.Pipe()
			input := &agentInputWriter{out: writer}
			var err error
			for range 2 * maxPendingOutboundFrames {
				if _, err = input.Write([]byte("x\n")); err != nil {
					break
				}
			}
			if !errors.Is(err, errAgentInputStalled) {
				t.Fatalf("Write() error = %v, want errAgentInputStalled", err)
			}
			if err := reader.Close(); err != nil {
				t.Fatal(err)
			}
		})
	})
}
