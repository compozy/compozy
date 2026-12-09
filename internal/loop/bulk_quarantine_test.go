package loop_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/execution"
)

type bulkQuarantineFakeStore struct {
	*fakeLoopStore
	controls   map[string][]loop.NodeControl
	candidates []loop.QuarantinedNodeCandidate
	requeued   []loop.NodeRequeueMutation
	amended    []loop.WatchAmendMutation
	busyNodeID loop.NodeID
	lastQuery  *loop.QuarantinedNodeQuery
}

func newBulkQuarantineFakeStore() *bulkQuarantineFakeStore {
	return &bulkQuarantineFakeStore{
		fakeLoopStore: newFakeLoopStore(),
		controls:      make(map[string][]loop.NodeControl),
	}
}

func (s *bulkQuarantineFakeStore) seedWithSnapshot(run loop.Run) {
	s.seed(run)
	s.snapshots[string(run.WorkspaceID)+"/"+run.DefinitionDigest] = loop.DefinitionSnapshot{
		WorkspaceID: run.WorkspaceID,
		Digest:      run.DefinitionDigest,
		Definition:  run.DefinitionSnapshot,
		ByteSize:    len(run.DefinitionSnapshot),
	}
}

func (s *bulkQuarantineFakeStore) ListNodeControls(
	_ context.Context,
	ws loop.WorkspaceID,
	runID loop.RunID,
) ([]loop.NodeControl, error) {
	return append([]loop.NodeControl(nil), s.controls[string(ws)+"/"+string(runID)]...), nil
}

func (s *bulkQuarantineFakeStore) ListQuarantinedNodesByReason(
	_ context.Context,
	query loop.QuarantinedNodeQuery,
) ([]loop.QuarantinedNodeCandidate, error) {
	s.lastQuery = new(query)
	var out []loop.QuarantinedNodeCandidate
	for _, c := range s.candidates {
		if !query.ReadScope.Matches(c.ProfileID) {
			continue
		}
		if c.Reason != query.Reason {
			continue
		}
		out = append(out, c)
	}
	return out, nil
}

func (s *bulkQuarantineFakeStore) RequeueNode(
	_ context.Context,
	mutation loop.NodeRequeueMutation,
) (loop.NodeRequeueResult, error) {
	if mutation.NodeID == s.busyNodeID {
		return loop.NodeRequeueResult{}, loop.ErrNodeBusy
	}
	key := string(mutation.WorkspaceID) + "/" + string(mutation.RunID)
	controls := s.controls[key]
	for idx, c := range controls {
		if c.NodeID != mutation.NodeID {
			continue
		}
		if !c.Quarantined {
			return loop.NodeRequeueResult{}, loop.ErrNodeNotQuarantined
		}
		if mutation.ExpectedRevision != nil && c.Revision != *mutation.ExpectedRevision {
			return loop.NodeRequeueResult{}, loop.ErrNodeBusy
		}
		updatedEntry, err := loop.AppendQuarantineRequeue(
			c.QuarantineEntry, mutation.Actor, mutation.Reason, mutation.RequestedAt, 1,
		)
		if err != nil {
			return loop.NodeRequeueResult{}, err
		}
		c.Quarantined = false
		c.QuarantineEntry = updatedEntry
		c.Revision++
		controls[idx] = c
		s.controls[key] = controls
		s.requeued = append(s.requeued, mutation)
		return loop.NodeRequeueResult{
			Control:     c,
			Coordinator: execution.Execution{ID: "coord-wake", LoopRunID: string(mutation.RunID)},
		}, nil
	}
	return loop.NodeRequeueResult{}, loop.ErrNodeNotQuarantined
}

func (s *bulkQuarantineFakeStore) AmendQuarantinedNodeWatch(
	_ context.Context,
	mutation loop.WatchAmendMutation,
) (loop.WatchAmendResult, error) {
	if err := mutation.Validate(); err != nil {
		return loop.WatchAmendResult{}, err
	}
	key := string(mutation.WorkspaceID) + "/" + string(mutation.RunID)
	controls := s.controls[key]
	for idx, c := range controls {
		if c.NodeID != mutation.NodeID {
			continue
		}
		if mutation.ExpectedRevision != nil && c.Revision != *mutation.ExpectedRevision {
			return loop.WatchAmendResult{}, loop.ErrNodeBusy
		}
		c.QuarantineEntry = mutation.QuarantineEntry
		c.Revision++
		controls[idx] = c
		s.controls[key] = controls
		s.amended = append(s.amended, mutation)
		return loop.WatchAmendResult{Control: c, Applied: true}, nil
	}
	return loop.WatchAmendResult{}, loop.ErrNodeNotQuarantined
}

