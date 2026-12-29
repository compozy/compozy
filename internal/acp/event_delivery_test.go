package acp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/store"
)

func TestIngestGate(t *testing.T) {
	t.Parallel()
	t.Run("Should finish the producer while the consumer remains gated", func(t *testing.T) {
		t.Parallel()
		gate := NewIngestGate(4, 1<<20)
		produced := make(chan error, 1)
		go func() {
			for range 10000 {
				if err := gate.Admit(AgentEvent{Type: EventTypeAgentMessage, TurnID: "turn", Text: "x"}); err != nil {
					produced <- err
					return
				}
			}
			produced <- nil
		}()
		// No Next call is possible before the producer reaches this checkpoint.
		if err := <-produced; err != nil {
			t.Fatal(err)
		}
		if stats := gate.Stats(); stats.Depth != 3 || stats.Coalesced != 9997 {
			t.Fatalf("gated stats = %#v", stats)
		}
		gate.Close(nil)
		var text strings.Builder
		for range 3 {
			event, err := gate.Next(t.Context())
			if err != nil || len(event.Text) > 4096 {
				t.Fatalf("bounded text event = %#v, %v", event, err)
			}
			text.WriteString(event.Text)
		}
		if text.String() != strings.Repeat("x", 10000) {
			t.Fatalf("lossless text bytes = %d", text.Len())
		}
		if _, err := gate.Next(t.Context()); !errors.Is(err, io.EOF) {
			t.Fatalf("drained gate = %v, want EOF", err)
		}
	})
	t.Run("Should preserve text metadata and semantic boundaries", func(t *testing.T) {
		t.Parallel()
		gate := NewIngestGate(16, 1<<20)
		text := func(value string) AgentEvent {
			return AgentEvent{
				Type:   EventTypeAgentMessage,
				TurnID: "turn-a",
				Text:   value,
				Raw: json.RawMessage(
					`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"` + value + `"},"_meta":{"entry":"a"}}`,
				),
			}
		}
		for _, event := range []AgentEvent{
			text("one"), text("two"),
			{Type: EventTypeToolCall, TurnID: "turn-a", ToolCallID: "tool"},
			text("three"),
			{Type: EventTypeThought, TurnID: "turn-a", Text: "thought"},
			{Type: EventTypeAgentMessage, TurnID: "turn-b", Text: "other turn"},
			(AgentEvent{Type: EventTypeAgentMessage, TurnID: "turn-b", Text: "other entry"}).WithMessageID("new"),
		} {
			if err := gate.Admit(event); err != nil {
				t.Fatal(err)
			}
		}
		gate.Close(nil)
		for index, want := range []string{"onetwo", "", "three", "thought", "other turn", "other entry"} {
			event, err := gate.Next(t.Context())
			if err != nil || event.Text != want {
				t.Fatalf("event %d = %#v, %v; want %q", index, event, err, want)
			}
			if index == 0 && (!strings.Contains(string(event.Raw), `"text":"onetwo"`) ||
				!strings.Contains(string(event.Raw), `"entry":"a"`)) {
				t.Fatalf("coalesced raw payload = %s", event.Raw)
			}
			if index == 1 && event.Type != EventTypeToolCall {
				t.Fatalf("tool boundary = %#v", event)
			}
		}
	})
	t.Run("Should preserve exact provider IDs and merge only equivalent metadata", func(t *testing.T) {
		t.Parallel()
		gate := NewIngestGate(8, 1<<20)
		for _, chunk := range []struct {
			text string
			raw  string
		}{
			{"one", `{"content":{"type":"text","text":"one","tags":[1]},"_meta":{"id":9007199254740993,"key":"a"}}`},
			{"two", `{"_meta":{"key":"a","id":9007199254740993},"content":{"tags":[1],"text":"two","type":"text"}}`},
			{"three", `{"content":{"type":"text","text":"three","tags":[1]},"_meta":{"id":9007199254740993,"key":"a"}}`},
			{"four", `{"content":{"type":"text","text":"four","tags":[1]},"_meta":{"id":9007199254740992,"key":"a"}}`},
			{"five", `{"content":{"type":"text","text":"five","tags":[2]},"_meta":{"id":9007199254740992,"key":"a"}}`},
		} {
			event := AgentEvent{Type: EventTypeThought, Text: chunk.text, Raw: json.RawMessage(chunk.raw)}
			if err := gate.Admit(event.WithMessageID("same")); err != nil {
				t.Fatal(err)
			}
		}
		gate.Close(nil)
		if stats := gate.Stats(); stats.Depth != 3 || stats.Coalesced != 2 {
			t.Fatalf("thought boundaries = %+v", stats)
		}
		for i, text := range []string{"onetwothree", "four", "five"} {
			event, err := gate.Next(t.Context())
			if err != nil || event.Text != text || event.MessageIDValue() != "same" {
				t.Fatalf("thought %d = %#v, %v", i, event, err)
			}
			var frame struct {
				Meta    struct{ ID int64 } `json:"_meta"`
				Content struct {
					Text string
					Tags []int
				}
			}
			if err := json.Unmarshal(event.Raw, &frame); err != nil {
				t.Fatal(err)
			}
			wantID := []int64{9007199254740993, 9007199254740992, 9007199254740992}[i]
			if frame.Meta.ID != wantID || frame.Content.Text != text || len(frame.Content.Tags) != 1 ||
				frame.Content.Tags[0] != []int{1, 1, 2}[i] {
				t.Fatalf("thought %d raw content = %s", i, event.Raw)
			}
		}
	})
	invalidFrames := []string{
		`{"content":`,
		`{"content":{"type":"text","text":"another"}}`,
		`{"content":{"type":"image","text":"x"}}`,
		`{"content":{"type":"text","text":"old","text":"x"}}`,
	}
	assertSeparate := func(t *testing.T, rawX, rawY string) {
		t.Helper()
		gate := NewIngestGate(2, 4096)
		first := AgentEvent{Type: EventTypeAgentMessage, Text: "x", Raw: json.RawMessage(rawX)}
		second := AgentEvent{Type: EventTypeAgentMessage, Text: "y"}
		if rawY != "" {
			second.Raw = json.RawMessage(rawY)
		}
		if err := gate.Admit(first); err != nil {
			t.Fatal(err)
		}
		if err := gate.Admit(second); err != nil {
			t.Fatal(err)
		}
		gate.Close(nil)
		got, err := gate.Next(t.Context())
		if err != nil || got.Type != first.Type || got.Text != first.Text || string(got.Raw) != rawX {
			t.Fatalf("first frame = %#v, %v, want %s", got, err, rawX)
		}
		got, err = gate.Next(t.Context())
		if err != nil || got.Type != second.Type || got.Text != second.Text || string(got.Raw) != rawY ||
			(rawY == "" && got.Raw != nil) {
			t.Fatalf("second frame after %s = %#v, %v, want %s", rawX, got, err, rawY)
		}
	}
	t.Run("Should separate invalid or mismatched content from a valid text frame", func(t *testing.T) {
		t.Parallel()
		for _, raw := range invalidFrames {
			assertSeparate(t, raw, `{"content":{"type":"text","text":"y"}}`)
		}
	})
	t.Run("Should separate raw frames from plain text", func(t *testing.T) {
		t.Parallel()
		for _, raw := range invalidFrames {
			assertSeparate(t, raw, "")
		}
		assertSeparate(t, `{"content":{"type":"text","text":"x"}}`, "")
	})
	t.Run("Should charge every accepted text byte through the final merge", func(t *testing.T) {
		t.Parallel()
		first := AgentEvent{Type: EventTypeAgentMessage, Text: "a"}
		budget := ingestEventBytes(first) + len("é!")
		gate := NewIngestGate(1, budget)
		for _, text := range []string{"a", "", "é", "!"} {
			if err := gate.Admit(AgentEvent{Type: EventTypeAgentMessage, Text: text}); err != nil {
				t.Fatal(err)
			}
		}
		if err := gate.Admit(first); !errors.Is(err, ErrIngestSaturated) {
			t.Fatalf("over-budget admission = %v", err)
		}
		if stats := gate.Stats(); stats.Bytes != budget || stats.Coalesced != 3 {
			t.Fatalf("charged text = %+v", stats)
		}
		gate.Close(nil)
		event, err := gate.Next(t.Context())
		if err != nil || event.Text != "aé!" || gate.Stats().Bytes != 0 {
			t.Fatalf("drained text = %#v, %v, stats = %+v", event, err, gate.Stats())
		}
	})
	t.Run("Should refuse saturation and drain every accepted semantic event before the failure", func(t *testing.T) {
		t.Parallel()
		gate := NewIngestGate(2, 4096)
		for _, id := range []string{"one", "two"} {
			if err := gate.Admit(AgentEvent{Type: EventTypeToolCall, ToolCallID: id}); err != nil {
				t.Fatal(err)
			}
		}
		if err := gate.Admit(AgentEvent{Type: EventTypePermission}); !errors.Is(err, ErrIngestSaturated) {
			t.Fatalf("full gate = %v", err)
		}
		gate.Close(ErrIngestSaturated)
		gate.Close(context.Canceled)
		for _, want := range []string{"one", "two"} {
			event, err := gate.Next(t.Context())
			if err != nil || event.ToolCallID != want {
				t.Fatalf("accepted semantic event = %#v, %v", event, err)
			}
		}
		if _, err := gate.Next(t.Context()); !errors.Is(err, ErrIngestSaturated) {
			t.Fatalf("terminal ingestion error = %v", err)
		}
		if err := gate.Admit(AgentEvent{}); !errors.Is(err, ErrIngestClosed) {
			t.Fatalf("admission after close = %v", err)
		}
	})
	// Invariant: structured native task prose is charged against the byte budget while the consumer is gated.
	t.Run("Should charge native task payload bytes against the gated budget", func(t *testing.T) {
		t.Parallel()
		gate := NewIngestGate(16, 64<<10)
		task := AgentEvent{Type: EventTypeNativeTask, TurnID: "turn", ToolCallID: "toolu_agent"}.WithNativeTask(
			&NativeTaskObservation{
				Kind: NativeTaskKindState, TaskID: "agent-a", ToolCallID: "toolu_agent",
				Status: NativeTaskStatusCompleted, Summary: new(strings.Repeat("s", 40<<10)),
			},
		)
		if err := gate.Admit(task); err != nil {
			t.Fatal(err)
		}
		if err := gate.Admit(task); !errors.Is(err, ErrIngestSaturated) {
			t.Fatalf("second large native task = %v, want saturation", err)
		}
		if stats := gate.Stats(); stats.Depth != 1 {
			t.Fatalf("gated stats = %#v", stats)
		}
	})
	t.Run("Should wake every waiting consumer with the closing error", func(t *testing.T) {
		t.Parallel()
		gate := NewIngestGate(2, 4096)
		results := make(chan error, 4)
		for range 4 {
			go func() { _, err := gate.Next(t.Context()); results <- err }()
		}
		gate.Close(ErrIngestSaturated)
		for range 4 {
			if err := <-results; !errors.Is(err, ErrIngestSaturated) {
				t.Fatalf("closed waiter = %v", err)
			}
		}
	})

	t.Run("Should serialize concurrent close and admission without losing accepted bytes", func(t *testing.T) {
		t.Parallel()
		gate := NewIngestGate(4, 1<<20)
		var accepted atomic.Int64
		var workers sync.WaitGroup
		for range 4 {
			workers.Go(func() {
				for range 1000 {
					err := gate.Admit(AgentEvent{Type: EventTypeAgentMessage, Text: "x"})
					if errors.Is(err, ErrIngestClosed) {
						return
					}
					if err != nil {
						t.Errorf("concurrent admission: %v", err)
						return
					}
					accepted.Add(1)
				}
			})
		}
		gate.Close(nil)
		workers.Wait()
		var text strings.Builder
		for {
			event, err := gate.Next(t.Context())
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			text.WriteString(event.Text)
		}
		if int64(text.Len()) != accepted.Load() {
			t.Fatalf("delivered bytes = %d, accepted = %d", text.Len(), accepted.Load())
		}
	})
}

