//go:build integration && !windows

package components_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
)

const (
	fixtureSession = "sess-component-fixture"
	boundTool      = "ext__fixture__get_issue"
)

func TestHostedComponentRender(t *testing.T) {
	t.Parallel()
	t.Run("Should render and retain snapshots through the hosted and transcript paths", func(t *testing.T) {
		t.Parallel()
		f := newRenderFixture(t)
		f.addEvent(t, "turn-one", acp.EventTypeToolCall, "toolu_1", "")
		f.addEvent(t, "turn-one", acp.EventTypeAgentMessage, "", "The first issue")
		f.turn.Store("turn-one")

		response := f.call(t, boundTool, "toolu_1", "normal")
		events := f.events(t)
		if len(events) != 0 {
			t.Fatalf("got %+v, want empty", events)
		}
		response.AfterResponse(func() {
			if count := f.renderCount(t); count != 0 {
				t.Fatalf("render started before response flush: %d calls", count)
			}
		})
		first := f.awaitRecord(t, 1)
		if got, want := first.DedupeKey, "tool:toolu_1"; got != want { // IT-001
			t.Fatalf("first.DedupeKey = %+v, want %+v", got, want)
		}
		if got, want := first.Status, store.ComponentOK; got != want {
			t.Fatalf("first.Status = %+v, want %+v", got, want)
		}
		if got, want := first.ExtensionVersion, "0.1.0"; got != want {
			t.Fatalf("first.ExtensionVersion = %+v, want %+v", got, want)
		}
		part, entry := transcriptPart(t, f.transcript(t, f.db), first.BlockID)
		if got, want := entryTurn(t, entry), "turn-one"; got != want {
			t.Fatalf("entryTurn(t, entry) = %+v, want %+v", got, want)
		}
		if !hasToolPart(entry.Message.Parts, first.ToolCallID) {
			t.Fatalf("tool %s and component were projected into different entries", first.ToolCallID)
		}
		f.call(t, boundTool, "toolu_1", "normal").AfterResponse(func() {})
		if !strings.Contains(string(part.Data), "From Fixture") {
			t.Fatalf("got %q, want it to contain %q", string(part.Data), "From Fixture")
		}

		reopened, err := sessiondb.OpenSessionDB(t.Context(), f.owner, f.db.Path())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(context.WithoutCancel(t.Context())); err != nil {
				t.Error(err)
			}
		})
		replayed, _ := transcriptPart(t, f.transcript(t, reopened), first.BlockID)
		if got, want := replayed, part; !reflect.DeepEqual(got, want) {
			t.Fatalf("replayed = %+v, want %+v", got, want)
		}
		if got, want := f.renderCount(t), 1; got != want {
			t.Fatalf("f.renderCount(t) = %+v, want %+v", got, want)
		}

		f.install(t, "0.2.0")
		if err := f.extension.ReloadForExtensions(t.Context(), []string{"fixture"}); err != nil {
			t.Fatal(err)
		}
		f.call(t, boundTool, "toolu_new", "normal").AfterResponse(func() {})
		second := f.awaitRecord(t, 2)
		if got, want := second.ExtensionVersion, "0.2.0"; got != want { // IT-022
			t.Fatalf("second.ExtensionVersion = %+v, want %+v", got, want)
		}
		if !strings.Contains(string(second.Block), "0.2.0 normal") {
			t.Fatalf("got %q, want it to contain %q", string(second.Block), "0.2.0 normal")
		}
		original, _ := transcriptPart(t, f.transcript(t, f.db), first.BlockID)
		if got, want := original, part; !reflect.DeepEqual(got, want) {
			t.Fatalf("original = %+v, want %+v", got, want)
		}

		disabled := f.call(t, boundTool, "toolu_disabled", "normal")
		if err := f.registry.SetEnabledForProfile("fixture", store.DefaultProfileID, false); err != nil {
			t.Fatal(err)
		}
		disabled.AfterResponse(func() {})
		failed := f.awaitRecord(t, 3)
		if failed.Status != store.ComponentError || failed.ErrorCode != "component_extension_inactive" {
			t.Fatalf("component after disabling its extension = %+v", failed)
		}
	})

	t.Run("Should detach render time and attribute calls with no ID to their starting turns", func(t *testing.T) {
		t.Parallel()
		f := newRenderFixture(t)
		f.turn.Store("turn-one")
		f.addEvent(t, "turn-one", acp.EventTypeAgentMessage, "", "The first issue")
		normal := f.call(t, boundTool, "", "normal")
		normal.AfterResponse(func() {})
		first := f.awaitRecord(t, 1)
		start := time.Now()
		slow := f.call(t, boundTool, "", "slow")
		if elapsed := time.Since(start); elapsed >= 500*time.Millisecond {
			t.Fatalf("tool response took %s while render was still gated", elapsed)
		}
		if count := len(f.events(t)); count != 1 {
			t.Fatalf("count = %d, want %d", count, 1)
		}
		flushedAt := time.Now()
		slow.AfterResponse(func() {
			if count := len(f.events(t)); count != 1 {
				t.Fatalf("events before slow render = %d, want 1", count)
			}
		})
		if elapsed := time.Since(flushedAt); elapsed >= 500*time.Millisecond { // IT-002
			t.Fatalf("elapsed = %s, want less than %s", elapsed, 500*time.Millisecond)
		}
		f.addEvent(t, "turn-one", acp.EventTypeDone, "", "")
		f.turn.Store("turn-two")
		f.addEvent(t, "turn-two", acp.EventTypeAgentMessage, "", "The next issue")
		if err := f.service.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
		second := f.awaitRecord(t, 2)
		if first.DedupeKey == second.DedupeKey {
			t.Fatalf("calls without metadata shared dedupe key %q [IT-005]", first.DedupeKey)
		}
		if !strings.HasPrefix(first.DedupeKey, "hosted:hc_") || !strings.HasPrefix(second.DedupeKey, "hosted:hc_") {
			t.Fatalf("standalone dedupe keys = %q, %q", first.DedupeKey, second.DedupeKey)
		}
		_, owningEntry := transcriptPart(t, f.transcript(t, f.db), second.BlockID)
		if got, want := entryTurn(t, owningEntry), "turn-one"; got != want {
			t.Fatalf("entryTurn(t, owningEntry) = %+v, want %+v", got, want)
		}
	})

	t.Run("Should preserve the tool result and persist only completed local bound calls", func(t *testing.T) {
		t.Parallel()
		f := newRenderFixture(t)
		for _, tc := range []struct{ tool, mode string }{
			{boundTool, "error"}, {"ext__fixture__unbound", ""}, {boundTool, "remote"},
		} {
			response := f.call(t, tc.tool, "", tc.mode)
			if got, want := response.Result.Content[0].Text, "tool done"; got != want {
				t.Fatalf("response.Result.Content[0].Text = %+v, want %+v", got, want)
			}
			response.AfterResponse(func() { t.Fatal("unrenderable call scheduled a component") })
		}
		if len(f.events(t)) != 0 { // IT-020
			t.Fatalf("got %+v, want empty", f.events(t))
		}
		if count := f.renderCount(t); count != 0 {
			t.Fatalf("count = %d, want 0", count)
		}
		f.call(t, boundTool, "", "empty").AfterResponse(func() {})
		empty := f.awaitRecord(t, 1)
		if got, want := string(empty.Props), "{}"; got != want { // IT-021
			t.Fatalf("string(empty.Props) = %+v, want %+v", got, want)
		}
		if !strings.Contains(string(empty.Block), "0.1.0 empty") {
			t.Fatalf("got %q, want it to contain %q", string(empty.Block), "0.1.0 empty")
		}

		f.call(t, boundTool, "", "secret").AfterResponse(func() {})
		safe := f.awaitRecord(t, 2)
		event := f.events(t)[1]
		var eventRecord store.ComponentRecord
		if err := json.Unmarshal([]byte(event.Content), &eventRecord); err != nil {
			t.Fatal(err)
		}
		if got, want := eventRecord.Props, safe.Props; !reflect.DeepEqual(got, want) { // IT-030
			t.Fatalf("eventRecord.Props = %+v, want %+v", got, want)
		}
		if got, want := eventRecord.Block, safe.Block; !reflect.DeepEqual(got, want) {
			t.Fatalf("eventRecord.Block = %+v, want %+v", got, want)
		}
		if !strings.Contains(string(safe.Props), "[REDACTED]") {
			t.Fatalf("got %q, want it to contain %q", string(safe.Props), "[REDACTED]")
		}
		if !strings.Contains(string(safe.Block), "[REDACTED]") {
			t.Fatalf("got %q, want it to contain %q", string(safe.Block), "[REDACTED]")
		}
		part, _ := transcriptPart(t, f.transcript(t, f.db), safe.BlockID)
		if strings.Contains(string(part.Data), "sk-live-fixture-sensitive-9231") {
			t.Fatalf("got %q, want it to omit %q", string(part.Data), "sk-live-fixture-sensitive-9231")
		}
		if strings.Contains(event.Content, "sk-live-fixture-sensitive-9231") {
			t.Fatalf("got %q, want it to omit %q", event.Content, "sk-live-fixture-sensitive-9231")
		}
	})

	for _, tc := range []struct {
		name, mode, code string
	}{
		{"Should retain a timeout without retrying [IT-003]", "timeout", "component_render_timeout"},
		{"Should reject a 501-node block [IT-004]", "oversize", "component_block_invalid"},
		{"Should retain an unavailable error after the subprocess exits [IT-023]", "crash", "component_extension_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newRenderFixture(t)
			response := f.call(t, boundTool, "toolu_failure", tc.mode)
			if got, want := response.Result.Content[0].Text, "tool done"; got != want {
				t.Fatalf("response.Result.Content[0].Text = %+v, want %+v", got, want)
			}
			response.AfterResponse(func() {})
			row := f.awaitRecord(t, 1)
			if got, want := row.Status, store.ComponentError; got != want {
				t.Fatalf("row.Status = %+v, want %+v", got, want)
			}
			if got, want := row.ErrorCode, tc.code; got != want {
				t.Fatalf("row.ErrorCode = %+v, want %+v", got, want)
			}
			if len(row.Block) != 0 {
				t.Fatalf("got %+v, want empty", row.Block)
			}
			if err := f.service.Shutdown(t.Context()); err != nil {
				t.Fatal(err)
			}
			if got, want := f.renderCount(t), 1; got != want {
				t.Fatalf("f.renderCount(t) = %+v, want %+v", got, want)
			}
		})
	}
}