func watchDefinitionWithTwoNodes(t *testing.T) dsl.Definition {
	t.Helper()
	def := validDefinition()
	def.Graph.Nodes = []dsl.Node{
		{
			ID:    "watch_a",
			Class: dsl.NodeClassSource,
			Kind:  string(dsl.SourceWatchEvents),
			Params: mustNodeParams(t, map[string]any{
				"events": []map[string]any{{"kind": "loop.execution.completed"}},
			}),
		},
		{
			ID:    "watch_b",
			Class: dsl.NodeClassSource,
			Kind:  string(dsl.SourceWatchEvents),
			Params: mustNodeParams(t, map[string]any{
				"events": []map[string]any{{"kind": "loop.execution.failed"}},
			}),
		},
	}
	def.Graph.Edges = []dsl.Edge{{From: "watch_a", To: "watch_b"}}
	return def
}

func mustQuarantineEntryJSON(t *testing.T, nodeID loop.NodeID, reason string, amended bool) json.RawMessage {
	t.Helper()
	entry := loop.QuarantineEntry{NodeID: nodeID, Reason: reason}
	if amended {
		entry.WatchAmendment = &loop.QuarantineWatchAmendment{
			Events:    []loop.WatchEventOverride{{Kind: "loop.execution.completed"}},
			ActorKind: "human",
			ActorID:   "operator",
			AmendedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
		}
	}
	raw, err := loop.EncodeQuarantineEntry(entry)
	if err != nil {
		t.Fatalf("EncodeQuarantineEntry() error = %v", err)
	}
	return raw
}

