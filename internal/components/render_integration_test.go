//go:build integration && !windows

package components_test

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/transcript"
)

const (
	fixtureSession  = "sess-component-fixture"
	boundTool       = "ext__fixture__get_issue"
	fixtureToolText = "tool done"
)

func TestHostedComponentRender(t *testing.T) {
	t.Parallel()
	t.Run("Should replace the pending tool component with its persisted snapshot [IT-001]", func(t *testing.T) {
		t.Parallel()
		f := newRenderFixture(t)
		const turnID, toolID = "turn-one", "toolu_1"
		f.addEvent(t, turnID, acp.EventTypeToolCall, toolID, "")
		f.addEvent(t, turnID, acp.EventTypeAgentMessage, "", "The first issue")
		f.addEvent(t, turnID, acp.EventTypeToolResult, toolID, fixtureToolText)
		f.turn.Store(turnID)
		before := f.transcript(t, f.db)

		response := f.call(t, boundTool, toolID, "slow")
		events := f.events(t)
		if len(events) != 0 {
			t.Fatalf("got %+v, want empty", events)
		}
		response.AfterResponse(func() {
			if count := f.renderCount(t); count != 0 {
				t.Fatalf("render started before response flush: %d calls", count)
			}
		})
		claimEvent := f.awaitComponentEvent(t, 1)
		claim := decodeComponentRecord(t, claimEvent)
		if claim.Status != store.ComponentPending || len(claim.Block) != 0 {
			t.Fatalf("claim event = %+v, want pending without a block", claim)
		}
		pendingRow, err := f.db.ComponentBlock(t.Context(), claim.BlockID)
		if err != nil || pendingRow.Status != store.ComponentPending {
			t.Fatalf("claim row = %+v, %v, want pending", pendingRow, err)
		}
		pendingPart, pendingEntry := transcriptPart(t, f.transcript(t, f.db), claim.BlockID)
		if data := decodeProjectedComponent(
			t,
			pendingPart,
		); data.Status != store.ComponentPending ||
			len(data.Block) != 0 {
			t.Fatalf("pending part = %+v", data)
		}
		if !hasCompletedToolPart(pendingEntry.Message.Parts, claim.ToolCallID) {
			t.Fatalf("pending part was not projected beside the completed tool: %+v", pendingEntry)
		}
		assertComponentDelta(t, f.db, before.MaxSequence, pendingPart, pendingEntry)

		first := f.awaitRecord(t, 1)
		if got, want := first.DedupeKey, "tool:"+toolID; got != want {
			t.Fatalf("first.DedupeKey = %+v, want %+v", got, want)
		}
		if got, want := first.Status, store.ComponentOK; got != want {
			t.Fatalf("first.Status = %+v, want %+v", got, want)
		}
		if got, want := first.ExtensionVersion, "0.1.0"; got != want {
			t.Fatalf("first.ExtensionVersion = %+v, want %+v", got, want)
		}
		part, entry := transcriptPart(t, f.transcript(t, f.db), first.BlockID)
		matchesBlock := func(p transcript.UIMessagePart) bool { return p.ID == claim.BlockID }
		if part.ID != pendingPart.ID || entry.StartSequence != pendingEntry.StartSequence ||
			slices.IndexFunc(
				entry.Message.Parts,
				matchesBlock,
			) != slices.IndexFunc(
				pendingEntry.Message.Parts,
				matchesBlock,
			) {
			t.Fatalf("final component changed its entry or part position: pending %+v, final %+v", pendingEntry, entry)
		}
		if data := decodeProjectedComponent(
			t,
			part,
		); data.Status != store.ComponentOK ||
			data.BlockID != claim.BlockID {
			t.Fatalf("final part = %+v", data)
		}
		assertComponentDelta(t, f.db, claimEvent.Sequence, part, entry)
		if got, want := entryTurn(t, entry), turnID; got != want {
			t.Fatalf("entryTurn(t, entry) = %+v, want %+v", got, want)
		}
		if !hasCompletedToolPart(entry.Message.Parts, first.ToolCallID) {
			t.Fatalf("tool %s and component were projected into different entries", first.ToolCallID)
		}
		f.call(t, boundTool, toolID, "normal").AfterResponse(func() {})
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
		assertRenderMetrics(t, f, 2, 1)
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
		if count := len(f.events(t)); count != 2 {
			t.Fatalf("count = %d, want 2", count)
		}
		flushedAt := time.Now()
		slow.AfterResponse(func() {
			if count := len(f.events(t)); count != 2 {
				t.Fatalf("events before slow render = %d, want 2", count)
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
			if got, want := response.Result.Content[0].Text, fixtureToolText; got != want {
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
		events := f.events(t)
		pendingEvent, event := events[2], events[3]
		eventRecord := decodeComponentRecord(t, event)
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
		const fixtureSecret = "sk-live-fixture-sensitive-9231"
		for _, content := range []string{string(part.Data), event.Content, pendingEvent.Content} {
			if strings.Contains(content, fixtureSecret) {
				t.Fatalf("got %q, want it to omit %q", content, fixtureSecret)
			}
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
			if got, want := response.Result.Content[0].Text, fixtureToolText; got != want {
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
			assertRenderMetrics(t, f, 0, 1)
		})
	}
}

func assertRenderMetrics(t *testing.T, f *renderFixture, ok, failed uint64) {
	t.Helper()
	counts, duration := f.service.RenderMetrics(store.DefaultProfileID, f.owner.WorkspaceID)
	var bucketTotal uint64
	for _, count := range duration.BucketCounts {
		bucketTotal += count
	}
	if counts[store.ComponentOK] != ok || counts[store.ComponentError] != failed ||
		duration.Count != ok+failed || bucketTotal != duration.Count || duration.Sum <= 0 {
		t.Fatalf("component render metrics = %v, %+v", counts, duration)
	}
	other, histogram := f.service.RenderMetrics(store.DefaultProfileID, "")
	if len(other) != 0 || histogram.Count != 0 {
		t.Fatalf("User-scope render metrics include workspace renders: %v, %+v", other, histogram)
	}
}

func decodeProjectedComponent(t *testing.T, part transcript.UIMessagePart) store.ComponentRecord {
	t.Helper()
	var record store.ComponentRecord
	if err := json.Unmarshal(part.Data, &record); err != nil {
		t.Fatal(err)
	}
	return record
}

func assertComponentDelta(
	t *testing.T, db *sessiondb.SessionDB, after int64, wantPart transcript.UIMessagePart, wantEntry transcript.Entry,
) {
	t.Helper()
	page, err := db.TranscriptChanges(t.Context(), transcript.ChangeQuery{AfterSequence: after, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	part, entry := transcriptPart(t, contract.SessionTranscriptResponse{Entries: page.Entries}, wantPart.ID)
	if !reflect.DeepEqual(part, wantPart) || entry.StartSequence != wantEntry.StartSequence || page.NextAfter <= after {
		t.Fatalf("transcript delta after %d = %+v", after, page)
	}
}