func TestPromptIngestSaturation(t *testing.T) {
	t.Parallel()
	t.Run("Should emit transport failure after all accepted events and cancel the RPC", func(t *testing.T) {
		t.Parallel()
		canceled := make(chan struct{})
		active := &activePromptState{
			turnID: "turn-saturated", ingest: NewIngestGate(2, 4096), events: make(chan AgentEvent),
			cancel: func() { close(canceled) },
		}
		for _, id := range []string{"first", "second", "refused"} {
			active.sendEventLocked(AgentEvent{Type: EventTypeToolCall, ToolCallID: id})
		}
		<-canceled
		proc := &AgentProcess{SessionID: "session"}
		go proc.forwardIngestEvents(context.WithoutCancel(t.Context()), active)
		for _, id := range []string{"first", "second"} {
			if event := <-active.events; event.ToolCallID != id {
				t.Fatalf("accepted event = %#v", event)
			}
		}
		failure := <-active.events
		if failure.Type != EventTypeError || failure.Failure == nil || failure.Failure.Kind != store.FailureTransport ||
			failure.TurnID != active.turnID || !strings.Contains(failure.Error, ErrIngestSaturated.Error()) {
			t.Fatalf("saturation terminal = %#v", failure)
		}
		if _, ok := <-active.events; ok {
			t.Fatal("saturated prompt remains open")
		}
	})
	// Invariant: provider task fields are bounded before admission, and a cut summary keeps its provenance.
	t.Run("Should bound native task fields before admission and record summary truncation", func(t *testing.T) {
		t.Parallel()
		proc := &AgentProcess{}
		proc.claudeTasks.enabled.Store(true)
		proc.bindSessionRoute("sess-claude")
		active, err := proc.beginPrompt(t.Context(), "turn-native", 4)
		if err != nil {
			t.Fatal(err)
		}
		defer proc.endPrompt(active)
		summary, err := json.Marshal("a" + strings.Repeat("é", NativeTaskSummaryMaxBytes/2+8))
		if err != nil {
			t.Fatal(err)
		}
		description := strings.Repeat("d", NativeTaskTextMaxBytes+1)
		for _, message := range []string{
			`{"type":"system","subtype":"task_started","task_id":"big","tool_use_id":"toolu_big","subagent_type":"Explore"}`,
			`{"type":"system","subtype":"task_progress","task_id":"big","tool_use_id":"toolu_big","subagent_type":"Explore","description":"` +
				description + `","summary":` + string(summary) + `}`,
		} {
			params := json.RawMessage(`{"sessionId":"sess-claude","message":` + message + `}`)
			if _, reqErr := proc.handleInbound(t.Context(), claudeSDKMessageMethod, params); reqErr != nil {
				t.Fatal(reqErr)
			}
		}
		got := collectEventsUntilCount(t, active.events, 2)
		if spawn := got[0].NativeTask(); spawn == nil || spawn.SummaryTruncated {
			t.Fatalf("spawn = %#v", spawn)
		}
		task := got[1].NativeTask()
		if task == nil || task.Summary == nil || !task.SummaryTruncated ||
			len(*task.Summary) > NativeTaskSummaryMaxBytes || len(*task.Summary) < NativeTaskSummaryMaxBytes-1 ||
			!utf8.ValidString(*task.Summary) || len(task.Description) != NativeTaskTextMaxBytes {
			t.Fatalf("bounded observation = %.200v", task)
		}
		if cost := ingestEventBytes(got[1]); cost < NativeTaskSummaryMaxBytes {
			t.Fatalf("admission cost = %d, want the bounded payload size", cost)
		}
	})
}

