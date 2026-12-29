package acp

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"
)

func BenchmarkRuntimeACPIngestAgentMessageBurst(b *testing.B) {
	const chunks = 64
	gate := NewIngestGate(1, 0)
	chunk := AgentEvent{
		Type:      EventTypeAgentMessage,
		SessionID: "session",
		TurnID:    "turn",
		Text:      "delta",
		Raw: json.RawMessage(
			`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"delta"},"messageId":"message"}`,
		),
	}
	b.ReportAllocs()
	b.SetBytes(int64(chunks * len(chunk.Text)))
	for b.Loop() {
		for range chunks {
			if err := gate.Admit(chunk); err != nil {
				b.Fatal(err)
			}
		}
		event, err := gate.Next(b.Context())
		if err != nil || len(event.Text) != chunks*len(chunk.Text) {
			b.Fatalf("burst delivered %d bytes, %v", len(event.Text), err)
		}
	}
}

// Compare the SDK and the harness on identical wire bytes after the session route is known.
func BenchmarkRuntimeACPDecode(b *testing.B) {
	for _, payload := range []struct{ name, fields string }{
		{"Text", `"messageId":"m","content":{"type":"text","text":"a short text fragment"}`},
		{"Extended", `"_meta":{"source":"agent"},"content":{"type":"text","text":"an extended fragment"}`},
	} {
		params := json.RawMessage(
			`{"sessionId":"s","update":{"sessionUpdate":"agent_message_chunk",` + payload.fields + `}}`,
		)
		var raw wireSessionNotification
		if err := json.Unmarshal(params, &raw); err != nil {
			b.Fatal(err)
		}
		b.Run(payload.name+"/SDK", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				var decoded acpsdk.SessionNotification
				if err := json.Unmarshal(params, &decoded); err != nil || decoded.Update.AgentMessageChunk == nil {
					b.Fatalf("SDK failed to decode the text: %v", err)
				}
			}
		})
		b.Run(payload.name+"/Harness", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				update := boundSessionUpdate{params: params, raw: raw, kind: sessionUpdateAgentMessage}
				if got, err := update.decode(); err != nil || got.Update.AgentMessageChunk == nil {
					b.Fatalf("harness failed to decode the text: %v", err)
				}
			}
		})
	}
}

type runtimeACPStream struct {
	handle  *fakeHandle
	active  *activePromptState
	id      string
	payload []byte
	want    string
}

func newRuntimeACPStream(b *testing.B, driver *Driver, index int) runtimeACPStream {
	b.Helper()
	const chunks = 32
	id := fmt.Sprintf("session-%d", index)
	proc := &AgentProcess{SessionID: id}
	proc.bindSessionRoute(acpsdk.SessionId(id))
	handle := newFakeHandle("")
	active, err := proc.beginPrompt(b.Context(), id, chunks)
	if err != nil {
		b.Fatal(err)
	}
	driver.configureAgentConnection(proc, handle, nil)
	b.Cleanup(func() {
		if err := handle.finish(); err != nil {
			b.Error(err)
		}
		<-proc.conn.Done()
		proc.endPrompt(active)
		active.abandonForwarder()
		<-active.forwardDone
	})
	var payload, want strings.Builder
	for n := range chunks {
		delta := fmt.Sprintf("%d/%d ", index, n)
		// Both writes target strings.Builder, which always returns a nil error.
		want.WriteString(delta)
		fmt.Fprintf(&payload, `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":%q,`+
			`"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":%q}}}}`+"\n", id, delta)
	}
	return runtimeACPStream{handle, active, id, []byte(payload.String()), want.String()}
}

func (s *runtimeACPStream) drain(b *testing.B, deadline <-chan time.Time) {
	for remaining := s.want; remaining != ""; {
		select {
		case event := <-s.active.events:
			if event.SessionID != s.id || event.TurnID != s.id || event.Type != EventTypeAgentMessage ||
				event.Text == "" || !strings.HasPrefix(remaining, event.Text) {
				b.Fatalf("out-of-order delivery on %s: %#v", s.id, event)
			}
			remaining = remaining[len(event.Text):]
		case <-deadline:
			b.Fatalf("missing bytes on %s: %d", s.id, len(remaining))
		}
	}
}

// Each stream has its own SDK reader, session route, active turn and ingest consumer.
func BenchmarkRuntimeACPStreams(b *testing.B) {
	for _, count := range []int{1, 10, 20, 50} {
		b.Run(fmt.Sprintf("Active%d", count), func(b *testing.B) {
			driver := New(WithLogger(testDiscardLogger()))
			streams := make([]runtimeACPStream, count)
			for i := range streams {
				streams[i] = newRuntimeACPStream(b, driver, i)
			}
			b.ReportAllocs()
			for b.Loop() {
				for _, s := range streams {
					if _, err := s.handle.stdoutWriter.Write(s.payload); err != nil {
						b.Fatal(err)
					}
				}
				deadline := time.NewTimer(5 * time.Second)
				for i := range streams {
					streams[i].drain(b, deadline.C)
				}
				deadline.Stop()
			}
		})
	}
}

func BenchmarkRuntimeACPToolFrame(b *testing.B) {
	data := strings.Repeat("x", 5<<20)
	line := []byte(
		`{"jsonrpc":"2.0","params":{"sessionId":"s","update":{"toolCallId":"tool","status":"completed","sessionUpdate":"tool_call_update","rawOutput":"` + data + `","content":[{"type":"text","text":"` + data + `"}]}},"method":"session/update"}`,
	)
	b.ReportAllocs()
	b.SetBytes(int64(len(line)))
	for b.Loop() {
		if head := readFrameHead(line); head.method != acpsdk.ClientMethodSessionUpdate || head.id != nil {
			b.Fatal("lost the notification header")
		}
		if trimmed := trimToolUpdate(line); len(trimmed) < len(data) || len(trimmed) >= maxTrimmedUpdateBytes {
			b.Fatal("incorrect tool frame size")
		}
	}
}
