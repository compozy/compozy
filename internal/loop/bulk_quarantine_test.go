package loop_test

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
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
	sorted := append([]loop.QuarantinedNodeCandidate(nil), s.candidates...)
	slices.SortFunc(sorted, func(a, b loop.QuarantinedNodeCandidate) int {
		if d := cmp.Compare(string(a.WorkspaceID), string(b.WorkspaceID)); d != 0 {
			return d
		}
		if d := cmp.Compare(string(a.RunID), string(b.RunID)); d != 0 {
			return d
		}
		return cmp.Compare(string(a.NodeID), string(b.NodeID))
	})
	var out []loop.QuarantinedNodeCandidate
	for _, c := range sorted {
		if !query.ReadScope.Matches(c.ProfileID) {
			continue
		}
		if !query.AllWorkspaces && c.WorkspaceID != query.WorkspaceID {
			continue
		}
		if query.RunID != "" && c.RunID != query.RunID {
			continue
		}
		if c.Reason != query.Reason {
			continue
		}
		if query.HasCursor && !candidateAfterCursor(c, query) {
			continue
		}
		out = append(out, c)
		if query.Limit > 0 && len(out) >= query.Limit {
			break
		}
	}
	return out, nil
}

func candidateAfterCursor(c loop.QuarantinedNodeCandidate, q loop.QuarantinedNodeQuery) bool {
	if c.WorkspaceID != q.AfterWorkspaceID {
		return c.WorkspaceID > q.AfterWorkspaceID
	}
	if c.RunID != q.AfterRunID {
		return c.RunID > q.AfterRunID
	}
	return c.NodeID > q.AfterNodeID
}