func TestLiveBroadcast(t *testing.T) {
	t.Parallel()
	// Invariant UT-114: a projection subscriber retains one latest durable watermark
	// across token bursts without shedding; owner: post-append delivery, existing suite.
	t.Run("Should coalesce projection wakes to the latest sequence", func(t *testing.T) {
		t.Parallel()
		broadcast := NewLiveBroadcast(2)
		wakes, cancel := broadcast.Subscribe(0, true)
		defer cancel()
		for seq := int64(1); seq <= 500; seq++ {
			if broadcast.Publish(uint64(seq), store.SessionEvent{Sequence: seq, Type: EventTypeAgentMessage}) {
				t.Fatal("projection wake shed")
			}
		}
		if stats := broadcast.Stats(); stats.Depth != 1 || stats.Shed != 0 {
			t.Fatalf("wake stats = %+v", stats)
		}
		if wake := <-wakes; wake.Sequence != 500 {
			t.Fatalf("wake = %+v", wake)
		}
		broadcast.Publish(501, store.SessionEvent{Sequence: 501, Type: "session_stopped"})
		if wake := <-wakes; wake.Sequence != 501 || wake.Type != "session_stopped" {
			t.Fatalf("terminal wake = %+v", wake)
		}
	})

	// Invariant: a later event moves the watermark of an unread wake, but it does not hide that
	// a person waits for the unread event.
	t.Run("Should keep the type of an unread urgent event at the latest sequence", func(t *testing.T) {
		t.Parallel()
		for _, eventType := range []string{
			EventTypeDone, EventTypeError, EventTypePermission, EventTypeClarify, events.SessionStopped,
		} {
			broadcast := NewLiveBroadcast(2)
			wakes, cancel := broadcast.Subscribe(0, true)
			for seq, published := range []string{
				EventTypeAgentMessage, eventType, EventTypeUsage, EventTypeAgentMessage,
			} {
				broadcast.Publish(uint64(seq+1), store.SessionEvent{Sequence: int64(seq + 1), Type: published})
			}
			if wake := <-wakes; wake.Sequence != 4 || wake.Type != eventType {
				t.Fatalf("wake after unread %s = %d %s, want 4 %s", eventType, wake.Sequence, wake.Type, eventType)
			}
			broadcast.Publish(5, store.SessionEvent{Sequence: 5, Type: EventTypeAgentMessage})
			if wake := <-wakes; wake.Sequence != 5 || wake.Type != EventTypeAgentMessage {
				t.Fatalf("wake after a read %s = %d %s", eventType, wake.Sequence, wake.Type)
			}
			cancel()
		}
	})

	t.Run("Should shed only the slow watcher and expose a durable replay cursor", func(t *testing.T) {
		t.Parallel()
		broadcast := NewLiveBroadcast(2)
		slow, cancelSlow := broadcast.Subscribe(0, false)
		defer cancelSlow()
		fast, cancelFast := broadcast.Subscribe(0, false)
		defer cancelFast()
		var durable []store.SessionEvent
		for seq := int64(1); seq <= 3; seq++ {
			event := store.SessionEvent{SessionID: "session", Sequence: seq, Type: EventTypeAgentMessage}
			durable = append(durable, event) // Only already-appended events may publish.
			broadcast.Publish(uint64(seq), event)
			if got := <-fast; got.Sequence != seq {
				t.Fatalf("healthy watcher sequence = %d, want %d", got.Sequence, seq)
			}
		}
		for _, seq := range []int64{1, 2} {
			if event := <-slow; event.Sequence != seq {
				t.Fatalf("buffered sequence = %d, want %d", event.Sequence, seq)
			}
		}
		marker := <-slow
		var cursor struct {
			After   uint64 `json:"after_sequence"`
			Through uint64 `json:"through_sequence"`
			Refresh bool   `json:"refresh"`
		}
		if err := json.Unmarshal([]byte(marker.Content), &cursor); err != nil {
			t.Fatal(err)
		}
		if marker.Type != events.StreamConsumerDegraded || marker.Sequence != 0 ||
			cursor.After != 2 || cursor.Through != 3 || !cursor.Refresh {
			t.Fatalf("degrade marker = %#v, cursor = %#v", marker, cursor)
		}
		if _, ok := <-slow; ok {
			t.Fatal("shed watcher did not close after one marker")
		}
		if replay := durable[cursor.After:cursor.Through]; len(replay) != 1 || replay[0].Sequence != 3 {
			t.Fatalf("reconstructed shed range = %#v", replay)
		}
		resumed, cancelResumed := broadcast.Subscribe(cursor.Through, false)
		defer cancelResumed()
		broadcast.Publish(4, store.SessionEvent{Sequence: 4})
		if event := <-resumed; event.Sequence != 4 {
			t.Fatalf("resumed live sequence = %d", event.Sequence)
		}
		if stats := broadcast.Stats(); stats.Shed != 1 || stats.Subscribers != 2 || stats.Depth != 1 {
			t.Fatalf("broadcast stats = %#v", stats)
		}
	})
}

// Invariant: a negative counter is not a reported total, so the frame carries no usage at all.
func TestNativeTaskUsageDropsNegativeCounters(t *testing.T) {
	t.Parallel()
	if got := nativeTaskUsage(&wireClaudeTaskUsage{TotalTokens: -1, ToolUses: 3}); got != nil {
		t.Fatalf("usage = %+v, want nil", got)
	}
	got := nativeTaskUsage(&wireClaudeTaskUsage{TotalTokens: 900, ToolUses: 4})
	if got == nil || got.TotalTokens != 900 || got.ToolUses != 4 {
		t.Fatalf("usage = %+v", got)
	}
}