func TestBulkQuarantineAndWatchAmend(t *testing.T) {
	t.Parallel()

	t.Run("Should block single-node requeue until watch-retired node is amended", func(t *testing.T) {
		t.Parallel()

		def := watchDefinitionWithTwoNodes(t)
		resolved := compileDefinition(t, def)
		snapshot, digest, err := loop.BuildExecutedDefinitionSnapshot(resolved, loop.EffectiveConfig{})
		if err != nil {
			t.Fatalf("BuildExecutedDefinitionSnapshot() error = %v", err)
		}
		store := newBulkQuarantineFakeStore()
		run := loop.Run{
			ID: "run-w1", ProfileID: "profile-a", WorkspaceID: "ws-1", LoopName: def.Metadata.Name,
			Status: loop.StatusRunning, Generation: 1, DefinitionDigest: digest, DefinitionSnapshot: snapshot,
		}
		store.seedWithSnapshot(run)
		rawEntry := mustQuarantineEntryJSON(t, "watch_a", loop.QuarantineReasonRetiredWatchEvent, false)
		store.controls["ws-1/run-w1"] = []loop.NodeControl{{
			WorkspaceID: "ws-1", LoopRunID: "run-w1", NodeID: "watch_a",
			Quarantined: true, Revision: 3, QuarantineEntry: rawEntry,
		}}

		svc := newTestServiceWithOptions(t, store, def).(loop.NodeLifecycleService)
		actorA := humanActorForProfile(t, "profile-a")
		actorB := humanActorForProfile(t, "profile-b")

		// Cross-profile amend is masked as ErrRunNotFound.
		if _, err := svc.AmendQuarantinedWatch(t.Context(), loop.WatchAmendInput{
			WorkspaceID: "ws-1", RunID: "run-w1", NodeID: "watch_a",
			Events: []loop.WatchEventOverride{{Kind: "loop.execution.completed"}},
			Actor:  actorB,
		}); !errors.Is(err, loop.ErrRunNotFound) {
			t.Fatalf("AmendQuarantinedWatch(wrong profile) error = %v, want ErrRunNotFound", err)
		}

		// Requeue before amend fails with ErrNodeAmendRequired.
		if _, err := svc.RequeueNode(t.Context(), "ws-1", "run-w1", "watch_a", "try now", actorA); !errors.Is(
			err,
			loop.ErrNodeAmendRequired,
		) {
			t.Fatalf("RequeueNode(unamended watch-retired) error = %v, want ErrNodeAmendRequired", err)
		}

		// Amend succeeds and bumps revision to 4.
		amendRes, err := svc.AmendQuarantinedWatch(t.Context(), loop.WatchAmendInput{
			WorkspaceID: "ws-1", RunID: "run-w1", NodeID: "watch_a",
			Events: []loop.WatchEventOverride{{Kind: "loop.execution.completed"}},
			Reason: "migrate to loop.execution.completed",
			Actor:  actorA,
		})
		if err != nil || !amendRes.Applied || amendRes.Control.Revision != 4 {
			t.Fatalf("AmendQuarantinedWatch() = %#v, %v; want applied rev=4", amendRes, err)
		}

		// Requeue now succeeds.
		reqRes, err := svc.RequeueNode(t.Context(), "ws-1", "run-w1", "watch_a", "requeue after amend", actorA)
		if err != nil || reqRes.Control.Quarantined {
			t.Fatalf("RequeueNode(after amend) = %#v, %v; want cleared quarantine", reqRes, err)
		}
	})

	t.Run("Should skip unamended nodes and isolate per-node errors during bulk requeue, amend, and cancel", func(
		t *testing.T,
	) {
		t.Parallel()

		def := watchDefinitionWithTwoNodes(t)
		resolved := compileDefinition(t, def)
		snapshot, digest, err := loop.BuildExecutedDefinitionSnapshot(resolved, loop.EffectiveConfig{})
		if err != nil {
			t.Fatalf("BuildExecutedDefinitionSnapshot() error = %v", err)
		}
		store := newBulkQuarantineFakeStore()
		run := loop.Run{
			ID: "run-bulk", ProfileID: "profile-a", WorkspaceID: "ws-1", LoopName: def.Metadata.Name,
			Status: loop.StatusRunning, Generation: 1, DefinitionDigest: digest, DefinitionSnapshot: snapshot,
		}
		store.seedWithSnapshot(run)

		unamended := mustQuarantineEntryJSON(t, "watch_a", loop.QuarantineReasonRetiredWatchEvent, false)
		amended := mustQuarantineEntryJSON(t, "watch_b", loop.QuarantineReasonRetiredWatchEvent, true)
		store.controls["ws-1/run-bulk"] = []loop.NodeControl{
			{
				WorkspaceID: "ws-1", LoopRunID: "run-bulk", NodeID: "watch_a",
				Quarantined: true, Revision: 1, QuarantineEntry: unamended,
			},
			{
				WorkspaceID: "ws-1", LoopRunID: "run-bulk", NodeID: "watch_b",
				Quarantined: true, Revision: 2, QuarantineEntry: amended,
			},
		}
		store.candidates = []loop.QuarantinedNodeCandidate{
			{
				WorkspaceID: "ws-1", ProfileID: "profile-a", RunID: "run-bulk", NodeID: "watch_a",
				Reason: loop.QuarantineReasonRetiredWatchEvent, Revision: 1, QuarantineEntry: unamended,
			},
			{
				WorkspaceID: "ws-1", ProfileID: "profile-a", RunID: "run-bulk", NodeID: "watch_b",
				Reason: loop.QuarantineReasonRetiredWatchEvent, Revision: 2, QuarantineEntry: amended,
			},
		}

		svc := newTestServiceWithOptions(t, store, def).(loop.NodeLifecycleService)
		actorA := humanActorForProfile(t, "profile-a")

		// Bulk requeue skips watch_a (unamended) and requeues watch_b (amended).
		requeueRes, err := svc.RequeueQuarantinedByReason(t.Context(), loop.BulkNodeReasonInput{
			WorkspaceID:      "ws-1",
			QuarantineReason: loop.QuarantineReasonRetiredWatchEvent,
			Reason:           "bulk recovery",
			Actor:            actorA,
		})
		if err != nil {
			t.Fatalf("RequeueQuarantinedByReason() error = %v", err)
		}
		if requeueRes.Succeeded != 1 || requeueRes.Skipped != 1 || requeueRes.Failed != 0 {
			t.Fatalf("RequeueQuarantinedByReason() = %#v, want 1 succeeded / 1 skipped / 0 failed", requeueRes)
		}
		if requeueRes.Items[0].Outcome != loop.BulkNodeOutcomeSkipped ||
			requeueRes.Items[0].Code != string(loop.ReasonCodeNodeAmendRequired) {
			t.Fatalf("item[0] = %#v, want skipped node_amend_required", requeueRes.Items[0])
		}
		if requeueRes.Items[1].Outcome != loop.BulkNodeOutcomeRequeued {
			t.Fatalf("item[1] = %#v, want requeued", requeueRes.Items[1])
		}

		// Bulk amend updates watch_a and isolates watch_b (no longer quarantined -> node_not_quarantined).
		amendRes, err := svc.AmendQuarantinedByReason(t.Context(), loop.BulkWatchAmendInput{
			WorkspaceID:      "ws-1",
			QuarantineReason: loop.QuarantineReasonRetiredWatchEvent,
			Events:           []loop.WatchEventOverride{{Kind: "loop.execution.completed"}},
			Reason:           "bulk watch migration",
			Actor:            actorA,
		})
		if err != nil {
			t.Fatalf("AmendQuarantinedByReason() error = %v", err)
		}
		if amendRes.Succeeded != 1 || amendRes.Failed != 1 {
			t.Fatalf("AmendQuarantinedByReason() = %#v, want 1 succeeded / 1 failed", amendRes)
		}
		if amendRes.Items[0].Outcome != loop.BulkNodeOutcomeAmended ||
			amendRes.Items[1].Code != string(loop.ReasonCodeNodeNotQuarantined) {
			t.Fatalf("amend items = %#v, want amended + node_not_quarantined", amendRes.Items)
		}

		// Bulk cancel cancels remaining candidates under profile-a scope.
		cancelRes, err := svc.CancelQuarantinedByReason(t.Context(), loop.BulkNodeReasonInput{
			WorkspaceID:      "ws-1",
			QuarantineReason: loop.QuarantineReasonRetiredWatchEvent,
			Reason:           "retire obsolete",
			Actor:            actorA,
		})
		if err != nil {
			t.Fatalf("CancelQuarantinedByReason() error = %v", err)
		}
		if cancelRes.Succeeded != 2 || cancelRes.Failed != 0 {
			t.Fatalf("CancelQuarantinedByReason() = %#v, want 2 canceled", cancelRes)
		}
	})
}
