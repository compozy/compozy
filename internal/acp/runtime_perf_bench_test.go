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
		Type: EventTypeAgentMessage, SessionID: "session", TurnID: "turn", Text: "delta",
		Raw: json.RawMessage(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"delta"},"messageId":"message"}`),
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

// Each stream has its own SDK reader, session route, active turn and ingest consumer.
func BenchmarkRuntimeACPStreams(b *testing.B) {
	for _, count := range []int{10, 20, 50} {
		b.Run(fmt.Sprintf("Active%d", count), func(b *testing.B) {
			const chunks = 32
			type stream struct {
				handle  *fakeHandle
				active  *activePromptState
				id      string
				payload []byte
				want    string
			}
			driver := New(WithLogger(testDiscardLogger()))
			streams := make([]stream, count)
			for i := range streams {
				id := fmt.Sprintf("session-%d", i)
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
					delta := fmt.Sprintf("%d/%d ", i, n)
					want.WriteString(delta)
					fmt.Fprintf(&payload, `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":%q,"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":%q}}}}`+"\n", id, delta)
				}
				streams[i] = stream{handle, active, id, []byte(payload.String()), want.String()}
			}
			b.ReportAllocs()
			for b.Loop() {
				for _, s := range streams {
					if _, err := s.handle.stdoutWriter.Write(s.payload); err != nil {
						b.Fatal(err)
					}
				}
				deadline := time.NewTimer(5 * time.Second)
				for _, s := range streams {
					remaining := s.want
					for remaining != "" {
						select {
						case event := <-s.active.events:
							if event.SessionID != s.id || event.TurnID != s.id || event.Type != EventTypeAgentMessage ||
								event.Text == "" || !strings.HasPrefix(remaining, event.Text) {
								b.Fatalf("out-of-order delivery on %s: %#v", s.id, event)
							}
							remaining = remaining[len(event.Text):]
						case <-deadline.C:
							b.Fatalf("missing bytes on %s: %d", s.id, len(remaining))
						}
					}
				}
				deadline.Stop()
			}
		})
	}
}

func BenchmarkRuntimeACPToolFrame(b *testing.B) {
	data := strings.Repeat("x", 5<<20)
	line := []byte(`{"jsonrpc":"2.0","params":{"sessionId":"s","update":{"toolCallId":"tool","status":"completed","sessionUpdate":"tool_call_update","rawOutput":"` + data + `","content":[{"type":"text","text":"` + data + `"}]}},"method":"session/update"}`)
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
