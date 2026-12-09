package loop_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	watchpkg "github.com/compozy/compozy/internal/loop/watch"
)

type fakeParkedWatchStore struct {
	subs        []loop.ParkedWatchEventSubscription
	quarantined []loop.ParkedWatchQuarantineRequest
	failNodeID  loop.NodeID
}

func (s *fakeParkedWatchStore) ListParkedWatchEventSubscriptions(
	_ context.Context,
	after loop.ParkedWatchEventScanCursor,
	_ int,
) ([]loop.ParkedWatchEventSubscription, error) {
	if after.NodeID != "" {
		return nil, nil
	}
	return append([]loop.ParkedWatchEventSubscription(nil), s.subs...), nil
}

func (s *fakeParkedWatchStore) QuarantineParkedWatchNode(
	_ context.Context,
	req loop.ParkedWatchQuarantineRequest,
) (bool, error) {
	if req.NodeID == s.failNodeID {
		return false, errors.New("simulated sqlite busy")
	}
	s.quarantined = append(s.quarantined, req)
	return true, nil
}

func TestWatchEventRetirement(t *testing.T) {
	t.Parallel()

	t.Run("Should lint retired watch kinds and retired event fields while accepting loop.execution events", func(
		t *testing.T,
	) {
		t.Parallel()

		retiredKindDef := validDefinition()
		retiredKindDef.Graph.Nodes = []dsl.Node{
			{
				ID:    "watch_retired",
				Class: dsl.NodeClassSource,
				Kind:  string(dsl.SourceWatchEvents),
				Params: mustNodeParams(t, map[string]any{
					"events": []map[string]any{
						{"kind": "task.run.completed"},
					},
				}),
			},
			{
				ID:    "wait_retired_field",
				Class: dsl.NodeClassControl,
				Kind:  string(dsl.ControlWait),
				Params: mustNodeParams(t, map[string]any{
					"event": map[string]any{
						"kind":   "loop.node.terminal",
						"filter": `event.task_id == "t-1"`,
					},
				}),
			},
			{
				ID:    "watch_valid",
				Class: dsl.NodeClassSource,
				Kind:  string(dsl.SourceWatchEvents),
				Params: mustNodeParams(t, map[string]any{
					"events": []map[string]any{
						{"kind": "loop.execution.completed", "filter": `event.execution_id != ""`},
						{"kind": "loop.execution.failed"},
					},
				}),
			},
		}
		retiredKindDef.Graph.Edges = []dsl.Edge{
			{From: "watch_retired", To: "wait_retired_field"},
			{From: "wait_retired_field", To: "watch_valid"},
		}
		diags := loop.NewLinter().Lint(retiredKindDef)
		sawEventRetired := false
		sawFieldRetired := false
		for _, d := range diags {
			switch d.Code {
			case loop.CodeWatchEventRetired:
				sawEventRetired = true
			case loop.CodeWatchFieldRetired:
				sawFieldRetired = true
			}
			if d.NodeID == "watch_valid" && d.Severity == loop.SeverityError {
				t.Fatalf("unexpected error on valid loop.execution watch node: %#v", d)
			}
		}
		if !sawEventRetired || !sawFieldRetired {
			t.Fatalf("diagnostics = %#v, want both %q and %q",
				diags, loop.CodeWatchEventRetired, loop.CodeWatchFieldRetired)
		}
	})

	t.Run("Should quarantine retired parked subscriptions on boot and isolate per-node errors", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
		store := &fakeParkedWatchStore{
			failNodeID: "node_err",
			subs: []loop.ParkedWatchEventSubscription{
				{
					WorkspaceID: "ws-1", LoopRunID: "run-1", Generation: 1, NodeID: "node_mixed",
					Subscriptions: []watchpkg.EventSubscriptionRef{
						{Kind: "loop.execution.completed"},
						{Kind: "task.status_changed"}, // 1 retired kind quarantines whole node
					},
				},
				{
					WorkspaceID: "ws-1", LoopRunID: "run-1", Generation: 1, NodeID: "node_field",
					Subscriptions: []watchpkg.EventSubscriptionRef{
						{Kind: "loop.node.terminal", Filter: `event.task_run_id == "r-1"`},
					},
				},
				{
					WorkspaceID: "ws-1", LoopRunID: "run-1", Generation: 1, NodeID: "node_err",
					Subscriptions: []watchpkg.EventSubscriptionRef{
						{Kind: "task.run.failed"},
					},
				},
				{
					WorkspaceID: "ws-1", LoopRunID: "run-1", Generation: 1, NodeID: "node_ok",
					Subscriptions: []watchpkg.EventSubscriptionRef{
						{Kind: "loop.execution.failed", Filter: `event.execution_id != ""`},
					},
				},
			},
		}

		report, err := loop.RetireParkedWatches(t.Context(), store, now)
		if err != nil {
			t.Fatalf("RetireParkedWatches() error = %v", err)
		}
		if report.Scanned != 4 || report.Quarantined != 2 || len(report.Errors) != 1 {
			t.Fatalf("report = %#v, want scanned=4 quarantined=2 errors=1", report)
		}
		if report.Errors[0].NodeID != "node_err" {
			t.Fatalf("report.Errors[0] = %#v, want node_err", report.Errors[0])
		}
		if len(store.quarantined) != 2 {
			t.Fatalf("quarantined len = %d, want 2", len(store.quarantined))
		}
		if store.quarantined[0].NodeID != "node_mixed" ||
			store.quarantined[0].Reason != loop.QuarantineReasonRetiredWatchEvent {
			t.Fatalf("quarantined[0] = %#v, want node_mixed retired_watch_event", store.quarantined[0])
		}
		if store.quarantined[1].NodeID != "node_field" ||
			store.quarantined[1].Reason != loop.QuarantineReasonRetiredWatchField {
			t.Fatalf("quarantined[1] = %#v, want node_field retired_watch_field", store.quarantined[1])
		}
		entry, err := loop.DecodeQuarantineEntry(store.quarantined[0].QuarantineEntry)
		if err != nil || !loop.QuarantineEntryNeedsWatchAmend(entry) {
			t.Fatalf("decoded quarantine entry = %#v, err = %v; want NeedsWatchAmend=true", entry, err)
		}
	})

	t.Run("Should reject retired watch overrides and clear watch-amend gate after valid amend", func(t *testing.T) {
		t.Parallel()

		now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
		actor := humanActorForProfile(t, "profile-a")
		initial, err := loop.EncodeQuarantineEntry(loop.QuarantineEntry{
			NodeID: "watch_1",
			Reason: loop.QuarantineReasonRetiredWatchEvent,
		})
		if err != nil {
			t.Fatalf("EncodeQuarantineEntry() error = %v", err)
		}
		if _, err := loop.ApplyQuarantineWatchAmendment(
			initial,
			"watch_1",
			[]loop.WatchEventOverride{{Kind: "task.run.completed"}},
			false,
			actor,
			"bad override",
			now,
		); !errors.Is(err, loop.ErrValidation) {
			t.Fatalf("ApplyQuarantineWatchAmendment(retired kind) error = %v, want ErrValidation", err)
		}
		if _, err := loop.ApplyQuarantineWatchAmendment(
			initial,
			"watch_1",
			[]loop.WatchEventOverride{{Kind: "loop.node.terminal", Filter: `event.task_id == "1"`}},
			false,
			actor,
			"bad field",
			now,
		); !errors.Is(err, loop.ErrValidation) {
			t.Fatalf("ApplyQuarantineWatchAmendment(retired field) error = %v, want ErrValidation", err)
		}

		updated, err := loop.ApplyQuarantineWatchAmendment(
			initial,
			"watch_1",
			[]loop.WatchEventOverride{{Kind: "loop.execution.completed", Filter: `event.execution_id != ""`}},
			false,
			actor,
			"migrated to loop.execution.completed",
			now,
		)
		if err != nil {
			t.Fatalf("ApplyQuarantineWatchAmendment(valid) error = %v", err)
		}
		decoded, err := loop.DecodeQuarantineEntry(updated)
		if err != nil || loop.QuarantineEntryNeedsWatchAmend(decoded) {
			t.Fatalf("decoded amended entry = %#v, err = %v; want NeedsWatchAmend=false", decoded, err)
		}
		requeued, err := loop.AppendQuarantineRequeue(updated, actor, "ready after amend", now, 1)
		if err != nil || !json.Valid(requeued) {
			t.Fatalf("AppendQuarantineRequeue(after amend) = %q, %v", string(requeued), err)
		}
	})
}

func mustNodeParams(t *testing.T, value map[string]any) dsl.NodeParams {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("Marshal(params) error = %v", err)
	}
	var params dsl.NodeParams
	if err := json.Unmarshal(raw, &params); err != nil {
		t.Fatalf("Unmarshal(NodeParams) error = %v", err)
	}
	return params
}