func (s *bulkQuarantineFakeStore) RequestNodeCancellation(
	ctx context.Context,
	mutation loop.CancellationMutation,
) (loop.CancellationResult, error) {
	if mutation.ExpectedRevision != nil || strings.TrimSpace(mutation.ExpectedQuarantineReason) != "" {
		s.mu.Lock()
		run, hasRun := s.runs[mutation.RunID]
		s.mu.Unlock()
		if hasRun && run.Status.Terminal() {
			return loop.CancellationResult{}, &loop.ReasonError{
				Code: loop.ReasonCodeRunTerminal,
				Err:  fmt.Errorf("%w: loop run is already terminal", loop.ErrInvalidTransition),
			}
		}
		key := string(mutation.WorkspaceID) + "/" + string(mutation.RunID)
		controls := s.controls[key]
		for idx, c := range controls {
			if c.NodeID != mutation.NodeID {
				continue
			}
			if !c.Quarantined {
				return loop.CancellationResult{}, loop.ErrNodeNotQuarantined
			}
			if c.CancelState != "" {
				return loop.CancellationResult{}, loop.ErrNodeBusy
			}
			if mutation.ExpectedRevision != nil && c.Revision != *mutation.ExpectedRevision {
				return loop.CancellationResult{}, loop.ErrNodeBusy
			}
			if expectedReason := strings.TrimSpace(mutation.ExpectedQuarantineReason); expectedReason != "" {
				entry, err := loop.DecodeQuarantineEntry(c.QuarantineEntry)
				if err != nil || strings.TrimSpace(entry.Reason) != expectedReason {
					return loop.CancellationResult{}, loop.ErrNodeBusy
				}
			}
			c.Quarantined = false
			c.CancelState = loop.CancelStateCanceled
			c.Revision++
			controls[idx] = c
			s.controls[key] = controls
			return loop.CancellationResult{Applied: true}, nil
		}
		return loop.CancellationResult{}, loop.ErrNodeNotQuarantined
	}
	return s.fakeLoopStore.RequestNodeCancellation(ctx, mutation)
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
			ID: "run-w1", ProfileID: "profile-a", WorkspaceID: "ws-1", LoopName: def.Meta.Name,
			Status: loop.StatusRunning, Generation: 1, DefinitionDigest: digest, DefinitionSnapshot: snapshot,
		}
		store.seedWithSnapshot(run)
		rawEntry := mustQuarantineEntryJSON(t, "watch_a", loop.QuarantineReasonRetiredWatchEvent, false)
		store.controls["ws-1/run-w1"] = []loop.NodeControl{{
			LoopRunID: "run-w1", NodeID: "watch_a",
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
			ID: "run-bulk", ProfileID: "profile-a", WorkspaceID: "ws-1", LoopName: def.Meta.Name,
			Status: loop.StatusRunning, Generation: 1, DefinitionDigest: digest, DefinitionSnapshot: snapshot,
		}
		store.seedWithSnapshot(run)

		unamended := mustQuarantineEntryJSON(t, "watch_a", loop.QuarantineReasonRetiredWatchEvent, false)
		amended := mustQuarantineEntryJSON(t, "watch_b", loop.QuarantineReasonRetiredWatchEvent, true)
		store.controls["ws-1/run-bulk"] = []loop.NodeControl{
			{
				LoopRunID: "run-bulk", NodeID: "watch_a",
				Quarantined: true, Revision: 1, QuarantineEntry: unamended,
			},
			{
				LoopRunID: "run-bulk", NodeID: "watch_b",
				Quarantined: true, Revision: 2, QuarantineEntry: amended,
			},
		}
		store.candidates = []loop.QuarantinedNodeCandidate{
			{
				WorkspaceID: "ws-1", ProfileID: "profile-a", RunID: "run-bulk", NodeID: "watch_a",
				ItemIndex: 2, HasItemIndex: true, Reason: loop.QuarantineReasonRetiredWatchEvent,
				Revision: 1, QuarantineEntry: unamended,
			},
			{
				WorkspaceID: "ws-1", ProfileID: "profile-a", RunID: "run-bulk", NodeID: "watch_b",
				ItemIndex: 4, HasItemIndex: true, Reason: loop.QuarantineReasonRetiredWatchEvent,
				Revision: 2, QuarantineEntry: amended,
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
			requeueRes.Items[0].Code != string(loop.ReasonCodeNodeAmendRequired) ||
			requeueRes.Items[0].ItemIndex != 2 {
			t.Fatalf("item[0] = %#v, want skipped node_amend_required item_index=2", requeueRes.Items[0])
		}
		if requeueRes.Items[1].Outcome != loop.BulkNodeOutcomeRequeued || requeueRes.Items[1].ItemIndex != 4 {
			t.Fatalf("item[1] = %#v, want requeued item_index=4", requeueRes.Items[1])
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

		// Bulk cancel with stale candidate snapshot rejects watch_a (revision 1 != 2 -> node_busy)
		// and skips watch_b (no longer quarantined -> node_not_quarantined).
		staleCancelRes, err := svc.CancelQuarantinedByReason(t.Context(), loop.BulkNodeReasonInput{
			WorkspaceID:      "ws-1",
			QuarantineReason: loop.QuarantineReasonRetiredWatchEvent,
			Reason:           "retire obsolete",
			Actor:            actorA,
		})
		if err != nil {
			t.Fatalf("CancelQuarantinedByReason(stale) error = %v", err)
		}
		if staleCancelRes.Succeeded != 0 || staleCancelRes.Skipped != 1 || staleCancelRes.Failed != 1 {
			t.Fatalf("CancelQuarantinedByReason(stale) = %#v, want 0/1/1", staleCancelRes)
		}
		if staleCancelRes.Items[0].Code != string(loop.ReasonCodeNodeBusy) ||
			staleCancelRes.Items[1].Code != string(loop.ReasonCodeNodeNotQuarantined) {
			t.Fatalf("stale cancel items = %#v, want node_busy + node_not_quarantined", staleCancelRes.Items)
		}

		// Refresh candidate revision to match watch_a's post-amend revision 2 -> cancel succeeds.
		store.candidates[0].Revision = 2
		store.candidates = store.candidates[:1]
		cancelRes, err := svc.CancelQuarantinedByReason(t.Context(), loop.BulkNodeReasonInput{
			WorkspaceID:      "ws-1",
			QuarantineReason: loop.QuarantineReasonRetiredWatchEvent,
			Reason:           "retire obsolete",
			Actor:            actorA,
		})
		if err != nil {
			t.Fatalf("CancelQuarantinedByReason() error = %v", err)
		}
		if cancelRes.Succeeded != 1 || cancelRes.Failed != 0 || cancelRes.Items[0].ItemIndex != 2 {
			t.Fatalf("CancelQuarantinedByReason() = %#v, want 1 canceled with item_index=2", cancelRes)
		}
	})

	t.Run("Should cursor-paginate beyond 200 quarantined nodes and preserve item_index", func(t *testing.T) {
		t.Parallel()

		def := watchDefinitionWithTwoNodes(t)
		resolved := compileDefinition(t, def)
		snapshot, digest, err := loop.BuildExecutedDefinitionSnapshot(resolved, loop.EffectiveConfig{})
		if err != nil {
			t.Fatalf("BuildExecutedDefinitionSnapshot() error = %v", err)
		}
		store := newBulkQuarantineFakeStore()
		const totalRuns = 235
		for i := range totalRuns {
			runID := loop.RunID(fmt.Sprintf("run-%03d", i))
			run := loop.Run{
				ID: runID, ProfileID: "profile-a", WorkspaceID: "ws-1", LoopName: def.Meta.Name,
				Status: loop.StatusRunning, Generation: 1, DefinitionDigest: digest, DefinitionSnapshot: snapshot,
			}
			store.seedWithSnapshot(run)
			entryRaw, encodeErr := loop.EncodeQuarantineEntry(loop.QuarantineEntry{
				NodeID: "watch_a",
				Reason: loop.QuarantineReasonRetiredWatchEvent,
				Episodes: []loop.QuarantineEpisode{{
					Generation:    1,
					QuarantinedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
					Attempts:      []loop.NodeAttempt{{NodeID: "watch_a", ItemIndex: i % 7, Attempt: 1}},
				}},
			})
			if encodeErr != nil {
				t.Fatalf("EncodeQuarantineEntry(%d) error = %v", i, encodeErr)
			}
			store.controls["ws-1/"+string(runID)] = []loop.NodeControl{{
				LoopRunID: runID, NodeID: "watch_a",
				Quarantined: true, Revision: 1, QuarantineEntry: entryRaw,
			}}
			store.candidates = append(store.candidates, loop.QuarantinedNodeCandidate{
				WorkspaceID: "ws-1", ProfileID: "profile-a", RunID: runID, NodeID: "watch_a",
				Reason: loop.QuarantineReasonRetiredWatchEvent, Revision: 1, QuarantineEntry: entryRaw,
			})
		}

		svc := newTestServiceWithOptions(t, store, def).(loop.NodeLifecycleService)
		actorA := humanActorForProfile(t, "profile-a")

		// Explicit limit caps processing.
		limited, err := svc.CancelQuarantinedByReason(t.Context(), loop.BulkNodeReasonInput{
			WorkspaceID:      "ws-1",
			QuarantineReason: loop.QuarantineReasonRetiredWatchEvent,
			Reason:           "limited batch",
			Limit:            12,
			Actor:            actorA,
		})
		if err != nil {
			t.Fatalf("CancelQuarantinedByReason(limit=12) error = %v", err)
		}
		if len(limited.Items) != 12 || limited.Succeeded != 12 {
			t.Fatalf("limited result = %d items / %d succeeded, want 12/12", len(limited.Items), limited.Succeeded)
		}
		if limited.Items[3].ItemIndex != 3 {
			t.Fatalf("limited.Items[3].ItemIndex = %d, want 3 from quarantine entry fallback", limited.Items[3].ItemIndex)
		}

		// Zero limit cursor-paginates all 235 candidates (12 already canceled -> skipped, 223 canceled).
		full, err := svc.CancelQuarantinedByReason(t.Context(), loop.BulkNodeReasonInput{
			WorkspaceID:      "ws-1",
			QuarantineReason: loop.QuarantineReasonRetiredWatchEvent,
			Reason:           "full sweep",
			Actor:            actorA,
		})
		if err != nil {
			t.Fatalf("CancelQuarantinedByReason(all) error = %v", err)
		}
		if len(full.Items) != totalRuns || full.Succeeded != totalRuns-12 || full.Skipped != 12 || full.Failed != 0 {
			t.Fatalf("full result = %d items (%d/%d/%d), want %d (%d/12/0)",
				len(full.Items), full.Succeeded, full.Skipped, full.Failed, totalRuns, totalRuns-12)
		}
	})

	t.Run("Should filter targeted NodeIDs, report terminal race as skipped, and preserve item_index 0", func(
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
		runActive := loop.Run{
			ID: "run-targeted", ProfileID: "profile-a", WorkspaceID: "ws-1", LoopName: def.Meta.Name,
			Status: loop.StatusRunning, Generation: 2, DefinitionDigest: digest, DefinitionSnapshot: snapshot,
		}
		runFinished := loop.Run{
			ID: "run-finished", ProfileID: "profile-a", WorkspaceID: "ws-1", LoopName: def.Meta.Name,
			Status: loop.StatusDone, Generation: 1, DefinitionDigest: digest, DefinitionSnapshot: snapshot,
		}
		store.seedWithSnapshot(runActive)
		store.seedWithSnapshot(runFinished)

		entryWithOldAttempt, err := loop.EncodeQuarantineEntry(loop.QuarantineEntry{
			NodeID: "watch_a",
			Reason: loop.QuarantineReasonRetiredWatchEvent,
			Episodes: []loop.QuarantineEpisode{{
				Generation:    1,
				QuarantinedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
				Attempts:      []loop.NodeAttempt{{NodeID: "watch_a", ItemIndex: 9, Attempt: 1}},
			}},
		})
		if err != nil {
			t.Fatalf("EncodeQuarantineEntry() error = %v", err)
		}
		entryB := mustQuarantineEntryJSON(t, "watch_b", loop.QuarantineReasonRetiredWatchEvent, false)
		store.controls["ws-1/run-targeted"] = []loop.NodeControl{
			{LoopRunID: "run-targeted", NodeID: "watch_a", Quarantined: true, Revision: 1, QuarantineEntry: entryWithOldAttempt},
			{LoopRunID: "run-targeted", NodeID: "watch_b", Quarantined: true, Revision: 1, QuarantineEntry: entryB},
		}
		store.controls["ws-1/run-finished"] = []loop.NodeControl{
			{LoopRunID: "run-finished", NodeID: "watch_a", Quarantined: true, Revision: 1, QuarantineEntry: entryWithOldAttempt},
		}
		store.candidates = []loop.QuarantinedNodeCandidate{
			{
				WorkspaceID: "ws-1", ProfileID: "profile-a", RunID: "run-targeted", NodeID: "watch_a",
				ItemIndex: 0, HasItemIndex: true, Reason: loop.QuarantineReasonRetiredWatchEvent,
				Revision: 1, QuarantineEntry: entryWithOldAttempt,
			},
			{
				WorkspaceID: "ws-1", ProfileID: "profile-a", RunID: "run-targeted", NodeID: "watch_b",
				ItemIndex: 5, HasItemIndex: true, Reason: loop.QuarantineReasonRetiredWatchEvent,
				Revision: 1, QuarantineEntry: entryB,
			},
			{
				WorkspaceID: "ws-1", ProfileID: "profile-a", RunID: "run-finished", NodeID: "watch_a",
				ItemIndex: 0, HasItemIndex: true, Reason: loop.QuarantineReasonRetiredWatchEvent,
				Revision: 1, QuarantineEntry: entryWithOldAttempt,
			},
		}

		svc := newTestServiceWithOptions(t, store, def).(loop.NodeLifecycleService)
		actorA := humanActorForProfile(t, "profile-a")

		// Targeted NodeIDs cancels only watch_a (preserving item_index=0 over episode fallback 9),
		// leaves watch_b untouched, and reports missing_node as skipped node_not_quarantined.
		targetedRes, err := svc.CancelQuarantinedByReason(t.Context(), loop.BulkNodeReasonInput{
			WorkspaceID:      "ws-1",
			RunID:            "run-targeted",
			NodeIDs:          []loop.NodeID{"watch_a", "missing_node", "watch_a"},
			QuarantineReason: loop.QuarantineReasonRetiredWatchEvent,
			Reason:           "retry failed cancel",
			Actor:            actorA,
		})
		if err != nil {
			t.Fatalf("CancelQuarantinedByReason(targeted) error = %v", err)
		}
		if targetedRes.Succeeded != 1 || targetedRes.Skipped != 1 || targetedRes.Failed != 0 || len(targetedRes.Items) != 2 {
			t.Fatalf("targetedRes = %#v, want 1 succeeded / 1 skipped / 0 failed", targetedRes)
		}
		if targetedRes.Items[0].NodeID != "watch_a" || targetedRes.Items[0].Outcome != loop.BulkNodeOutcomeCanceled ||
			targetedRes.Items[0].ItemIndex != 0 {
			t.Fatalf("targetedRes.Items[0] = %#v, want watch_a canceled item_index=0", targetedRes.Items[0])
		}
		if targetedRes.Items[1].NodeID != "missing_node" || targetedRes.Items[1].Outcome != loop.BulkNodeOutcomeSkipped ||
			targetedRes.Items[1].Code != string(loop.ReasonCodeNodeNotQuarantined) {
			t.Fatalf("targetedRes.Items[1] = %#v, want missing_node skipped node_not_quarantined", targetedRes.Items[1])
		}
		if !store.controls["ws-1/run-targeted"][1].Quarantined {
			t.Fatal("watch_b should remain quarantined when omitted from targeted NodeIDs")
		}

		// Run that became terminal before guarded cancel is skipped with run_terminal, NOT counted as canceled.
		terminalRes, err := svc.CancelQuarantinedByReason(t.Context(), loop.BulkNodeReasonInput{
			WorkspaceID:      "ws-1",
			RunID:            "run-finished",
			QuarantineReason: loop.QuarantineReasonRetiredWatchEvent,
			Reason:           "cancel after finish",
			Actor:            actorA,
		})
		if err != nil {
			t.Fatalf("CancelQuarantinedByReason(terminal) error = %v", err)
		}
		if terminalRes.Succeeded != 0 || terminalRes.Skipped != 1 || terminalRes.Failed != 0 ||
			terminalRes.Items[0].Code != string(loop.ReasonCodeRunTerminal) {
			t.Fatalf("terminalRes = %#v, want 0 succeeded / 1 skipped (run_terminal)", terminalRes)
		}
	})

	t.Run("Should reject explicit empty node_ids and limit smaller than distinct node_ids", func(t *testing.T) {
		t.Parallel()

		def := watchDefinitionWithTwoNodes(t)
		resolved := compileDefinition(t, def)
		snapshot, digest, err := loop.BuildExecutedDefinitionSnapshot(resolved, loop.EffectiveConfig{})
		if err != nil {
			t.Fatalf("BuildExecutedDefinitionSnapshot() error = %v", err)
		}
		store := newBulkQuarantineFakeStore()
		run := loop.Run{
			ID: "run-strict", ProfileID: "profile-a", WorkspaceID: "ws-1", LoopName: def.Meta.Name,
			Status: loop.StatusRunning, Generation: 1, DefinitionDigest: digest, DefinitionSnapshot: snapshot,
		}
		store.seedWithSnapshot(run)
		entryA := mustQuarantineEntryJSON(t, "watch_a", loop.QuarantineReasonRetiredWatchEvent, true)
		entryB := mustQuarantineEntryJSON(t, "watch_b", loop.QuarantineReasonRetiredWatchEvent, true)
		store.controls["ws-1/run-strict"] = []loop.NodeControl{
			{LoopRunID: "run-strict", NodeID: "watch_a", Quarantined: true, Revision: 1, QuarantineEntry: entryA},
			{LoopRunID: "run-strict", NodeID: "watch_b", Quarantined: true, Revision: 1, QuarantineEntry: entryB},
		}
		store.candidates = []loop.QuarantinedNodeCandidate{
			{
				WorkspaceID: "ws-1", ProfileID: "profile-a", RunID: "run-strict", NodeID: "watch_a",
				Reason: loop.QuarantineReasonRetiredWatchEvent, Revision: 1, QuarantineEntry: entryA,
			},
			{
				WorkspaceID: "ws-1", ProfileID: "profile-a", RunID: "run-strict", NodeID: "watch_b",
				Reason: loop.QuarantineReasonRetiredWatchEvent, Revision: 1, QuarantineEntry: entryB,
			},
		}

		svc := newTestServiceWithOptions(t, store, def).(loop.NodeLifecycleService)
		actorA := humanActorForProfile(t, "profile-a")

		// Explicit empty node_ids must fail validation and never broaden to all quarantined nodes.
		emptyReasonInput := loop.BulkNodeReasonInput{
			WorkspaceID:      "ws-1",
			RunID:            "run-strict",
			HasNodeIDs:       true,
			NodeIDs:          []loop.NodeID{},
			QuarantineReason: loop.QuarantineReasonRetiredWatchEvent,
			Actor:            actorA,
		}
		if _, err := svc.CancelQuarantinedByReason(
			t.Context(), emptyReasonInput,
		); !errors.Is(err, loop.ErrValidation) {
			t.Fatalf("CancelQuarantinedByReason(explicit empty node_ids) error = %v, want ErrValidation", err)
		}
		if _, err := svc.RequeueQuarantinedByReason(
			t.Context(), emptyReasonInput,
		); !errors.Is(err, loop.ErrValidation) {
			t.Fatalf("RequeueQuarantinedByReason(explicit empty node_ids) error = %v, want ErrValidation", err)
		}
		if _, err := svc.AmendQuarantinedByReason(t.Context(), loop.BulkWatchAmendInput{
			WorkspaceID:      "ws-1",
			RunID:            "run-strict",
			HasNodeIDs:       true,
			NodeIDs:          []loop.NodeID{},
			QuarantineReason: loop.QuarantineReasonRetiredWatchEvent,
			Events:           []loop.WatchEventOverride{{Kind: "loop.execution.completed"}},
			Actor:            actorA,
		}); !errors.Is(err, loop.ErrValidation) {
			t.Fatalf("AmendQuarantinedByReason(explicit empty node_ids) error = %v, want ErrValidation", err)
		}

		// Limit smaller than distinct targeted node_ids must fail validation instead of misreporting truncated nodes.
		smallLimitInput := loop.BulkNodeReasonInput{
			WorkspaceID:      "ws-1",
			RunID:            "run-strict",
			HasNodeIDs:       true,
			NodeIDs:          []loop.NodeID{"watch_a", "watch_b"},
			QuarantineReason: loop.QuarantineReasonRetiredWatchEvent,
			Limit:            1,
			Actor:            actorA,
		}
		if _, err := svc.CancelQuarantinedByReason(
			t.Context(), smallLimitInput,
		); !errors.Is(err, loop.ErrValidation) {
			t.Fatalf("CancelQuarantinedByReason(limit < distinct node_ids) error = %v, want ErrValidation", err)
		}
		if _, err := svc.RequeueQuarantinedByReason(
			t.Context(), smallLimitInput,
		); !errors.Is(err, loop.ErrValidation) {
			t.Fatalf("RequeueQuarantinedByReason(limit < distinct node_ids) error = %v, want ErrValidation", err)
		}
		if _, err := svc.AmendQuarantinedByReason(t.Context(), loop.BulkWatchAmendInput{
			WorkspaceID:      "ws-1",
			RunID:            "run-strict",
			HasNodeIDs:       true,
			NodeIDs:          []loop.NodeID{"watch_a", "watch_b"},
			QuarantineReason: loop.QuarantineReasonRetiredWatchEvent,
			Events:           []loop.WatchEventOverride{{Kind: "loop.execution.completed"}},
			Limit:            1,
			Actor:            actorA,
		}); !errors.Is(err, loop.ErrValidation) {
			t.Fatalf("AmendQuarantinedByReason(limit < distinct node_ids) error = %v, want ErrValidation", err)
		}

		// Confirm neither node was mutated by any rejected call.
		for _, c := range store.controls["ws-1/run-strict"] {
			if !c.Quarantined || c.Revision != 1 {
				t.Fatalf("control %s mutated after rejected bulk validation: %+v", c.NodeID, c)
			}
		}
	})
}
