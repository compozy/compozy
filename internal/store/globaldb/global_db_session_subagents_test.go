package globaldb

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/listcursor"
	"github.com/compozy/compozy/internal/store"
)

func subagentFixture(t *testing.T) (*GlobalDB, string, string, time.Time) {
	t.Helper()
	db := openTestGlobalDB(t)
	workspace := registerWorkspaceForGlobalTests(t, db, "subagents", filepath.Join(t.TempDir(), "workspace"))
	now := time.Date(2026, 10, 8, 12, 0, 0, 0, time.UTC)
	registerSubagentSession(t, db, workspace, "parent", "", "", now)
	return db, workspace, "parent", now
}
func registerSubagentSession(t *testing.T, db *GlobalDB, workspace, id, parent, role string, now time.Time) {
	t.Helper()
	info := store.SessionInfo{
		ID:            id,
		ProfileID:     store.DefaultProfileID,
		AgentName:     "coder",
		Provider:      "claude",
		WorkspaceID:   workspace,
		RuntimeStatus: store.SessionRuntimeUnbound,
		SessionType:   defaultSessionType,
		State:         "stopped",
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if parent != "" {
		info.Lineage = &store.SessionLineage{
			Kind:            store.LineageKindSpawn,
			ParentSessionID: parent,
			RootSessionID:   "parent",
			SpawnDepth:      1,
			SpawnRole:       role,
		}
	}
	if err := db.RegisterSession(t.Context(), &(info)); err != nil {
		t.Fatal(err)
	}
}

func reserveSubagent(
	t *testing.T,
	s store.SubagentStore,
	workspace, parent, id string,
	now time.Time,
) store.SessionSubagent {
	t.Helper()
	return reserveSubagentWithPolicy(t, s, workspace, parent, id, store.SubagentWakePolicySettledOnly, now)
}

func reserveSubagentWithPolicy(
	t *testing.T,
	s store.SubagentStore,
	workspace, parent, id string,
	policy store.SubagentWakePolicy,
	now time.Time,
) store.SessionSubagent {
	t.Helper()
	row, created, err := s.ReserveSubagent(
		t.Context(),
		&store.SessionSubagent{
			ID:                 id,
			WorkspaceID:        workspace,
			ParentSessionID:    parent,
			ParentTurnID:       "turn",
			Origin:             store.SubagentOriginDelegated,
			IdempotencyKey:     id,
			RequestFingerprint: "fingerprint",
			Title:              id,
			Depth:              1,
			WakePolicy:         policy,
			PendingTask:        new("perform task"),
			CreatedAt:          now,
			UpdatedAt:          now,
		},
	)
	if err != nil || !created {
		t.Fatalf("reserve %s = %#v, %v, %v", id, row, created, err)
	}
	return row
}
func finalizeSubagent(t *testing.T, s store.SubagentStore, id string, now time.Time) {
	t.Helper()
	_, changed, err := s.FinalizeSubagent(
		t.Context(),
		store.SubagentFinalize{ID: id, Status: store.SubagentStatusCompleted, Result: new("done"), SettledAt: now},
	)
	if err != nil || !changed {
		t.Fatalf("finalize %s = %v, %v", id, changed, err)
	}
}
func TestGlobalDBSubagents(t *testing.T) {
	t.Run("Should apply the archive filter before cutting the roster page", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, now := subagentFixture(t)
		for i, id := range []string{"ordinary", "another", "archived"} {
			at := now.Add(time.Duration(i) * time.Second)
			sessionID := "child-" + id
			registerSubagentSession(t, db, workspace, sessionID, parent, store.SubagentSpawnRole, at)
			reserveSubagent(t, db, workspace, parent, id, at)
			if _, err := db.LinkChild(ctx, id, sessionID, at); err != nil {
				t.Fatal(err)
			}
			finalizeSubagent(t, db, id, at)
		}
		if _, err := db.SetSessionArchived(ctx, workspace, "child-archived", true); err != nil {
			t.Fatal(err)
		}
		if summaries, err := db.VisibleSubagentSummaries(
			ctx,
			[]string{parent},
		); err != nil ||
			summaries[parent].Total != 2 {
			t.Fatalf("active parent summary = %#v, %v", summaries, err)
		}

		for _, order := range []string{store.SubagentOrderNewest, store.SubagentOrderUrgency} {
			q := store.SubagentListQuery{WorkspaceID: workspace, ParentSessionID: parent, Limit: 1, Order: order,
				Archive: store.SessionArchiveExclude}
			first, err := db.ListSubagents(ctx, q)
			if err != nil || len(first.Items) != 1 || first.Items[0].ID != "another" ||
				first.ChildFields["another"].ArchivedAt != nil || first.NextCursor == "" {
				t.Fatalf("%s first page = %#v, %v", order, first, err)
			}
			q.Cursor = first.NextCursor
			last, err := db.ListSubagents(ctx, q)
			if err != nil || len(last.Items) != 1 || last.Items[0].ID != "ordinary" || last.NextCursor != "" {
				t.Fatalf("%s last page = %#v, %v", order, last, err)
			}
			q.Archive = store.SessionArchiveOnly
			if _, err := db.ListSubagents(ctx, q); !errors.Is(err, listcursor.ErrInvalid) {
				t.Fatalf("%s reused cursor = %v", order, err)
			}
			q.Cursor = ""
			only, err := db.ListSubagents(ctx, q)
			if err != nil || len(only.Items) != 1 || only.Items[0].ID != "archived" ||
				only.ChildFields["archived"].ArchivedAt == nil || only.NextCursor != "" {
				t.Fatalf("%s archived page = %#v, %v", order, only, err)
			}
		}
		if _, err := db.SetSessionArchived(ctx, workspace, parent, true); err != nil {
			t.Fatal(err)
		}
		if summaries, err := db.VisibleSubagentSummaries(
			ctx,
			[]string{parent},
		); err != nil ||
			summaries[parent].Total != 3 {
			t.Fatalf("archived parent summary = %#v, %v", summaries, err)
		}
	})

	t.Run("Should release a wait once a wait-mode child returned its result", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, now := subagentFixture(t)
		s := db.SessionRepo
		reserveSubagent(t, s, workspace, parent, "sync-child", now)
		live, err := s.HasPendingSubagentWake(t.Context(), workspace, parent)
		if err != nil || !live {
			t.Fatalf("pending while running = %v, %v; want true", live, err)
		}
		finalizeSubagent(t, s, "sync-child", now)
		pending, err := s.HasPendingSubagentWake(t.Context(), workspace, parent)
		if err != nil || pending {
			t.Fatalf("pending after result = %v, %v; want false", pending, err)
		}
	})
	t.Run("Should retain a scoped wait until the subagent result is consumed or abandoned", func(t *testing.T) {
		t.Parallel()
		for _, disposition := range []string{"delivered", "acknowledged", "disposed"} {
			t.Run(disposition, func(t *testing.T) {
				t.Parallel()
				db, workspace, parent, now := subagentFixture(t)
				s := db.SessionRepo
				ctx := t.Context()
				assertPending := func(workspaceID, parentID string, want bool) {
					t.Helper()
					got, err := s.HasPendingSubagentWake(ctx, workspaceID, parentID)
					if err != nil || got != want {
						t.Fatalf("pending wake for %s/%s = %v, %v; want %v", workspaceID, parentID, got, err, want)
					}
				}
				assertPending(workspace, parent, false)
				reserveSubagentWithPolicy(t, s, workspace, parent, "child", store.SubagentWakePolicyAlways, now)
				assertPending(workspace, parent, true)
				assertPending("other-workspace", parent, false)
				assertPending(workspace, "other-parent", false)
				finalizeSubagent(t, s, "child", now)
				// Finalization precedes wake planning; that handoff must retain the wait.
				assertPending(workspace, parent, true)
				if _, err := s.OpenOrJoinWake(ctx, parent, []string{"child"}, "wake"); err != nil {
					t.Fatal(err)
				}
				if err := s.SetWakeInput(ctx, "wake", "queue", "wake-input"); err != nil {
					t.Fatal(err)
				}
				assertPending(workspace, parent, true)
				if err := s.MarkWakeDispatched(ctx, "wake"); err != nil {
					t.Fatal(err)
				}
				assertPending(workspace, parent, true)
				switch disposition {
				case "delivered":
					if _, err := s.SettleWake(ctx, "wake", false); err != nil {
						t.Fatal(err)
					}
				case "acknowledged":
					if _, _, err := s.Acknowledge(ctx, "child", "read-turn"); err != nil {
						t.Fatal(err)
					}
				case "disposed":
					if _, err := s.Dispose(
						ctx,
						store.SubagentDisposeFilter{ParentSessionID: parent, IDs: []string{"child"}},
					); err != nil {
						t.Fatal(err)
					}
				}
				assertPending(workspace, parent, false)
			})
		}
	})
	// M6, m16: repository reads stay scoped and bounded.
	t.Run("Should reject unscoped lists and cap pages while looking up exact ids", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, now := subagentFixture(t)
		var port store.SubagentStore = db.SessionRepo
		ctx := t.Context()
		if _, err := port.ListSubagents(ctx, store.SubagentListQuery{}); err == nil {
			t.Fatal("accepted unscoped list")
		}
		for i := range 201 {
			reserveSubagent(
				t,
				port,
				workspace,
				parent,
				fmt.Sprintf("bounded-%03d", i),
				now.Add(time.Duration(i)*time.Second),
			)
		}
		query := store.SubagentListQuery{ParentSessionID: parent, Limit: 1000}
		page, err := port.ListSubagents(ctx, query)
		if err != nil || len(page.Items) != 200 || page.NextCursor == "" {
			t.Fatalf("page=%#v err=%v", page, err)
		}
		query.Cursor = page.NextCursor
		tail, err := port.ListSubagents(ctx, query)
		if err != nil || len(tail.Items) != 1 || tail.Items[0].ID != "bounded-000" {
			t.Fatalf("tail=%#v err=%v", tail, err)
		}
		row, err := port.GetSubagentByID(ctx, "bounded-000")
		if err != nil || row.ParentSessionID != parent {
			t.Fatalf("row=%#v err=%v", row, err)
		}
		if _, err = port.GetSubagentByID(ctx, "missing"); !errors.Is(err, store.ErrSubagentNotFound) {
			t.Fatal(err)
		}
	})
	t.Run("Should exclude native reservations and report a missing wake parent", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, now := subagentFixture(t)
		var port store.SubagentStore = db.SessionRepo
		native := reserveSubagent(t, port, workspace, parent, "delegated", now)
		native.ID, native.IdempotencyKey, native.Origin = "native", "native", store.SubagentOriginProviderNative
		if _, _, err := port.ReserveSubagent(t.Context(), &native); err != nil {
			t.Fatal(err)
		}
		rows, err := port.ListStaleReserved(t.Context(), now.Add(time.Second))
		if err != nil || len(rows) != 1 || rows[0].ID != "delegated" {
			t.Fatalf("rows=%v err=%v", rows, err)
		}
		if _, err = port.OpenOrJoinWake(
			t.Context(),
			"missing",
			nil,
			"absent-wake",
		); !errors.Is(
			err,
			store.ErrSessionNotFound,
		) {
			t.Fatal(err)
		}
	})
	// DeleteSubagent deletes one row in any status and never crosses a workspace.
	t.Run("Should delete one workspace-scoped row and report every other row as missing", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, now := subagentFixture(t)
		var port store.SubagentStore = db.SessionRepo
		ctx := t.Context()
		reserveSubagent(t, port, workspace, parent, "delegated", now)
		reserveSubagent(t, port, workspace, parent, "kept", now)
		native := reserveSubagent(t, port, workspace, parent, "native", now)
		native.ID, native.IdempotencyKey, native.Origin = "native-row", "native-row", store.SubagentOriginProviderNative
		if _, _, err := port.ReserveSubagent(ctx, &native); err != nil {
			t.Fatal(err)
		}
		registerSubagentSession(t, db, workspace, "child", parent, store.SubagentSpawnRole, now)
		if _, err := port.LinkChild(ctx, "delegated", "child", now); err != nil {
			t.Fatalf("link child: %v", err)
		}
		if _, err := port.GetSubagentByChild(ctx, "child"); err != nil {
			t.Fatalf("linked child lookup: %v", err)
		}
		if err := port.DeleteSubagent(ctx, "foreign", "delegated"); !errors.Is(err, store.ErrSubagentNotFound) {
			t.Fatalf("cross-workspace delete=%v", err)
		}
		if _, err := port.GetSubagent(ctx, workspace, "delegated"); err != nil {
			t.Fatalf("rejected delete removed the row: %v", err)
		}
		if err := port.DeleteSubagent(ctx, workspace, "delegated"); err != nil {
			t.Fatal(err)
		}
		if _, err := port.GetSubagent(ctx, workspace, "delegated"); !errors.Is(err, store.ErrSubagentNotFound) {
			t.Fatalf("deleted row still readable: %v", err)
		}
		if _, err := port.GetSubagent(ctx, workspace, "kept"); err != nil {
			t.Fatalf("sibling row = %v", err)
		}
		if err := port.DeleteSubagent(ctx, workspace, "native-row"); err != nil {
			t.Fatalf("provider-native delete=%v", err)
		}
		if err := port.DeleteSubagent(ctx, workspace, "delegated"); !errors.Is(err, store.ErrSubagentNotFound) {
			t.Fatalf("repeated delete=%v", err)
		}
		if _, err := port.GetSubagentByChild(ctx, "child"); !errors.Is(err, store.ErrSubagentNotFound) {
			t.Fatalf("child lookup after delete=%v", err)
		}
	})
	// M7, UT-056: wake reads never wait for a writer.
	t.Run("Should read filtered wakes without the writer", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, now := subagentFixture(t)
		var port store.SubagentStore = db.SessionRepo
		ctx := t.Context()
		registerSubagentSession(t, db, workspace, "other-parent", "", "", now)
		for _, id := range []string{"first", "second"} {
			reserveSubagent(t, port, workspace, parent, id, now)
			finalizeSubagent(t, port, id, now)
		}
		if _, err := port.OpenOrJoinWake(ctx, parent, []string{"first"}, "wake-first"); err != nil {
			t.Fatal(err)
		}
		if err := port.MarkWakeDispatched(ctx, "wake-first"); err != nil {
			t.Fatal(err)
		}
		if _, err := port.OpenOrJoinWake(ctx, parent, []string{"second"}, "wake-second"); err != nil {
			t.Fatal(err)
		}
		if _, err := port.OpenOrJoinWake(ctx, "other-parent", nil, "wake-other"); err != nil {
			t.Fatal(err)
		}
		writer, err := db.db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := writer.Close(); err != nil {
				t.Error(err)
			}
		}()
		if _, err = writer.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if _, err := writer.ExecContext(context.WithoutCancel(ctx), "ROLLBACK"); err != nil {
				t.Error(err)
			}
		}()
		readCtx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		wake, rows, err := port.GetWake(readCtx, "wake-first")
		if err != nil || wake.State != store.SubagentWakeStateDispatched || len(rows) != 1 || rows[0].ID != "first" {
			t.Fatalf("wake=%#v rows=%v err=%v", wake, rows, err)
		}
		wakes, err := port.ListWakesByParent(readCtx, parent, []string{store.SubagentWakeStateOpen})
		if err != nil || len(wakes) != 1 || wakes[0].WakeMessageID != "wake-second" {
			t.Fatalf("wakes=%v err=%v", wakes, err)
		}
	})

	t.Run("Should reserve idempotently and preserve first prompt recovery until admission", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, now := subagentFixture(t)
		var s store.SubagentStore = db.SessionRepo
		row := reserveSubagent(t, s, workspace, parent, "one", now)
		replay, created, err := s.ReserveSubagent(ctx, &row)
		if err != nil || created || replay.PendingTask == nil || *replay.PendingTask != "perform task" {
			t.Fatalf("replay=%#v created=%v err=%v", replay, created, err)
		}
		row.RequestFingerprint = "different"
		if _, _, err = s.ReserveSubagent(ctx, &row); !errors.Is(err, store.ErrSubagentIdempotencyConflict) {
			t.Fatalf("conflict=%v", err)
		}
		if _, err = s.GetSubagent(ctx, "foreign", row.ID); !errors.Is(err, store.ErrSubagentNotFound) {
			t.Fatalf("scope=%v", err)
		}
		stale, err := s.ListStaleReserved(ctx, now.Add(time.Second))
		if err != nil || len(stale) != 1 {
			t.Fatalf("stale=%#v %v", stale, err)
		}
		stale, err = s.ListStaleReserved(ctx, now)
		if err != nil || len(stale) != 0 {
			t.Fatalf("stale boundary=%#v %v", stale, err)
		}
		registerSubagentSession(t, db, workspace, "child", parent, store.SubagentSpawnRole, now)
		linked, err := s.LinkChild(ctx, row.ID, "child", now)
		if err != nil || linked.Status != store.SubagentStatusRunning {
			t.Fatalf("linked=%#v %v", linked, err)
		}
		byChild, err := s.GetSubagentByChild(ctx, "child")
		if err != nil || byChild.ID != row.ID {
			t.Fatalf("by child=%#v %v", byChild, err)
		}
		if err = s.DeleteReserved(ctx, row.ID); !errors.Is(err, store.ErrSubagentNotFound) {
			t.Fatalf("delete linked=%v", err)
		}
		if err = s.MarkFirstPromptAdmitted(ctx, row.ID); err != nil {
			t.Fatal(err)
		}
		if err = s.MarkFirstPromptAdmitted(ctx, row.ID); err != nil {
			t.Fatal(err)
		}
		linked, err = s.GetSubagent(ctx, workspace, row.ID)
		if err != nil || linked.PendingTask != nil {
			t.Fatalf("admitted=%#v %v", linked, err)
		}
		if err = s.UpdateProgress(ctx, row.ID, "tool running", now); err != nil {
			t.Fatal(err)
		}
		live, err := s.ListUnfinalizedDelegated(ctx)
		if err != nil || len(live) != 1 || live[0].Progress != "tool running" {
			t.Fatalf("live=%#v %v", live, err)
		}
		finalizeSubagent(t, s, row.ID, now)
		final, changed, err := s.FinalizeSubagent(
			ctx,
			store.SubagentFinalize{ID: row.ID, Status: store.SubagentStatusFailed, Error: new("later")},
		)
		if err != nil || changed || final.Status != store.SubagentStatusCompleted || final.Error != nil {
			t.Fatalf("final=%#v %v %v", final, changed, err)
		}
		if _, _, err = s.FinalizeSubagent(
			ctx,
			store.SubagentFinalize{ID: row.ID, Status: store.SubagentStatusRunning},
		); err == nil {
			t.Fatal("accepted nonterminal finalization")
		}
		reserveSubagent(t, s, workspace, parent, "denied", now)
		if err = s.DeleteReserved(ctx, "denied"); err != nil {
			t.Fatal(err)
		}
		if _, err = s.GetSubagent(ctx, workspace, "denied"); !errors.Is(err, store.ErrSubagentNotFound) {
			t.Fatalf("deleted=%v", err)
		}
		if err = s.DeleteReserved(ctx, "denied"); !errors.Is(err, store.ErrSubagentNotFound) {
			t.Fatalf("delete absent=%v", err)
		}
		if err = s.MarkFirstPromptAdmitted(ctx, "missing"); !errors.Is(err, store.ErrSubagentNotFound) {
			t.Fatalf("admit absent=%v", err)
		}
		registerSubagentSession(t, db, workspace, "stopped-orphan", parent, store.SubagentSpawnRole, now)
		registerSubagentSession(t, db, workspace, "orphan", parent, store.SubagentSpawnRole, now)
		if _, err := db.db.ExecContext(ctx, "UPDATE sessions SET state = 'active' WHERE id = 'orphan'"); err != nil {
			t.Fatal(err)
		}
		orphans, err := s.ListOrphanSubagentSessions(ctx)
		if err != nil || !slices.Equal(orphans, []string{"orphan"}) {
			t.Fatalf("orphans=%v %v", orphans, err)
		}
	})
	t.Run("Should persist optional subagent labels", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, now := subagentFixture(t)
		labels := map[string]string{"team": "runtime"}
		row, created, err := db.ReserveSubagent(t.Context(), &store.SessionSubagent{
			ID:                 "labeled",
			WorkspaceID:        workspace,
			ParentSessionID:    parent,
			ParentTurnID:       "turn",
			Origin:             store.SubagentOriginDelegated,
			IdempotencyKey:     "labeled",
			RequestFingerprint: "fingerprint",
			Title:              "labeled",
			Depth:              1,
			WakePolicy:         store.SubagentWakePolicySettledOnly,
			PendingTask: new(
				"perform task",
			),
			CreatedAt: now,
			UpdatedAt: now,
			Labels:    labels,
		})
		if err != nil || !created {
			t.Fatalf("reserve = %#v, %v, %v", row, created, err)
		}
		got, err := db.GetSubagent(t.Context(), workspace, row.ID)
		if err != nil || !reflect.DeepEqual(got.Labels, labels) {
			t.Fatalf("get = %#v, %v", got.Labels, err)
		}
		page, err := db.ListSubagents(t.Context(), store.SubagentListQuery{ParentSessionID: parent})
		if err != nil || len(page.Items) != 1 || !reflect.DeepEqual(page.Items[0].Labels, labels) {
			t.Fatalf("list = %#v, %v", page.Items, err)
		}
		plain := reserveSubagent(t, db.SessionRepo, workspace, parent, "plain", now)
		plain, err = db.GetSubagent(t.Context(), workspace, plain.ID)
		if err != nil || !reflect.DeepEqual(plain.Labels, map[string]string(nil)) {
			t.Fatalf("plain = %#v, %v", plain.Labels, err)
		}
	})
	// UT-056: one open batch; cancellation returns rows to a successor batch.
	t.Run("Should join one open wake and settle or cancel claimed rows atomically", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, now := subagentFixture(t)
		var s store.SubagentStore = db.SessionRepo
		for _, id := range []string{"a", "b", "c"} {
			reserveSubagent(t, s, workspace, parent, id, now)
			finalizeSubagent(t, s, id, now)
		}
		wake, err := s.OpenOrJoinWake(ctx, parent, []string{"a"}, "wake-1")
		if err != nil {
			t.Fatal(err)
		}
		joined, err := s.OpenOrJoinWake(ctx, parent, []string{"b"}, "unused")
		if err != nil || joined.WakeMessageID != wake.WakeMessageID {
			t.Fatalf("join=%#v %v", joined, err)
		}
		if _, err = db.db.ExecContext(
			ctx,
			`INSERT INTO session_subagent_wakes SELECT 'duplicate',workspace_id,parent_session_id,state,route,input_entry_id,steer_requeued,created_at,updated_at FROM session_subagent_wakes WHERE wake_message_id='wake-1'`,
		); err == nil {
			t.Fatal("accepted second open wake")
		}
		if err = s.SetWakeInput(ctx, "wake-1", "steer", ""); err != nil {
			t.Fatal(err)
		}
		if err = s.MarkWakeSteerRequeued(ctx, "wake-1"); err != nil {
			t.Fatal(err)
		}
		if err = s.SetWakeInput(ctx, "wake-1", "queue", "input-1"); err != nil {
			t.Fatal(err)
		}
		w, items, err := s.GetWake(ctx, "wake-1")
		if err != nil || len(items) != 2 || !w.SteerRequeued || w.InputEntryID != "input-1" {
			t.Fatalf("wake=%#v %v %v", w, items, err)
		}
		if err = s.MarkWakeDispatched(ctx, "wake-1"); err != nil {
			t.Fatal(err)
		}
		if err = s.SetPending(ctx, []string{"c"}); err != nil {
			t.Fatal(err)
		}
		canceled, err := s.SettleWake(ctx, "wake-1", true)
		if err != nil || len(canceled) != 2 {
			t.Fatalf("cancel=%v %v", canceled, err)
		}
		for _, r := range canceled {
			if r.Delivery != store.SubagentDeliveryPending || r.WakeMessageID != nil {
				t.Fatalf("canceled row=%#v", r)
			}
		}
		pending, err := s.ListPending(ctx, "")
		if err != nil || len(pending) != 3 {
			t.Fatalf("pending=%v %v", pending, err)
		}
		successor, err := s.OpenOrJoinWake(ctx, parent, []string{"a", "b", "c"}, "wake-2")
		if err != nil || successor.WakeMessageID != "wake-2" {
			t.Fatalf("successor=%#v %v", successor, err)
		}
		settled, err := s.SettleWake(ctx, "wake-2", false)
		if err != nil || len(settled) != 3 {
			t.Fatalf("settled=%v %v", settled, err)
		}
		for _, r := range settled {
			if r.Delivery != store.SubagentDeliveryDelivered {
				t.Fatalf("settled row=%#v", r)
			}
		}
		repeated, err := s.SettleWake(ctx, "wake-2", true)
		if err != nil || len(repeated) != 0 {
			t.Fatalf("repeat=%v %v", repeated, err)
		}
		if err = s.SetPending(ctx, []string{"a"}); err != nil {
			t.Fatal(err)
		}
		pending, err = s.ListPending(ctx, "")
		if err != nil || len(pending) != 0 {
			t.Fatalf("terminal delivery reopened=%v %v", pending, err)
		}
	})
	t.Run("Should acknowledge terminal rows and dispose only selected nonfinal deliveries", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, now := subagentFixture(t)
		var s store.SubagentStore = db.SessionRepo
		for _, id := range []string{"a", "b", "live"} {
			reserveSubagent(t, s, workspace, parent, id, now)
		}
		unchanged, w, err := s.Acknowledge(ctx, "live", "read")
		if err != nil || w != nil || unchanged.Delivery != store.SubagentDeliveryNone {
			t.Fatalf("ack live=%#v %v %v", unchanged, w, err)
		}
		for _, id := range []string{"a", "b"} {
			finalizeSubagent(t, s, id, now)
		}
		if _, err = s.OpenOrJoinWake(ctx, parent, []string{"a", "b"}, "wake"); err != nil {
			t.Fatal(err)
		}
		ack, w, err := s.Acknowledge(ctx, "a", "read")
		if err != nil || w == nil || w.State != "open" || ack.WakeMessageID != nil || ack.AcknowledgedTurnID != "read" {
			t.Fatalf("ack=%#v %#v %v", ack, w, err)
		}
		_, members, err := s.GetWake(ctx, "wake")
		if err != nil || len(members) != 1 || members[0].ID != "b" {
			t.Fatalf("members=%v %v", members, err)
		}
		_, w, err = s.Acknowledge(ctx, "b", "read")
		if err != nil || w == nil || w.State != "canceled" {
			t.Fatalf("empty wake=%#v %v", w, err)
		}
		upgraded, err := s.UpgradeWakePolicy(ctx, "live")
		if err != nil || upgraded.WakePolicy != store.SubagentWakePolicyAlways {
			t.Fatalf("upgrade=%#v %v", upgraded, err)
		}
		if got, err := s.Dispose(
			ctx,
			store.SubagentDisposeFilter{ParentSessionID: parent, ParentTurnID: "other"},
		); err != nil ||
			len(got) != 0 {
			t.Fatalf("foreign turn disposal=%v %v", got, err)
		}
		disposed, err := s.Dispose(
			ctx,
			store.SubagentDisposeFilter{ParentSessionID: parent, IDs: []string{"live", "a"}},
		)
		if err != nil || len(disposed) != 1 || disposed[0].ID != "live" ||
			disposed[0].Delivery != store.SubagentDeliveryDisposed {
			t.Fatalf("dispose=%v %v", disposed, err)
		}
		open, err := s.ListOpenWakes(ctx)
		if err != nil || len(open) != 0 {
			t.Fatalf("open=%v %v", open, err)
		}
	})
	t.Run("Should read pending deliveries for one parent while retaining global recovery", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, now := subagentFixture(t)
		var port store.SubagentStore = db.SessionRepo
		registerSubagentSession(t, db, workspace, "other-parent", "", "", now)
		for _, seed := range []struct{ id, parent string }{{"pending", parent}, {"foreign", "other-parent"}} {
			reserveSubagent(t, port, workspace, seed.parent, seed.id, now)
			finalizeSubagent(t, port, seed.id, now)
		}
		if err := port.SetPending(ctx, []string{"pending", "foreign"}); err != nil {
			t.Fatal(err)
		}
		rows, err := port.ListPending(ctx, parent)
		if err != nil || len(rows) != 1 || rows[0].ID != "pending" {
			t.Fatalf("parent pending rows = %#v, %v", rows, err)
		}
		rows, err = port.ListPending(ctx, "")
		if err != nil || len(rows) != 2 || rows[0].ID != "foreign" || rows[1].ID != "pending" {
			t.Fatalf("recovery pending rows = %#v, %v", rows, err)
		}
		rows, err = port.ListPending(ctx, "missing-parent")
		if err != nil || len(rows) != 0 {
			t.Fatalf("missing parent pending rows = %#v, %v", rows, err)
		}
	})

	t.Run("Should scope parent and workspace pages without duplicating rows at timestamp ties", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, now := subagentFixture(t)
		var port store.SubagentStore = db.SessionRepo
		registerSubagentSession(t, db, workspace, "other-parent", "", "", now)
		reserveSubagent(t, port, workspace, parent, "same-a", now)
		reserveSubagent(t, port, workspace, parent, "same-b", now)
		reserveSubagent(t, port, workspace, "other-parent", "other", now)
		for _, query := range []store.SubagentListQuery{
			{ParentSessionID: parent, Limit: 1},
			{WorkspaceID: workspace, ParentSessionID: parent, Limit: 1},
		} {
			first, err := port.ListSubagents(t.Context(), query)
			if err != nil || len(first.Items) != 1 || first.Items[0].ID != "same-b" || first.NextCursor == "" {
				t.Fatalf("first parent page = %#v, %v", first, err)
			}
			query.Cursor = first.NextCursor
			second, err := port.ListSubagents(t.Context(), query)
			if err != nil || len(second.Items) != 1 || second.Items[0].ID != "same-a" || second.NextCursor != "" {
				t.Fatalf("second parent page = %#v, %v", second, err)
			}
		}
		page, err := port.ListSubagents(t.Context(), store.SubagentListQuery{WorkspaceID: workspace})
		if err != nil || len(page.Items) != 3 || page.Items[0].ID != "same-b" || page.Items[2].ID != "other" {
			t.Fatalf("workspace page = %#v, %v", page, err)
		}
		page, err = port.ListSubagents(t.Context(), store.SubagentListQuery{
			WorkspaceID: "foreign-workspace", ParentSessionID: parent,
		})
		if err != nil || len(page.Items) != 0 {
			t.Fatalf("foreign workspace parent page = %#v, %v", page, err)
		}
	})

	t.Run("Should paginate newest first with query bound opaque cursors", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, now := subagentFixture(t)
		var s store.SubagentStore = db.SessionRepo
		for i := range 3 {
			reserveSubagent(t, s, workspace, parent, fmt.Sprintf("row-%d", i), now.Add(time.Duration(i)*time.Second))
		}
		query := store.SubagentListQuery{
			WorkspaceID:     workspace,
			ParentSessionID: parent,
			Limit:           2,
			Origins:         []string{"delegated"},
			Statuses:        []string{"queued"},
		}
		first, err := s.ListSubagents(ctx, query)
		if err != nil || len(first.Items) != 2 || first.Items[0].ID != "row-2" || first.NextCursor == "" {
			t.Fatalf("first=%#v %v", first, err)
		}
		query.Cursor = first.NextCursor
		second, err := s.ListSubagents(ctx, query)
		if err != nil || len(second.Items) != 1 || second.Items[0].ID != "row-0" || second.NextCursor != "" {
			t.Fatalf("second=%#v %v", second, err)
		}
		query.WorkspaceID = "foreign"
		if _, err = s.ListSubagents(ctx, query); !errors.Is(err, listcursor.ErrInvalid) {
			t.Fatalf("cursor scope=%v", err)
		}
	})

	// Invariant (#1732): urgency order ranks active work (waiting, then working or resumed) ahead
	// of failed, queued and settled rows before each page is cut, and each cursor resumes there.
	t.Run("Should page one parent active work first before cutting each page", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, now := subagentFixture(t)
		var s store.SubagentStore = db.SessionRepo
		at := func(i int) time.Time { return now.Add(time.Duration(i) * time.Second) }
		finalize := func(id, status string, i int) {
			t.Helper()
			if _, ok, err := s.FinalizeSubagent(ctx, store.SubagentFinalize{
				ID: id, Status: status, WorkState: store.SubagentWorkStateResultAvailable, SettledAt: at(i),
			}); err != nil || !ok {
				t.Fatalf("finalize %s = %v, %v", id, ok, err)
			}
		}
		// Oldest first, so newest-first paging would cut the urgent rows off page one.
		for i, id := range []string{"waiting", "failed", "resumed", "queued", "done-a", "done-b"} {
			reserveSubagent(t, s, workspace, parent, id, at(i))
		}
		if _, ok, err := s.UpdateSubagentState(
			ctx, "waiting", store.SubagentStatusWaiting, store.SubagentWorkStateWorking, at(10),
		); err != nil || !ok {
			t.Fatalf("waiting = %v, %v", ok, err)
		}
		finalize("failed", store.SubagentStatusFailed, 10)
		registerSubagentSession(t, db, workspace, "child-resumed", parent, store.SubagentSpawnRole, at(2))
		if _, err := s.LinkChild(ctx, "resumed", "child-resumed", at(2)); err != nil {
			t.Fatal(err)
		}
		if _, ok, err := s.FinalizeSubagent(ctx, store.SubagentFinalize{
			ID: "resumed", Status: store.SubagentStatusCompleted, WorkState: store.SubagentWorkStateResultAvailable,
			ChildActivity: store.SubagentChildActivityIdle, SettledAt: at(10),
		}); err != nil || !ok {
			t.Fatalf("finalize resumed = %v, %v", ok, err)
		}
		if _, ok, err := s.UpdateSubagentChildActivity(
			ctx, "resumed", store.SubagentChildActivityWorking, at(11),
		); err != nil || !ok {
			t.Fatalf("resume = %v, %v", ok, err)
		}
		finalize("done-a", store.SubagentStatusCompleted, 10)
		finalize("done-b", store.SubagentStatusCompleted, 10)

		query := store.SubagentListQuery{ParentSessionID: parent, Order: store.SubagentOrderUrgency, Limit: 2}
		var got []string
		for range 4 {
			page, err := s.ListSubagents(ctx, query)
			if err != nil {
				t.Fatalf("urgency page = %v", err)
			}
			for index := range page.Items {
				row := &page.Items[index]
				got = append(got, row.ID)
			}
			if page.NextCursor == "" {
				break
			}
			query.Cursor = page.NextCursor
		}
		if want := []string{"waiting", "resumed", "failed", "queued", "done-b", "done-a"}; !slices.Equal(got, want) {
			t.Fatalf("urgency order = %v, want %v", got, want)
		}
		// The old urgency rank cannot identify a safe continuation in the new order.
		legacy, err := normalizeSubagentListQuery(
			store.SubagentListQuery{ParentSessionID: parent, Order: store.SubagentOrderUrgency, Limit: 2},
		)
		if err != nil {
			t.Fatal(err)
		}
		fingerprint, err := listcursor.Fingerprint(legacy)
		if err != nil {
			t.Fatal(err)
		}
		legacy.Cursor, err = listcursor.Encode(1, "subagents", fingerprint, subagentPosition{
			CreatedAt: store.FormatTimestamp(at(0)), ID: "waiting", Rank: 0,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.ListSubagents(ctx, legacy); !errors.Is(err, listcursor.ErrInvalid) {
			t.Fatalf("old urgency order: %v", err)
		}
		newest, err := s.ListSubagents(ctx, store.SubagentListQuery{ParentSessionID: parent, Limit: 1})
		if err != nil || len(newest.Items) != 1 || newest.Items[0].ID != "done-b" {
			t.Fatalf("default order page = %#v, %v", newest, err)
		}
		query.Order = store.SubagentOrderNewest
		if _, err := s.ListSubagents(ctx, query); !errors.Is(err, listcursor.ErrInvalid) {
			t.Fatalf("urgency cursor reused under newest order = %v", err)
		}
		if _, err := s.ListSubagents(ctx, store.SubagentListQuery{
			WorkspaceID: workspace, Order: store.SubagentOrderUrgency,
		}); err == nil {
			t.Fatal("workspace-wide urgency order succeeded, want rejection")
		}
	})
}

func TestGlobalDBSubagentStateUpdates(t *testing.T) {
	// Wake policy names remain text across SQLite and serialized subagent rows.
	t.Run("Should round trip wake policies without defaulting an unknown name", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		for _, tc := range []struct {
			policy store.SubagentWakePolicy
			name   string
		}{
			{store.SubagentWakePolicyUnset, ""},
			{store.SubagentWakePolicyAlways, "always"},
			{store.SubagentWakePolicySettledOnly, "settled_only"},
		} {
			row := store.SessionSubagent{WakePolicy: tc.policy}
			// Only the two named policies are permitted by the SQLite constraint.
			if tc.name != "" {
				row = reserveSubagentWithPolicy(t, db, workspace, parent, tc.name, tc.policy, at)
				stored, err := db.SessionRepo.readQueries.GetSubagent(t.Context(), row.ID)
				if err != nil || stored.WakePolicy != tc.name || row.WakePolicy != tc.policy {
					t.Fatalf(
						"stored policy = %q, decoded = %q, want %q, err = %v",
						stored.WakePolicy,
						row.WakePolicy,
						tc.name,
						err,
					)
				}
				stored.WakePolicy = "unexpected"
				if _, err := subagentFromSQL(&stored); err == nil || !strings.Contains(err.Error(), "unexpected") {
					t.Fatalf("unknown stored policy error = %v", err)
				}
			}
			data, err := json.Marshal(row)
			if err != nil {
				t.Fatal(err)
			}
			var wire struct{ WakePolicy *string }
			if err := json.Unmarshal(data, &wire); err != nil || wire.WakePolicy == nil || *wire.WakePolicy != tc.name {
				t.Fatalf("serialized WakePolicy = %s, want %q, err = %v", data, tc.name, err)
			}
			var decoded store.SessionSubagent
			if err := json.Unmarshal(data, &decoded); err != nil || decoded.WakePolicy != tc.policy {
				t.Fatalf("decoded policy = %q, want %q, err = %v", decoded.WakePolicy, tc.name, err)
			}
		}
		row := store.SessionSubagent{WakePolicy: store.SubagentWakePolicyAlways}
		if err := json.Unmarshal([]byte(`{"WakePolicy":"unexpected"}`), &row); err == nil ||
			row.WakePolicy != store.SubagentWakePolicyAlways {
			t.Fatalf("unknown policy changed the row: policy = %q, err = %v", row.WakePolicy, err)
		}
		if _, err := json.Marshal(store.SessionSubagent{WakePolicy: store.SubagentWakePolicy(255)}); err == nil {
			t.Fatal("serialized an invalid wake policy")
		}
	})
	// Invariant: deleting a child stops its cached activity even if a stale observation arrives later.
	t.Run("Should stop deleted children before counting or ordering settled delegations", func(t *testing.T) {
		t.Parallel()
		for _, archived := range []bool{false, true} {
			for _, status := range []string{"completed", "failed", "canceled", "interrupted"} {
				t.Run(
					fmt.Sprintf("Should preserve %s after deleting its child archived=%t", status, archived),
					func(t *testing.T) {
						t.Parallel()
						db, workspace, parent, now := subagentFixture(t)
						ctx := t.Context()
						for _, id := range []string{"deleted", "survivor"} {
							registerSubagentSession(t, db, workspace, "child-"+id, parent, store.SubagentSpawnRole, now)
							reserveSubagent(t, db.SessionRepo, workspace, parent, id, now)
							if _, err := db.LinkChild(ctx, id, "child-"+id, now); err != nil {
								t.Fatal(err)
							}
						}
						activity := store.SubagentChildActivityWorking
						if status == "canceled" || status == "interrupted" {
							activity = store.SubagentChildActivityIdle
						}
						settled, changed, err := db.FinalizeSubagent(ctx, store.SubagentFinalize{
							ID: "deleted", Status: status, Result: new("saved result"), Error: new("saved error"),
							SettledAt: now.Add(time.Second), ChildActivity: activity,
						})
						if err != nil || !changed {
							t.Fatal(settled, changed, err)
						}
						observed, err := db.GetSubagentByChild(ctx, "child-deleted")
						if err != nil || observed.ChildActivity != activity {
							t.Fatal(observed, err)
						}
						reserveSubagent(t, db.SessionRepo, workspace, parent, "queued", now.Add(time.Second))
						if archived {
							archiveSessionRowForCleanupTest(t, db, "child-deleted", now)
							err = db.DeleteArchivedSession(
								ctx,
								store.ArchivedSessionDelete{
									SessionID:   "child-deleted",
									ProfileID:   store.DefaultProfileID,
									WorkspaceID: workspace,
								},
							)
						} else {
							err = db.DeleteSession(ctx, "child-deleted")
						}
						if err != nil {
							t.Fatal(err)
						}
						if row, changed, err := db.UpdateSubagentChildActivity(
							ctx, observed.ID, observed.ChildActivity, now.Add(2*time.Second),
						); err != nil || changed || row.ChildActivity != store.SubagentChildActivityStopped {
							t.Fatal(row, changed, err)
						}
						got, err := db.GetSubagent(ctx, workspace, "deleted")
						if err != nil || got.ChildSessionID != nil ||
							got.ChildActivity != store.SubagentChildActivityStopped ||
							got.Status != status ||
							got.Result == nil ||
							*got.Result != *settled.Result ||
							got.Error == nil ||
							*got.Error != *settled.Error ||
							got.SettledAt == nil ||
							!got.SettledAt.Equal(*settled.SettledAt) {
							t.Fatal(got, err)
						}
						summaries, err := db.Summaries(ctx, []string{parent})
						wantFailed := 0
						wantOrder := []string{"survivor", "queued", "deleted"}
						if status == "failed" {
							wantFailed = 1
							wantOrder = []string{"survivor", "deleted", "queued"}
						}
						if got := summaries[parent]; err != nil || got.Total != 3 || got.Live != 2 ||
							got.Resumed != 0 || got.Failed != wantFailed {
							t.Fatal(got, err)
						}
						page, err := db.ListSubagents(ctx, store.SubagentListQuery{
							ParentSessionID: parent, Order: store.SubagentOrderUrgency,
						})
						if err != nil {
							t.Fatal(err)
						}
						var order []string
						for index := range page.Items {
							row := &page.Items[index]
							order = append(order, row.ID)
						}
						if !slices.Equal(order, wantOrder) {
							t.Fatalf("urgency order = %v, want %v", order, wantOrder)
						}
						survivor, err := db.GetSubagent(ctx, workspace, "survivor")
						if err != nil || survivor.ChildSessionID == nil ||
							survivor.ChildActivity != store.SubagentChildActivityWorking {
							t.Fatal(survivor, err)
						}
					},
				)
			}
		}
	})
	t.Run("Should terminalise a deleted child of a non-terminal delegation", func(t *testing.T) {
		t.Parallel()
		priorError := "preexisting failure"
		priorSettled := time.Date(2026, 10, 8, 11, 0, 0, 0, time.UTC)
		cases := []struct {
			name         string
			status       string
			activity     store.SubagentChildActivity
			priorError   *string
			priorSettled *time.Time
			wantError    string
			wakePolicy   store.SubagentWakePolicy
			archived     bool
		}{
			{
				name: "Should interrupt running work", status: store.SubagentStatusRunning,
				activity:  store.SubagentChildActivityWorking,
				wantError: "delegation interrupted: child session deleted",
			},
			{
				name: "Should interrupt queued work", status: store.SubagentStatusQueued,
				activity:  store.SubagentChildActivityIdle,
				wantError: "delegation interrupted: child session deleted",
			},
			{
				name: "Should interrupt waiting work", status: store.SubagentStatusWaiting,
				activity:  store.SubagentChildActivityIdle,
				wantError: "delegation interrupted: child session deleted",
			},
			{
				name: "Should interrupt work with already stopped activity", status: store.SubagentStatusRunning,
				activity:  store.SubagentChildActivityStopped,
				wantError: "delegation interrupted: child session deleted",
			},
			{
				name: "Should preserve prior error and settlement", status: store.SubagentStatusRunning,
				activity:   store.SubagentChildActivityWorking,
				priorError: &priorError, priorSettled: &priorSettled,
				wantError: priorError,
			},
			{
				name: "Should retain an always wake", status: store.SubagentStatusRunning,
				activity: store.SubagentChildActivityWorking, wakePolicy: store.SubagentWakePolicyAlways,
				wantError: "delegation interrupted: child session deleted",
			},
			{
				name: "Should interrupt archived child work", status: store.SubagentStatusRunning,
				activity: store.SubagentChildActivityStopped, archived: true,
				wantError: "delegation interrupted: child session deleted",
			},
		}
		for _, test := range cases {
			t.Run(test.name, func(t *testing.T) {
				t.Parallel()
				db, workspace, parent, now := subagentFixture(t)
				ctx := t.Context()
				registerSubagentSession(t, db, workspace, "child", parent, store.SubagentSpawnRole, now)
				if test.wakePolicy == store.SubagentWakePolicyAlways {
					reserveSubagentWithPolicy(
						t, db.SessionRepo, workspace, parent, "delegation",
						store.SubagentWakePolicyAlways, now,
					)
				} else {
					reserveSubagent(t, db.SessionRepo, workspace, parent, "delegation", now)
				}
				if _, err := db.LinkChild(ctx, "delegation", "child", now); err != nil {
					t.Fatal(err)
				}
				if test.wakePolicy == store.SubagentWakePolicyAlways {
					pendingBefore, err := db.HasPendingSubagentWake(ctx, workspace, parent)
					if err != nil || !pendingBefore {
						t.Fatalf("fixture pending wake = %v, %v; want true", pendingBefore, err)
					}
				}
				var errorValue any
				if test.priorError != nil {
					errorValue = *test.priorError
				}
				var settledValue any
				if test.priorSettled != nil {
					settledValue = store.FormatTimestamp(*test.priorSettled)
				}
				if _, err := db.DB().ExecContext(ctx,
					`UPDATE session_subagents SET status = ?, child_activity = ?, error = ?, settled_at = ? WHERE id = ?`,
					test.status, test.activity.String(), errorValue, settledValue, "delegation",
				); err != nil {
					t.Fatal(err)
				}
				var err error
				if test.archived {
					if _, err := db.DB().ExecContext(ctx, `UPDATE sessions SET archived_at = ? WHERE id = ?`,
						store.FormatTimestamp(now), "child"); err != nil {
						t.Fatal(err)
					}
					err = db.DeleteArchivedSession(ctx, store.ArchivedSessionDelete{
						SessionID: "child", WorkspaceID: workspace, ProfileID: store.DefaultProfileID,
					})
				} else {
					err = db.DeleteSession(ctx, "child")
				}
				if err != nil {
					t.Fatal(err)
				}
				got, err := db.GetSubagent(ctx, workspace, "delegation")
				if err != nil {
					t.Fatal(err)
				}
				if got.Status != store.SubagentStatusInterrupted ||
					got.WorkState != store.SubagentWorkStateResultAvailable ||
					got.ChildActivity != store.SubagentChildActivityStopped ||
					got.ChildSessionID != nil ||
					got.Error == nil || *got.Error != test.wantError ||
					got.SettledAt == nil {
					t.Fatalf("deleted child left a non-terminal delegation: %+v", got)
				}
				if test.priorSettled != nil &&
					store.FormatTimestamp(*got.SettledAt) != store.FormatTimestamp(*test.priorSettled) {
					t.Fatalf("settled_at = %s, want %s preserved", got.SettledAt, test.priorSettled)
				}
				summaries, err := db.Summaries(ctx, []string{parent})
				if err != nil || summaries[parent].Live != 0 {
					t.Fatalf("summaries = %+v, %v; want no live subagent", summaries[parent], err)
				}
				pending, err := db.HasPendingSubagentWake(ctx, workspace, parent)
				if err != nil || !pending || got.Delivery != store.SubagentDeliveryPending {
					t.Fatalf("pending interruption = %v, delivery = %s, error = %v", pending, got.Delivery, err)
				}
			})
		}
	})

	t.Run("Should preserve a completed child's pending result", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, now := subagentFixture(t)
		ctx := t.Context()
		registerSubagentSession(t, db, workspace, "child", parent, store.SubagentSpawnRole, now)
		reserveSubagent(t, db.SessionRepo, workspace, parent, "delegation", now)
		if _, err := db.LinkChild(ctx, "delegation", "child", now); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().ExecContext(ctx,
			`UPDATE session_subagents SET status = ?, work_state = ?, result = ?, delivery = ?, child_activity = ? WHERE id = ?`,
			store.SubagentStatusCompleted, store.SubagentWorkStateResultAvailable,
			"saved result", "pending", store.SubagentChildActivityWorking.String(), "delegation",
		); err != nil {
			t.Fatal(err)
		}
		if err := db.DeleteSession(ctx, "child"); err != nil {
			t.Fatal(err)
		}
		got, err := db.GetSubagent(ctx, workspace, "delegation")
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != store.SubagentStatusCompleted || got.Delivery != "pending" ||
			got.Result == nil || *got.Result != "saved result" || got.ChildSessionID != nil {
			t.Fatalf("completed child lost its pending result: %+v", got)
		}
		pending, err := db.HasPendingSubagentWake(ctx, workspace, parent)
		if err != nil || !pending {
			t.Fatalf("HasPendingSubagentWake = %v, %v; want true for a pending result", pending, err)
		}
	})

	t.Run("Should roll back child activity when deleting the session fails", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, now := subagentFixture(t)
		ctx := t.Context()
		registerSubagentSession(t, db, workspace, "child", parent, store.SubagentSpawnRole, now)
		reserveSubagent(t, db.SessionRepo, workspace, parent, "delegation", now)
		if _, err := db.LinkChild(ctx, "delegation", "child", now); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().ExecContext(ctx, `CREATE TRIGGER prevent_child_delete BEFORE DELETE ON sessions
			WHEN OLD.id = 'child' BEGIN SELECT RAISE(ABORT, 'forced delete failure'); END`); err != nil {
			t.Fatal(err)
		}
		if err := db.DeleteSession(ctx, "child"); err == nil ||
			!strings.Contains(err.Error(), "forced delete failure") {
			t.Fatalf("DeleteSession() error = %v, want forced delete failure", err)
		}
		got, err := db.GetSubagent(ctx, workspace, "delegation")
		if err != nil || got.ChildSessionID == nil || *got.ChildSessionID != "child" ||
			got.ChildActivity != store.SubagentChildActivityWorking || !got.UpdatedAt.Equal(now) {
			t.Fatal(got, err)
		}
	})
	t.Run("Should keep the linked roster row until child deletion commits", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, now := subagentFixture(t)
		ctx := t.Context()
		registerSubagentSession(t, db, workspace, "child", parent, store.SubagentSpawnRole, now)
		reserveSubagent(t, db.SessionRepo, workspace, parent, "delegation", now)
		if _, err := db.LinkChild(ctx, "delegation", "child", now); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().ExecContext(ctx, `CREATE TRIGGER prevent_linked_delete BEFORE DELETE ON sessions
			WHEN OLD.id = 'child' BEGIN SELECT RAISE(ABORT, 'forced delete failure'); END`); err != nil {
			t.Fatal(err)
		}
		if err := db.DeleteSessionWithSubagent(ctx, "child", workspace, "delegation"); err == nil ||
			!strings.Contains(err.Error(), "forced delete failure") {
			t.Fatalf("delete error = %v, want forced delete failure", err)
		}
		got, err := db.GetSubagentByChild(ctx, "child")
		if err != nil || got.ID != "delegation" || !cleanupSessionExists(t, db, "child") {
			t.Fatalf("linked delete lost retry target: %q, %v", got.ID, err)
		}
		if _, err := db.DB().ExecContext(ctx, `DROP TRIGGER prevent_linked_delete`); err != nil {
			t.Fatal(err)
		}
		if err := db.DeleteSessionWithSubagent(ctx, "child", workspace, "delegation"); err != nil {
			t.Fatal(err)
		}
		_, err = db.GetSubagent(ctx, workspace, "delegation")
		if !errors.Is(err, store.ErrSubagentNotFound) || cleanupSessionExists(t, db, "child") {
			t.Fatalf("retry kept the child or roster row: %v", err)
		}
	})
	t.Run("Should reconcile stale terminal activity without a child and preserve other rows", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, now := subagentFixture(t)
		ctx := t.Context()
		for _, id := range []string{"working", "idle", "live", "native"} {
			row := reserveSubagent(t, db.SessionRepo, workspace, parent, id, now)
			if id != "live" {
				finalizeSubagent(t, db.SessionRepo, row.ID, now)
			}
		}
		if _, err := db.DB().ExecContext(ctx, `UPDATE session_subagents SET child_activity =
			CASE WHEN id = 'idle' THEN 'idle' ELSE 'working' END,
			origin = CASE WHEN id = 'native' THEN 'provider_native' ELSE origin END`); err != nil {
			t.Fatal(err)
		}
		rows, err := db.ReconcileStoppedChildActivity(ctx)
		if err != nil || len(rows) != 2 {
			t.Fatal(rows, err)
		}
		for index := range rows {
			row := &rows[index]
			if (row.ID != "working" && row.ID != "idle") || row.ChildActivity != store.SubagentChildActivityStopped {
				t.Fatal(row)
			}
		}
		for _, id := range []string{"live", "native"} {
			row, err := db.GetSubagent(ctx, workspace, id)
			if err != nil || row.ChildActivity != store.SubagentChildActivityWorking {
				t.Fatal(row, err)
			}
		}
		if again, err := db.ReconcileStoppedChildActivity(ctx); err != nil || len(again) != 0 {
			t.Fatal(again, err)
		}
	})
	t.Run(
		"Should persist later native titles without changing delegated rows or replay timestamps",
		func(t *testing.T) {
			t.Parallel()
			db, workspace, parent, now := subagentFixture(t)
			row := store.SessionSubagent{
				ID:                 "native",
				WorkspaceID:        workspace,
				ParentSessionID:    parent,
				ParentTurnID:       "turn",
				Origin:             store.SubagentOriginProviderNative,
				ProviderToolCallID: "tool",
				IdempotencyKey:     "tool",
				RequestFingerprint: "native:tool",
				Title:              "Task",
				Depth:              1,
				WakePolicy:         store.SubagentWakePolicySettledOnly,
			}
			_, _, err := db.ReserveSubagent(t.Context(), &row)
			if err != nil {
				t.Fatal(err)
			}
			updated, changed, err := db.UpdateNativeSubagentTitle(
				t.Context(),
				row.ID,
				"Survey risks",
				now.Add(time.Second),
			)
			if err != nil || !changed || updated.Title != "Survey risks" {
				t.Fatal(updated, changed, err)
			}
			replayed, changed, err := db.UpdateNativeSubagentTitle(
				t.Context(),
				row.ID,
				updated.Title,
				now.Add(2*time.Second),
			)
			if err != nil || changed || !replayed.UpdatedAt.Equal(updated.UpdatedAt) {
				t.Fatal(replayed, changed, err)
			}
			delegated := reserveSubagent(t, db.SessionRepo, workspace, parent, "delegated-title", now)
			unchanged, changed, err := db.UpdateNativeSubagentTitle(
				t.Context(),
				delegated.ID,
				"Wrong",
				now.Add(time.Second),
			)
			if err != nil || changed || unchanged.Title != delegated.Title {
				t.Fatal(unchanged, changed, err)
			}
		},
	)
	// Invariant: a later event fills the runtime without blanking it, usage only rises within a run, and
	// neither write reaches a delegated row.
	t.Run("Should fill native runtime and raise usage on native rows only", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, now := subagentFixture(t)
		row := store.SessionSubagent{
			ID:                 "native",
			WorkspaceID:        workspace,
			ParentSessionID:    parent,
			ParentTurnID:       "turn",
			Origin:             store.SubagentOriginProviderNative,
			ProviderToolCallID: "tool",
			IdempotencyKey:     "tool",
			RequestFingerprint: "native:tool",
			Title:              "Task",
			Depth:              1,
			WakePolicy:         store.SubagentWakePolicySettledOnly,
		}
		if _, _, err := db.ReserveSubagent(t.Context(), &row); err != nil {
			t.Fatal(err)
		}
		at := now.Add(time.Second)
		updated, changed, err := db.UpdateNativeSubagentRuntime(t.Context(), row.ID, "sonnet", "Explore", at)
		if err != nil || !changed || updated.RuntimeModel != "sonnet" || updated.Role != "Explore" {
			t.Fatal(updated, changed, err)
		}
		kept, changed, err := db.UpdateNativeSubagentRuntime(t.Context(), row.ID, "", "", at)
		if err != nil || changed || kept.RuntimeModel != "sonnet" || kept.Role != "Explore" {
			t.Fatal(kept, changed, err)
		}
		if updated.Usage != nil {
			t.Fatal(updated.Usage)
		}
		raised, changed, err := db.UpdateSubagentUsage(
			t.Context(), row.ID, "0001", store.SubagentUsage{TotalTokens: 900, ToolUses: 4}, at,
		)
		if err != nil || !changed || raised.Usage == nil || raised.Usage.TotalTokens != 900 {
			t.Fatal(raised, changed, err)
		}
		stale, changed, err := db.UpdateSubagentUsage(
			t.Context(), row.ID, "0001", store.SubagentUsage{TotalTokens: 100, ToolUses: 1}, at,
		)
		if err != nil || changed || stale.Usage == nil || stale.Usage.TotalTokens != 900 || stale.Usage.ToolUses != 4 {
			t.Fatal(stale, changed, err)
		}
		mixed, changed, err := db.UpdateSubagentUsage(
			t.Context(), row.ID, "0001", store.SubagentUsage{TotalTokens: 1000, ToolUses: 3}, at,
		)
		if err != nil || !changed || mixed.Usage.TotalTokens != 1000 || mixed.Usage.ToolUses != 4 {
			t.Fatal(mixed, changed, err)
		}
		reported := store.SubagentUsage{TotalTokens: 50, ToolUses: 1}
		newRun, changed, err := db.UpdateSubagentUsage(t.Context(), row.ID, "0002", reported, at.Add(time.Second))
		if err != nil || !changed || newRun.Usage == nil || *newRun.Usage != reported {
			t.Fatal(newRun, changed, err)
		}
		delegated := reserveSubagent(t, db.SessionRepo, workspace, parent, "delegated-usage", now)
		untouched, changed, err := db.UpdateSubagentUsage(
			t.Context(), delegated.ID, "0001", store.SubagentUsage{TotalTokens: 1, ToolUses: 1}, at,
		)
		if err != nil || changed || untouched.Usage != nil {
			t.Fatal(untouched, changed, err)
		}
	})
	t.Run("Should persist the active native run before its counters arrive", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, at := subagentFixture(t)
		row, _, err := db.ReserveSubagent(ctx, &store.SessionSubagent{
			ID: "native", WorkspaceID: workspace, ParentSessionID: parent, ParentTurnID: "turn",
			Origin: store.SubagentOriginProviderNative, ProviderToolCallID: "tool", IdempotencyKey: "tool",
			RequestFingerprint: "native:tool", Title: "Task", Depth: 1, Status: store.SubagentStatusRunning,
			WakePolicy: store.SubagentWakePolicySettledOnly, CreatedAt: at, UpdatedAt: at,
		})
		if err != nil {
			t.Fatal(err)
		}
		usage := store.SubagentUsage{TotalTokens: 40, ToolUses: 2}
		if _, _, err := db.UpdateSubagentUsage(ctx, row.ID, "", usage, at); err != nil {
			t.Fatal(err)
		}
		first, changed, err := db.BindNativeSubagentRun(ctx, row.ID, "turn", "0001", 1, nil, at)
		if err != nil || !changed || first.Usage == nil || *first.Usage != usage || first.NativeRunID() != "0001" {
			t.Fatalf("first binding = %+v, changed = %t, error = %v", first, changed, err)
		}
		next, changed, err := db.BindNativeSubagentRun(ctx, row.ID, "turn", "0002", 2, nil, at.Add(time.Second))
		if err != nil || !changed || next.Usage != nil || next.NativeRunID() != "0002" || next.NativeResumeSeq != 0 ||
			first.NativeRunID() != "0001" || *first.Usage != usage {
			t.Fatalf("replacement = %+v, prior = %+v, changed = %t, error = %v", next, first, changed, err)
		}
		for _, frame := range []struct{ turn, run string }{{"turn", "0001"}, {"turn", "0002"}, {"other", "0003"}} {
			if _, changed, err := db.BindNativeSubagentRun(
				ctx,
				row.ID,
				frame.turn,
				frame.run,
				3,
				nil,
				at,
			); err != nil ||
				changed {
				t.Fatalf("unexpected binding for %+v, changed = %t, error = %v", frame, changed, err)
			}
		}
		stop := at.Add(2 * time.Second)
		if _, _, err := db.FinalizeSubagent(ctx, store.SubagentFinalize{
			ID: row.ID, Status: store.SubagentStatusInterrupted, SettledAt: stop,
		}); err != nil {
			t.Fatal(err)
		}
		listed, err := db.ListNativeReplayCandidates(ctx, at, store.NativeReplayCursor{}, 1)
		if err != nil || len(listed) != 1 || listed[0].NativeRunID() != "0002" || listed[0].Usage != nil {
			t.Fatalf("persisted replay candidates = %+v, error = %v", listed, err)
		}
		if _, changed, err := db.BindNativeSubagentRun(
			ctx,
			row.ID,
			"turn",
			"0003",
			4,
			nil,
			stop,
		); err != nil ||
			changed {
			t.Fatalf("terminal binding changed = %t, error = %v", changed, err)
		}
		got, changed, err := db.UpdateSubagentUsage(ctx, row.ID, "0003", usage, stop.Add(time.Second))
		if err != nil || changed || got.Usage != nil || got.NativeRunID() != "0002" {
			t.Fatalf("foreign totals = %+v, changed = %t, error = %v", got, changed, err)
		}
		got, changed, err = db.UpdateSubagentUsage(ctx, row.ID, "0002", usage, stop.Add(2*time.Second))
		if err != nil || !changed || got.Usage == nil || *got.Usage != usage ||
			got.Status != store.SubagentStatusInterrupted {
			t.Fatalf("matching totals = %+v, changed = %t, error = %v", got, changed, err)
		}
		// Anonymous activity retains the old owner until a newer identified
		// frame replaces both the accounting run and the replay boundary.
		resumed, changed, err := db.ResumeNativeSubagent(ctx, row.ID, "turn", "", 5, stop.Add(3*time.Second))
		if err != nil || !changed || resumed.NativeResumeSeq != 5 || resumed.NativeRunID() != "0002" {
			t.Fatalf("anonymous resume = %+v, changed = %t, error = %v", resumed, changed, err)
		}
		boundAt := stop.Add(4 * time.Second)
		reported := store.SubagentUsage{TotalTokens: 7, ToolUses: 1}
		got, changed, err = db.BindNativeSubagentRun(ctx, row.ID, "turn", "0003", 7, &reported, boundAt)
		if err != nil || !changed || got.NativeResumeSeq != 7 || got.NativeRunID() != "0003" ||
			got.Usage == nil || *got.Usage != reported {
			t.Fatalf("bound replacement = %+v, usage = %+v, changed = %t, error = %v", got, got.Usage, changed, err)
		}
		got, changed, err = db.BindNativeSubagentRun(ctx, row.ID, "turn", "0004", 6, &usage, boundAt)
		if err != nil || changed || got.NativeResumeSeq != 7 || got.NativeRunID() != "0003" ||
			got.Usage == nil || *got.Usage != reported {
			t.Fatalf("stale binding = %+v, usage = %+v, changed = %t, error = %v", got, got.Usage, changed, err)
		}
		got, changed, err = db.BindNativeSubagentRun(ctx, row.ID, "turn", "0004", 8, nil, boundAt)
		if err != nil || !changed || got.NativeResumeSeq != 8 || got.NativeRunID() != "0004" || got.Usage != nil {
			t.Fatalf("counterless binding = %+v, changed = %t, error = %v", got, changed, err)
		}
	})
	// Once bound, an interrupted task keeps its run even when another run reports higher totals.
	t.Run("Should bind final usage once and preserve the interrupted run", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, at := subagentFixture(t)
		row, _, err := db.ReserveSubagent(ctx, &store.SessionSubagent{
			ID: "native", WorkspaceID: workspace, ParentSessionID: parent, ParentTurnID: "turn",
			Origin: store.SubagentOriginProviderNative, ProviderToolCallID: "tool", IdempotencyKey: "tool",
			RequestFingerprint: "native:tool", Title: "Task", Depth: 1, Status: store.SubagentStatusRunning,
			WakePolicy: store.SubagentWakePolicySettledOnly, CreatedAt: at, UpdatedAt: at,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, changed, err := db.FinalizeSubagent(ctx, store.SubagentFinalize{
			ID: row.ID, Status: store.SubagentStatusInterrupted, SettledAt: at,
		}); err != nil || !changed {
			t.Fatal(changed, err)
		}
		usage := store.SubagentUsage{TotalTokens: 50, ToolUses: 2}
		got, changed, err := db.UpdateSubagentUsage(ctx, row.ID, "0002", usage, at.Add(time.Second))
		if err != nil || !changed || got.Usage == nil || *got.Usage != usage {
			t.Fatalf("first totals = %+v, changed = %t, err = %v", got, changed, err)
		}
		final := store.SubagentUsage{TotalTokens: 77, ToolUses: 4}
		for _, run := range []string{"", "0001", "0003"} {
			stale, changed, err := db.UpdateSubagentUsage(ctx, row.ID, run, final, at.Add(2*time.Second))
			if err != nil || changed || stale.Usage == nil || *stale.Usage != usage ||
				!stale.UpdatedAt.Equal(got.UpdatedAt) {
				t.Fatalf("run %q changed interrupted usage: %+v, changed = %t, err = %v", run, stale, changed, err)
			}
		}
		got, changed, err = db.UpdateSubagentUsage(ctx, row.ID, "0002", final, at.Add(3*time.Second))
		if err != nil || !changed || got.Usage == nil || *got.Usage != final ||
			got.Status != store.SubagentStatusInterrupted || got.SettledAt == nil || !got.SettledAt.Equal(at) {
			t.Fatalf("final totals = %+v, changed = %t, err = %v", got, changed, err)
		}
	})
	// Invariant: child_activity changes only on delegated rows, never touches the terminal outcome,
	// and boot reconciliation marks settled rows whose child session is stopped.
	t.Run("Should record delegated child activity and reconcile stopped children", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, now := subagentFixture(t)
		rows := map[string]store.SessionSubagent{}
		for _, id := range []string{"stopped-child", "active-child", "live-row"} {
			registerSubagentSession(t, db, workspace, "child-"+id, parent, store.SubagentSpawnRole, now)
			reserveSubagent(t, db.SessionRepo, workspace, parent, id, now)
			linked, err := db.LinkChild(ctx, id, "child-"+id, now)
			if err != nil || linked.ChildActivity != store.SubagentChildActivityWorking {
				t.Fatal(linked, err)
			}
			rows[id] = linked
		}
		if _, err := db.DB().
			ExecContext(ctx, `UPDATE sessions SET state = 'active' WHERE id = 'child-active-child'`); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"stopped-child", "active-child"} {
			settled, changed, err := db.FinalizeSubagent(ctx, store.SubagentFinalize{
				ID: id, Status: store.SubagentStatusCompleted, Result: new("done"),
				ChildActivity: store.SubagentChildActivityIdle, SettledAt: now,
			})
			if err != nil || !changed || settled.ChildActivity != store.SubagentChildActivityIdle {
				t.Fatal(settled, changed, err)
			}
			rows[id] = settled
		}
		later := now.Add(time.Minute)
		working, changed, err := db.UpdateSubagentChildActivity(
			ctx,
			"active-child",
			store.SubagentChildActivityWorking,
			later,
		)
		if err != nil || !changed || working.ChildActivity != store.SubagentChildActivityWorking ||
			working.Status != store.SubagentStatusCompleted || *working.Result != "done" ||
			!working.SettledAt.Equal(*rows["active-child"].SettledAt) || !working.UpdatedAt.Equal(later) {
			t.Fatal(working, changed, err)
		}
		replayed, changed, err := db.UpdateSubagentChildActivity(
			ctx, "active-child", store.SubagentChildActivityWorking, later.Add(time.Minute),
		)
		if err != nil || changed || !replayed.UpdatedAt.Equal(later) {
			t.Fatal(replayed, changed, err)
		}
		if _, _, err := db.UpdateSubagentChildActivity(
			ctx,
			"active-child",
			store.SubagentChildActivity(9),
			later,
		); err == nil {
			t.Fatal("invalid child activity was accepted")
		}
		native := store.SessionSubagent{
			ID: "native", WorkspaceID: workspace, ParentSessionID: parent, ParentTurnID: "turn",
			Origin: store.SubagentOriginProviderNative, ProviderToolCallID: "tool", IdempotencyKey: "tool",
			RequestFingerprint: "native:tool", Title: "Task", Depth: 1, WakePolicy: store.SubagentWakePolicySettledOnly,
		}
		if _, _, err := db.ReserveSubagent(ctx, &native); err != nil {
			t.Fatal(err)
		}
		if row, changed, err := db.UpdateSubagentChildActivity(
			ctx,
			"native",
			store.SubagentChildActivityIdle,
			later,
		); err != nil || changed ||
			row.ChildActivity != store.SubagentChildActivityUnknown {
			t.Fatal(row, changed, err)
		}
		reconciled, err := db.ReconcileStoppedChildActivity(ctx)
		if err != nil || len(reconciled) != 1 || reconciled[0].ID != "stopped-child" ||
			reconciled[0].ChildActivity != store.SubagentChildActivityStopped ||
			reconciled[0].Status != store.SubagentStatusCompleted {
			t.Fatal(reconciled, err)
		}
		for id, want := range map[string]store.SubagentChildActivity{
			"active-child": store.SubagentChildActivityWorking,
			"live-row":     store.SubagentChildActivityWorking,
		} {
			if row, err := db.GetSubagent(ctx, workspace, id); err != nil || row.ChildActivity != want {
				t.Fatal(id, row, err)
			}
		}
		if again, err := db.ReconcileStoppedChildActivity(ctx); err != nil || len(again) != 0 {
			t.Fatal(again, err)
		}
		// A finalization that reports no activity (cancel, failure) keeps the known one.
		failed, changed, err := db.FinalizeSubagent(ctx, store.SubagentFinalize{
			ID: "live-row", Status: store.SubagentStatusFailed, Error: new("interrupted"), SettledAt: later,
		})
		if err != nil || !changed || failed.ChildActivity != store.SubagentChildActivityWorking {
			t.Fatal(failed, changed, err)
		}
		// Settled rows whose child works again count as resumed (displayed running), not failed;
		// Live keeps counting only nonterminal rows, which gate parent settlement.
		summaries, err := db.Summaries(ctx, []string{parent})
		if got := summaries[parent]; err != nil || got.Total != 4 || got.Resumed != 2 || got.Failed != 0 ||
			got.Live != 1 || got.MostUrgent != "running" {
			t.Fatal(got, err)
		}
	})
	t.Run("Should update only nonterminal state and preserve unchanged timestamps", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, workspace, parent, now := subagentFixture(t)
		var port store.SubagentStore = db.SessionRepo
		original := reserveSubagent(t, port, workspace, parent, "state", now)
		row, changed, err := port.UpdateSubagentState(
			ctx,
			original.ID,
			original.Status,
			original.WorkState,
			now.Add(time.Second),
		)
		if err != nil || changed || !row.UpdatedAt.Equal(original.UpdatedAt) {
			t.Fatalf("unchanged = %#v, %v, %v", row, changed, err)
		}
		transitions := []struct{ status, work string }{
			{store.SubagentStatusRunning, store.SubagentWorkStateWorking},
			{store.SubagentStatusWaiting, store.SubagentWorkStateWaitingForChildren},
			{store.SubagentStatusWaiting, store.SubagentWorkStateResultAvailable},
			{store.SubagentStatusQueued, store.SubagentWorkStateWorking},
		}
		for i, transition := range transitions {
			at := now.Add(time.Duration(i+2) * time.Second)
			row, changed, err = port.UpdateSubagentState(ctx, original.ID, transition.status, transition.work, at)
			if err != nil || !changed || row.Status != transition.status || row.WorkState != transition.work ||
				!row.UpdatedAt.Equal(at) {
				t.Fatalf("transition %d = %#v, %v, %v", i, row, changed, err)
			}
			if row.PendingTask == nil || *row.PendingTask != *original.PendingTask ||
				row.ParentSessionID != original.ParentSessionID {
				t.Fatalf("transition changed reservation = %#v", row)
			}
		}
		for _, invalid := range []struct{ status, work string }{
			{store.SubagentStatusCompleted, store.SubagentWorkStateResultAvailable},
			{"invalid", store.SubagentWorkStateWorking},
			{store.SubagentStatusRunning, "invalid"},
		} {
			if _, _, err := port.UpdateSubagentState(ctx, original.ID, invalid.status, invalid.work, now); err == nil {
				t.Fatalf("accepted invalid transition = %#v", invalid)
			}
		}
		preserved, err := port.GetSubagent(ctx, workspace, original.ID)
		if err != nil || preserved.Status != row.Status || preserved.WorkState != row.WorkState ||
			!preserved.UpdatedAt.Equal(row.UpdatedAt) {
			t.Fatalf("invalid transition mutated row = %#v, %v", preserved, err)
		}
		if _, _, err := port.UpdateSubagentState(
			ctx,
			"missing",
			store.SubagentStatusRunning,
			store.SubagentWorkStateWorking,
			now,
		); !errors.Is(
			err,
			store.ErrSubagentNotFound,
		) {
			t.Fatalf("missing = %v", err)
		}
	})
	for _, status := range []string{store.SubagentStatusCompleted, store.SubagentStatusFailed, store.SubagentStatusCanceled, store.SubagentStatusInterrupted} {
		t.Run("Should preserve terminal "+status+" state", func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db, workspace, parent, now := subagentFixture(t)
			var port store.SubagentStore = db.SessionRepo
			reserveSubagent(t, port, workspace, parent, "terminal", now)
			final, changed, err := port.FinalizeSubagent(
				ctx,
				store.SubagentFinalize{
					ID:        "terminal",
					Status:    status,
					WorkState: store.SubagentWorkStateResultAvailable,
					Result:    new("result"),
					SettledAt: now,
				},
			)
			if err != nil || !changed {
				t.Fatalf("final=%#v %v %v", final, changed, err)
			}
			row, changed, err := port.UpdateSubagentState(
				ctx,
				"terminal",
				store.SubagentStatusRunning,
				store.SubagentWorkStateWorking,
				now.Add(time.Hour),
			)
			if err != nil || changed || !reflect.DeepEqual(row, final) {
				t.Fatalf("terminal moved=%#v %v %v", row, changed, err)
			}
		})
	}
}

func TestGlobalDBSubagentWakeInputRewrite(t *testing.T) {
	cases := []struct {
		name, wakeState, inputState string
		wantError                   bool
	}{
		{"Should rewrite an open queued wake in place", "open", "queued", false},
		{"Should reject a dispatched wake", "dispatched", "queued", true},
		{"Should reject a settled wake", "settled", "queued", true},
		{"Should reject a canceled wake", "canceled", "queued", true},
		{"Should reject an input already claimed by the pump", "open", "dispatching", true},
		{"Should reject a sent input", "open", "sent", true},
		{"Should reject a failed input", "open", "failed", true},
		{"Should reject a canceled input", "open", "canceled", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db, workspace, parent, now := subagentFixture(t)
			var port store.SubagentStore = db.SessionRepo
			reserveSubagent(t, port, workspace, parent, "rewrite", now)
			finalizeSubagent(t, port, "rewrite", now)
			if _, err := port.OpenOrJoinWake(ctx, parent, []string{"rewrite"}, "wake"); err != nil {
				t.Fatal(err)
			}
			before, _, err := db.EnqueueSessionInput(ctx, store.SessionInputQueueInsert{
				ID:        "wake-input",
				SessionID: parent,
				MessageID: "wake",
				TurnID:    "wake-turn",
				Priority:  1,
				Text:      "original",
				QueueCap:  10,
				Now:       now,
				OwnerKind: store.SessionInputOwnerSynthetic,
				SyntheticPrompt: &store.SessionInputSyntheticPrompt{
					RunID:    "run",
					Delivery: "followup",
					Metadata: json.RawMessage(`{"subagent_ids":["a","b"]}`),
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if err = port.SetWakeInput(ctx, "wake", "queue", before.ID); err != nil {
				t.Fatal(err)
			}
			if _, err = db.db.ExecContext(
				ctx,
				`UPDATE session_subagent_wakes SET state=? WHERE wake_message_id='wake'`,
				tc.wakeState,
			); err != nil {
				t.Fatal(err)
			}
			if _, err = db.db.ExecContext(
				ctx,
				`UPDATE session_input_queue SET status=? WHERE id=?`,
				tc.inputState,
				before.ID,
			); err != nil {
				t.Fatal(err)
			}
			before.Status = tc.inputState
			metadata := json.RawMessage(`{"subagent_ids":["b"],"kind":"subagent_wake"}`)
			err = port.RewriteSubagentWakeInput(ctx, "wake", "remaining result", metadata)
			if (err != nil) != tc.wantError {
				t.Fatalf("rewrite error=%v wantError=%v", err, tc.wantError)
			}
			after, err := db.GetSessionInputQueueEntry(ctx, parent, before.ID)
			if err != nil {
				t.Fatal(err)
			}
			if !tc.wantError {
				before.Text = "remaining result"
				before.SyntheticPrompt.Metadata = metadata
				before.UpdatedAt = after.UpdatedAt
			}
			if !reflect.DeepEqual(after, before) {
				t.Fatalf("rewritten input=%#v want=%#v", after, before)
			}
			if !tc.wantError {
				if err := port.RewriteSubagentWakeInput(ctx, "wake", "invalid", json.RawMessage(`{`)); err == nil {
					t.Fatal("accepted invalid metadata")
				}
				preserved, err := db.GetSessionInputQueueEntry(ctx, parent, before.ID)
				if err != nil || !reflect.DeepEqual(preserved, after) {
					t.Fatalf("invalid rewrite mutated input=%#v %v", preserved, err)
				}
				if err := port.RewriteSubagentWakeInput(
					ctx,
					"missing",
					"missing",
					metadata,
				); !errors.Is(
					err,
					store.ErrSubagentWakeNotFound,
				) {
					t.Fatalf("missing wake=%v", err)
				}
			}
		})
	}
}

// Invariant: wake failure attempts survive successor batches and abandon only claimed results at three failures.
// Owner: globaldb transactions; canonical subagent persistence suite.
func TestGlobalDBSubagentWakeFailures(t *testing.T) {
	t.Run("Should carry attempts across successors and dispose after three failures", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, now := subagentFixture(t)
		s := db.SessionRepo
		row := reserveSubagent(t, s, workspace, parent, "retry", now)
		finalizeSubagent(t, s, row.ID, now)
		for attempt := 1; attempt <= 3; attempt++ {
			id := fmt.Sprintf("wake-%d", attempt)
			wake, err := s.OpenOrJoinWake(t.Context(), parent, []string{row.ID}, id)
			if err != nil || wake.Attempts != attempt-1 {
				t.Fatal(wake, err)
			}
			if err := s.MarkWakeDispatched(t.Context(), id); err != nil {
				t.Fatal(err)
			}
			wake, rows, err := s.FailWake(t.Context(), id)
			want := store.SubagentDeliveryPending
			if attempt == 3 {
				want = store.SubagentDeliveryDisposed
			}
			if err != nil || wake.Attempts != attempt || len(rows) != 1 || rows[0].Delivery != want {
				t.Fatal(wake, rows, err)
			}
			// Reopen real SQLite between attempts: retry history must survive daemon replacement.
			path := db.Path()
			if err := db.Close(t.Context()); err != nil {
				t.Fatal(err)
			}
			db = openGlobalDBForTest(t, path)
			s = db.SessionRepo
			repeated, again, err := s.FailWake(t.Context(), id)
			if err != nil || repeated.Attempts != attempt || len(again) != 0 {
				t.Fatal(repeated, again, err)
			}
		}
		pending, err := s.ListPending(t.Context(), "")
		if err != nil || len(pending) != 0 {
			t.Fatal(pending, err)
		}
	})
	t.Run("Should retain failed attempt history through cancellation", func(t *testing.T) {
		t.Parallel()
		db, ws, parent, now := subagentFixture(t)
		s := db.SessionRepo
		row := reserveSubagent(t, s, ws, parent, "retry", now)
		finalizeSubagent(t, s, row.ID, now)
		if _, err := s.OpenOrJoinWake(t.Context(), parent, []string{row.ID}, "failed"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.FailWake(t.Context(), "failed"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.OpenOrJoinWake(t.Context(), parent, []string{row.ID}, "cancel"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.SettleWake(t.Context(), "cancel", true); err != nil {
			t.Fatal(err)
		}
		wake, err := s.OpenOrJoinWake(t.Context(), parent, []string{row.ID}, "successor")
		if err != nil || wake.Attempts != 1 {
			t.Fatal(wake, err)
		}
	})
}

// Invariant: native recovery selects only unfinished provider-owned work without crossing delivery ownership.
// Owner: globaldb read and transition boundary.
func TestGlobalDBSubagentNativeRecovery(t *testing.T) {
	t.Run("Should resume only native terminal work with newer activity", func(t *testing.T) {
		t.Parallel()
		db, ws, parent, now := subagentFixture(t)
		s := db.SessionRepo
		row := store.SessionSubagent{
			ID:                 "resumed-native",
			WorkspaceID:        ws,
			ParentSessionID:    parent,
			ParentTurnID:       "first",
			Origin:             store.SubagentOriginProviderNative,
			ProviderToolCallID: "call",
			IdempotencyKey:     "call",
			RequestFingerprint: "call",
			Title:              "Native",
			Depth:              1,
			WakePolicy:         store.SubagentWakePolicySettledOnly,
			Status:             store.SubagentStatusRunning,
			CreatedAt:          now,
			UpdatedAt:          now,
		}
		if _, _, err := s.ReserveSubagent(t.Context(), &row); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.UpdateSubagentUsage(
			t.Context(), row.ID, "0001", store.SubagentUsage{TotalTokens: 1200, ToolUses: 5}, now,
		); err != nil {
			t.Fatal(err)
		}
		end := now.Add(time.Second)
		if _, _, err := s.FinalizeSubagent(
			t.Context(),
			store.SubagentFinalize{ID: row.ID, Status: "completed", Result: new("first"), SettledAt: end},
		); err != nil {
			t.Fatal(err)
		}
		if _, changed, err := s.ResumeNativeSubagent(
			t.Context(),
			row.ID,
			"second",
			"0002",
			3,
			now,
		); err != nil ||
			changed {
			t.Fatal(changed, err)
		}
		got, changed, err := s.ResumeNativeSubagent(t.Context(), row.ID, "second", "0002", 7, end.Add(time.Second))
		if err != nil || !changed || got.Status != "running" || got.Result != nil || got.SettledAt != nil ||
			got.ParentTurnID != "second" || got.Usage != nil || got.NativeResumeSeq != 7 {
			t.Fatal(got, changed, err)
		}
		if _, changed, err := s.ResumeNativeSubagent(
			t.Context(),
			row.ID,
			"second",
			"0002",
			8,
			end.Add(2*time.Second),
		); err != nil ||
			changed {
			t.Fatal(changed, err)
		}
		delegated := reserveSubagent(t, s, ws, parent, "delegated-resume", now)
		finalizeSubagent(t, s, delegated.ID, end)
		if _, changed, err := s.ResumeNativeSubagent(
			t.Context(),
			delegated.ID,
			"second",
			"0002",
			9,
			end.Add(time.Second),
		); err != nil ||
			changed {
			t.Fatal(changed, err)
		}
		reported := store.SubagentUsage{TotalTokens: 300, ToolUses: 2}
		got, changed, err = s.UpdateSubagentUsage(t.Context(), row.ID, "0002", reported, end.Add(2*time.Second))
		if err != nil || !changed || got.Usage == nil || *got.Usage != reported {
			t.Fatal(got, changed, err)
		}
		for _, late := range []struct {
			runID string
			usage store.SubagentUsage
		}{
			{"0001", store.SubagentUsage{TotalTokens: 2000, ToolUses: 8}},
			{"", store.SubagentUsage{TotalTokens: 2000, ToolUses: 8}},
			{"0002", reported},
		} {
			got, changed, err = s.UpdateSubagentUsage(
				t.Context(),
				row.ID,
				late.runID,
				late.usage,
				end.Add(3*time.Second),
			)
			if err != nil || changed || got.Usage == nil || *got.Usage != reported {
				t.Fatal(got, changed, err)
			}
		}
		if err := s.UpdateProgress(t.Context(), row.ID, "progress", end.Add(4*time.Second)); err != nil {
			t.Fatal(err)
		}
		listed, err := s.ListUnfinalizedNative(t.Context())
		if err != nil || len(listed) != 1 || listed[0].NativeResumeSeq != 7 {
			t.Fatalf("resume lost after no-op, usage or progress: %#v, error = %v", listed, err)
		}
		encoded, err := json.Marshal(listed[0])
		if err != nil || strings.Contains(string(encoded), "NativeResumeSeq") ||
			strings.Contains(string(encoded), "native_resume_seq") {
			t.Fatalf("internal resume sequence escaped through JSON: %s, error = %v", encoded, err)
		}
		if _, _, err := s.FinalizeSubagent(t.Context(), store.SubagentFinalize{
			ID:        row.ID,
			Status:    store.SubagentStatusCompleted,
			Result:    new("current"),
			SettledAt: end.Add(5 * time.Second),
		}); err != nil {
			t.Fatal(err)
		}
		for _, seq := range []int64{0, 6, 7} {
			unchanged, changed, err := s.ResumeNativeSubagent(
				t.Context(),
				row.ID,
				"second",
				"",
				seq,
				end.Add(6*time.Second),
			)
			if err != nil || changed || unchanged.NativeResumeSeq != 7 || unchanged.Result == nil ||
				*unchanged.Result != "current" {
				t.Fatalf(
					"stale or absent sequence %d changed the run: %#v, changed = %v, error = %v",
					seq,
					unchanged,
					changed,
					err,
				)
			}
		}
		next, changed, err := s.ResumeNativeSubagent(t.Context(), row.ID, "second", "", 12, end.Add(6*time.Second))
		if err != nil || !changed || next.NativeResumeSeq != 12 || next.Result != nil {
			t.Fatalf("same-turn resume without run ID = %#v, changed = %v, error = %v", next, changed, err)
		}
	})

	t.Run("Should return only unfinalized native rows and preserve no delivery on dispose", func(t *testing.T) {
		t.Parallel()
		db, ws, parent, now := subagentFixture(t)
		s := db.SessionRepo
		reserveSubagent(t, s, ws, parent, "delegated", now)
		for _, id := range []string{"native-live", "native-done"} {
			row := store.SessionSubagent{
				ID:                 id,
				WorkspaceID:        ws,
				ParentSessionID:    parent,
				ParentTurnID:       "turn",
				Origin:             store.SubagentOriginProviderNative,
				ProviderToolCallID: id,
				IdempotencyKey:     id,
				RequestFingerprint: id,
				Title:              id,
				Depth:              1,
				Status:             store.SubagentStatusRunning,
				WakePolicy:         store.SubagentWakePolicySettledOnly,
				CreatedAt:          now,
				UpdatedAt:          now,
			}
			if _, _, err := s.ReserveSubagent(t.Context(), &row); err != nil {
				t.Fatal(err)
			}
		}
		finalizeSubagent(t, s, "native-done", now)
		rows, err := s.ListUnfinalizedNative(t.Context())
		if err != nil || len(rows) != 1 || rows[0].ID != "native-live" {
			t.Fatal(rows, err)
		}
		if _, err := s.Dispose(t.Context(), store.SubagentDisposeFilter{ParentSessionID: parent}); err != nil {
			t.Fatal(err)
		}
		row, err := s.GetSubagent(t.Context(), ws, "native-live")
		if err != nil || row.Delivery != store.SubagentDeliveryNone {
			t.Fatal(row, err)
		}
	})
	// Invariant: result enrichment fills only a matching terminal native row's NULL result, never its outcome.
	t.Run("Should enrich only a matching terminal native row with a missing result", func(t *testing.T) {
		t.Parallel()
		db, ws, parent, now := subagentFixture(t)
		s := db.SessionRepo
		ctx := t.Context()
		reserveSubagent(t, s, ws, parent, "delegated", now)
		finalizeSubagent(t, s, "delegated", now)
		for _, id := range []string{"native-null", "native-old"} {
			if _, _, err := s.ReserveSubagent(ctx, &store.SessionSubagent{
				ID: id, WorkspaceID: ws, ParentSessionID: parent, ParentTurnID: "turn",
				Origin: store.SubagentOriginProviderNative, ProviderToolCallID: id, IdempotencyKey: id,
				RequestFingerprint: id, Title: id, Depth: 1, Status: store.SubagentStatusRunning,
				WakePolicy: store.SubagentWakePolicySettledOnly, CreatedAt: now, UpdatedAt: now,
			}); err != nil {
				t.Fatal(err)
			}
		}
		settledAt := map[string]time.Time{"native-null": now, "native-old": now.Add(-48 * time.Hour)}
		for id, at := range settledAt {
			if _, changed, err := s.FinalizeSubagent(ctx, store.SubagentFinalize{
				ID: id, Status: store.SubagentStatusCompleted, SettledAt: at,
			}); err != nil || !changed {
				t.Fatal(id, changed, err)
			}
		}
		missing, err := s.ListNativeReplayCandidates(ctx, now.Add(-time.Hour), store.NativeReplayCursor{}, 10)
		if err != nil || len(missing) != 1 || missing[0].ID != "native-null" {
			t.Fatal(missing, err)
		}
		if _, err := s.ListNativeReplayCandidates(ctx, now, store.NativeReplayCursor{}, 0); err == nil {
			t.Fatal("unbounded native replay list was accepted")
		}
		want := store.NativeSubagentResultEnrichment{
			ID: "native-null", WorkspaceID: ws, ParentSessionID: parent, ParentTurnID: "turn",
			ProviderToolCallID: "native-null", Status: store.SubagentStatusCompleted, Result: "summary",
			At: now.Add(time.Minute),
		}
		for name, mismatch := range map[string]store.NativeSubagentResultEnrichment{
			"workspace": {WorkspaceID: "other"}, "turn": {ParentTurnID: "other"},
			"call": {ProviderToolCallID: "other"}, "status": {Status: store.SubagentStatusFailed},
		} {
			in := want
			in.WorkspaceID = cmp.Or(mismatch.WorkspaceID, in.WorkspaceID)
			in.ParentTurnID = cmp.Or(mismatch.ParentTurnID, in.ParentTurnID)
			in.ProviderToolCallID = cmp.Or(mismatch.ProviderToolCallID, in.ProviderToolCallID)
			in.Status = cmp.Or(mismatch.Status, in.Status)
			if row, changed, err := s.EnrichNativeSubagentResult(ctx, in); err != nil || changed || row.Result != nil {
				t.Fatal(name, row, changed, err)
			}
		}
		delegated := want
		delegated.ID, delegated.ProviderToolCallID, delegated.ParentTurnID = "delegated", "", "turn"
		if _, changed, err := s.EnrichNativeSubagentResult(ctx, delegated); err != nil || changed {
			t.Fatal("delegated row enriched", changed, err)
		}
		row, changed, err := s.EnrichNativeSubagentResult(ctx, want)
		if err != nil || !changed || row.Result == nil || *row.Result != "summary" ||
			row.Status != store.SubagentStatusCompleted || !row.SettledAt.Equal(now) ||
			row.Delivery != store.SubagentDeliveryNone || !row.UpdatedAt.Equal(want.At) {
			t.Fatal(row, changed, err)
		}
		want.Result = "replacement"
		if again, changed, err := s.EnrichNativeSubagentResult(ctx, want); err != nil || changed ||
			*again.Result != "summary" {
			t.Fatal("populated result replaced", again, changed, err)
		}
		if missing, err := s.ListNativeReplayCandidates(
			ctx,
			now.Add(-time.Hour),
			store.NativeReplayCursor{},
			10,
		); err != nil ||
			len(missing) != 1 || missing[0].Result == nil || *missing[0].Result != "summary" {
			t.Fatal(missing, err)
		}
	})
	// Invariant: replay candidates page newest first by a stable (settled_at, id) cursor, so rows
	// beyond one page, including settlement ties, are each returned exactly once.
	t.Run("Should page native replay candidates by a stable cursor", func(t *testing.T) {
		t.Parallel()
		db, ws, parent, now := subagentFixture(t)
		s := db.SessionRepo
		ctx := t.Context()
		var want []string
		for i := range 5 {
			id := fmt.Sprintf("native-%d", i)
			if _, _, err := s.ReserveSubagent(ctx, &store.SessionSubagent{
				ID: id, WorkspaceID: ws, ParentSessionID: parent, ParentTurnID: "turn",
				Origin: store.SubagentOriginProviderNative, ProviderToolCallID: id, IdempotencyKey: id,
				RequestFingerprint: id, Title: id, Depth: 1, Status: store.SubagentStatusRunning,
				WakePolicy: store.SubagentWakePolicySettledOnly, CreatedAt: now, UpdatedAt: now,
			}); err != nil {
				t.Fatal(err)
			}
			// Rows 0 and 1 share a settlement time; the id breaks the tie.
			at := now.Add(time.Duration(max(i, 1)) * time.Second)
			status := store.SubagentStatusCompleted
			if i == 1 {
				status = store.SubagentStatusInterrupted
			}
			if _, changed, err := s.FinalizeSubagent(ctx, store.SubagentFinalize{
				ID: id, Status: status, SettledAt: at,
			}); err != nil || !changed {
				t.Fatal(id, changed, err)
			}
			want = append([]string{id}, want...)
		}
		var got []string
		var after store.NativeReplayCursor
		for pages := 0; ; pages++ {
			page, err := s.ListNativeReplayCandidates(ctx, now.Add(-time.Hour), after, 2)
			if err != nil || pages > 3 {
				t.Fatal(page, err, pages)
			}
			for index := range page {
				row := &page[index]
				got = append(got, row.ID)
			}
			if len(page) < 2 {
				break
			}
			last := page[len(page)-1]
			after = store.NativeReplayCursor{SettledAt: *last.SettledAt, ID: last.ID}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("paged candidates = %v, want %v", got, want)
		}
	})
}

// Invariant: isolation anchors and nullable settlement facts survive SQLite round trips.
// Owner: global session repository; canonical subagent persistence suite (Migration B, UT-035).
func TestSubagentWorktreePersistence(t *testing.T) {
	t.Parallel()
	// Invariant: recording an observation cannot settle or contaminate a replacement delegation.
	for _, tc := range []struct {
		name        string
		replace     bool
		terminal    bool
		sameCreated bool
	}{
		{name: "Should record facts without changing the observed terminal state"},
		{name: "Should reject stale facts after a live replacement reuses the ID", replace: true},
		{name: "Should reject stale facts after a terminal replacement reuses the ID", replace: true, terminal: true},
		{
			name:    "Should reject stale facts when a replacement shares the creation timestamp",
			replace: true, terminal: true, sameCreated: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db, ws, parent, now := subagentFixture(t)
			row, created, err := db.ReserveSubagent(t.Context(), &store.SessionSubagent{
				ID: "observed", WorkspaceID: ws, ParentSessionID: parent, ParentTurnID: "turn",
				Origin: store.SubagentOriginDelegated, IdempotencyKey: "same-key", RequestFingerprint: "fp",
				Title: "Original", Depth: 1, Isolation: "worktree", WakePolicy: store.SubagentWakePolicyAlways,
				Status: store.SubagentStatusInterrupted, WorkState: store.SubagentWorkStateResultAvailable,
				Result: new("original result"), Error: new("original error"), SettledAt: new(now), CreatedAt: now,
			})
			if err != nil || !created {
				t.Fatal(row, created, err)
			}
			row.Worktree = &store.SubagentWorktreeState{ID: "original-checkout"}
			if err := db.AssociateSubagentWorktree(t.Context(), &row); err != nil {
				t.Fatal(err)
			}
			observed := row
			wt := row.WorktreeState()
			wt.Facts = store.SubagentWorktreeFacts{PRStatus: "none", HeadSHA: "old-head", ObservedAt: now}
			observed.Worktree = &wt
			if tc.replace {
				if err := db.DeleteSubagent(t.Context(), ws, row.ID); err != nil {
					t.Fatal(err)
				}
				row.Title = "Replacement"
				row.Result, row.Error, row.SettledAt = nil, nil, nil
				row.Status, row.WorkState = store.SubagentStatusRunning, store.SubagentWorkStateWorking
				if !tc.sameCreated {
					row.CreatedAt = now.Add(time.Second)
				}
				if tc.terminal {
					row.Status = store.SubagentStatusCompleted
					row.Result, row.SettledAt = new("replacement result"), new(now.Add(2*time.Second))
				}
				row, created, err = db.ReserveSubagent(t.Context(), &row)
				if err != nil || !created {
					t.Fatal(row, created, err)
				}
				row.Worktree = &store.SubagentWorktreeState{ID: "original-checkout"}
				if tc.sameCreated {
					row.Worktree.ID = "replacement-checkout"
				}
				if err := db.AssociateSubagentWorktree(t.Context(), &row); err != nil {
					t.Fatal(err)
				}
			}
			want, err := db.GetSubagent(t.Context(), ws, row.ID)
			if err != nil {
				t.Fatal(err)
			}
			_, recordErr := db.RecordSubagentWorktreeFacts(t.Context(), &observed)
			if tc.replace {
				if !errors.Is(recordErr, store.ErrSubagentNotFound) {
					t.Fatalf("stale observation = %v, want ErrSubagentNotFound", recordErr)
				}
			} else {
				if recordErr != nil {
					t.Fatal(recordErr)
				}
				want.Worktree.Facts = observed.WorktreeState().Facts
			}
			got, err := db.GetSubagent(t.Context(), ws, row.ID)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("recording facts changed unrelated state: got=%+v want=%+v err=%v", got, want, err)
			}
		})
	}
	t.Run("Should persist cleanup independently of terminal status and finalize facts atomically", func(t *testing.T) {
		t.Parallel()
		db, ws, parent, now := subagentFixture(t)
		row, _, err := db.ReserveSubagent(
			t.Context(),
			&store.SessionSubagent{
				ID:                 "sub-wt",
				WorkspaceID:        ws,
				ParentSessionID:    parent,
				ParentTurnID:       "turn",
				Origin:             store.SubagentOriginDelegated,
				IdempotencyKey:     "isolation",
				RequestFingerprint: "fp",
				Title:              "Isolated",
				Depth:              1,
				WakePolicy:         store.SubagentWakePolicyAlways,
				Isolation:          "worktree",
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		row.Worktree = &store.SubagentWorktreeState{ID: "wt-test"}
		row.Worktree.Name = "test"
		row.Worktree.Branch = "run/test"
		row.Worktree.BaseRef = "main"
		row.Worktree.BaseSHA = "base"
		row.Worktree.Path = "/checkout"
		if err := db.AssociateSubagentWorktree(t.Context(), &row); err != nil {
			t.Fatal(err)
		}
		if err := db.SetSubagentWorktreeCleanup(t.Context(), row.ID, "pending"); err != nil {
			t.Fatal(err)
		}
		facts := store.SubagentWorktreeFacts{
			HeadSHA:      "head",
			CommitsAhead: new(1),
			DirtyFiles:   new(0),
			ObservedAt:   now,
			PRStatus:     "unknown",
		}
		got, changed, err := db.FinalizeSubagent(
			t.Context(),
			store.SubagentFinalize{ID: row.ID, Status: "failed", SettledAt: now, WorktreeFacts: &facts},
		)
		if err != nil || !changed || got.WorktreeState().ID != row.WorktreeState().ID ||
			got.WorktreeState().Facts.DirtyFiles == nil ||
			*got.WorktreeState().Facts.DirtyFiles != 0 ||
			got.WorktreeState().Facts.PRStatus != "unknown" ||
			got.WorktreeState().Facts.PRNumber != nil {
			t.Fatal(got, changed, err)
		}
		pending, err := db.ListSubagentWorktreeCleanupPending(t.Context())
		if err != nil || len(pending) != 1 || pending[0].Status != "failed" {
			t.Fatal(pending, err)
		}
		if err := db.SetSubagentWorktreeCleanup(t.Context(), row.ID, "done"); err != nil {
			t.Fatal(err)
		}
		pending, err = db.ListSubagentWorktreeCleanupPending(t.Context())
		if err != nil || len(pending) != 0 {
			t.Fatal(pending, err)
		}
	})
}

func TestSubagentFailureAttention(t *testing.T) {
	t.Parallel()
	t.Run("Should keep a seen delegation quiet through idle release and raise the next failure", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		ctx := t.Context()
		const child, delegation = "child", "delegation"
		registerSubagentSession(t, db, workspace, child, parent, store.SubagentSpawnRole, at)
		updateChild := func(state, failure string) {
			t.Helper()
			if _, err := db.DB().
				ExecContext(ctx, "UPDATE sessions SET state=?, failure_kind=? WHERE id=?", state, failure, child); err != nil {
				t.Fatal(err)
			}
		}
		updateChild("active", "")
		if _, err := db.DB().
			ExecContext(ctx, "UPDATE sessions SET runtime_status=? WHERE id=?", store.SessionRuntimeReady, child); err != nil {
			t.Fatal(err)
		}
		reserveSubagent(t, db, workspace, parent, delegation, at)
		if _, err := db.LinkChild(ctx, delegation, child, at); err != nil {
			t.Fatal(err)
		}
		read := func() store.SessionAttention {
			t.Helper()
			value, err := db.GetSessionAttention(ctx, child)
			if err != nil {
				t.Fatal(err)
			}
			return value
		}
		assertAlert := func(want bool) {
			t.Helper()
			rows, err := db.VisibleSubagentSummaries(ctx, []string{parent})
			summary := rows[parent]
			if err != nil || summary.Failed != 1 || summary.Total != 1 || (summary.MostUrgent == "failed") != want ||
				(summary.Unseen == 1) != want {
				t.Fatalf("summary = %+v, %v; want failed result with alert %t", summary, err, want)
			}
			row, err := db.GetSubagent(ctx, workspace, delegation)
			if err != nil || row.Status != store.SubagentStatusFailed || row.DelegationFailureSeen == want ||
				row.Result == nil || *row.Result != "partial answer" || row.Error == nil || *row.Error != "provider failed" {
				t.Fatalf("delegation = %+v, %v; want original failed result with alert %t", row, err, want)
			}
		}
		dismiss := func() {
			t.Helper()
			commit, err := db.DismissSessionAttention(ctx, child, read().Fence(), at)
			if err != nil || commit.Outcome != "dismissed" || commit.After.DelegationFailureUnseen {
				t.Fatalf("dismissal = %+v, %v", commit, err)
			}
			assertAlert(false)
		}
		beforeFailure := read()
		if _, changed, err := db.FinalizeSubagent(ctx, store.SubagentFinalize{
			ID: delegation, Status: store.SubagentStatusFailed, ChildActivity: store.SubagentChildActivityIdle,
			Result: new("partial answer"), Error: new("provider failed"), SettledAt: at,
		}); err != nil || !changed {
			t.Fatalf("finalize = %t, %v", changed, err)
		}
		if _, err := db.DismissSessionAttention(
			ctx,
			child,
			beforeFailure.Fence(),
			at,
		); !errors.Is(
			err,
			store.ErrSessionAttentionChanged,
		) {
			t.Fatalf("stale mark = %v, want attention changed", err)
		}
		assertAlert(true)
		dismiss()
		if _, err := db.DB().
			ExecContext(ctx, "UPDATE sessions SET runtime_status=? WHERE id=?", store.SessionRuntimeUnbound, child); err != nil {
			t.Fatal(err)
		}
		assertAlert(false)
		updateChild("stopped", "")
		if _, _, err := db.UpdateSubagentChildActivity(
			ctx,
			delegation,
			store.SubagentChildActivityStopped,
			at,
		); err != nil {
			t.Fatal(err)
		}
		assertAlert(false)

		beforeCrash := read()
		updateChild("stopped", string(store.FailureProcess))
		assertAlert(true)
		if got := read(); got.AttentionRevision <= beforeCrash.AttentionRevision || !got.DelegationFailureUnseen {
			t.Fatalf("new crash attention = %+v, before %+v", got, beforeCrash)
		}
		dismiss()
		updateChild("active", "")
		assertAlert(false)
		beforeTurn := read()
		commit, err := db.RaiseDelegationFailure(ctx, child)
		if err != nil || commit.After.AttentionRevision <= beforeTurn.AttentionRevision {
			t.Fatalf("new failed turn attention = %+v, %v", commit, err)
		}
		assertAlert(true)
	})

	t.Run("Should preserve failure history without urgency after acknowledgement", func(t *testing.T) {
		t.Parallel()
		db, workspace, parent, at := subagentFixture(t)
		ctx := t.Context()
		registerSubagentSession(t, db, workspace, "failed-child", parent, store.SubagentSpawnRole, at)
		reserveSubagent(t, db, workspace, parent, "failed", at)
		if _, err := db.LinkChild(ctx, "failed", "failed-child", at); err != nil {
			t.Fatal(err)
		}
		if _, _, err := db.FinalizeSubagent(
			ctx,
			store.SubagentFinalize{
				ID:            "failed",
				Status:        store.SubagentStatusFailed,
				Error:         new("failure"),
				ChildActivity: store.SubagentChildActivityStopped,
				SettledAt:     at,
			},
		); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().
			ExecContext(ctx, "UPDATE sessions SET failure_kind='process_exit' WHERE id='failed-child'"); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"failed", ""} {
			rows, err := db.VisibleSubagentSummaries(ctx, []string{parent})
			if err != nil || rows[parent].Failed != 1 || rows[parent].MostUrgent != want {
				t.Fatalf("summary %+v, %v", rows, err)
			}
			if want != "" {
				a, err := db.GetSessionAttention(ctx, "failed-child")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := db.DismissSessionAttention(ctx, "failed-child", a.Fence(), at); err != nil {
					t.Fatal(err)
				}
			}
		}
		// A provider-native failure stays urgent, but it has no session that a mark can clear.
		native := store.SessionSubagent{
			ID: "native", WorkspaceID: workspace, ParentSessionID: parent, ParentTurnID: "turn",
			Origin: store.SubagentOriginProviderNative, ProviderToolCallID: "tool", IdempotencyKey: "tool",
			RequestFingerprint: "native:tool", Title: "Task", Depth: 1, WakePolicy: store.SubagentWakePolicySettledOnly,
		}
		if _, _, err := db.ReserveSubagent(ctx, &native); err != nil {
			t.Fatal(err)
		}
		if _, _, err := db.FinalizeSubagent(ctx, store.SubagentFinalize{
			ID: native.ID, Status: store.SubagentStatusFailed, Error: new("failure"), SettledAt: at,
		}); err != nil {
			t.Fatal(err)
		}
		rows, err := db.VisibleSubagentSummaries(ctx, []string{parent})
		if got := rows[parent]; err != nil || got.Failed != 2 || got.MostUrgent != "failed" || got.Unseen != 0 {
			t.Fatalf("native failure summary = %+v, %v; want urgent with nothing to mark", got, err)
		}
	})
}

func TestRemoteSubagentOwnership(t *testing.T) {
	t.Parallel()
	t.Run("Should fence concurrent writes and keep settled facts during return retries (UT-054)", func(t *testing.T) {
		t.Parallel()
		db, ws, parent, now := subagentFixture(t)
		ctx := t.Context()
		at := store.FormatTimestamp(now)
		row := store.SessionSubagent{ID: "remote", WorkspaceID: ws, ParentSessionID: parent, ParentTurnID: "turn",
			Depth: 1, Origin: store.SubagentOriginDelegated, WakePolicy: store.SubagentWakePolicySettledOnly,
			RequestFingerprint: "original", IdempotencyKey: "same", PendingTask: new("task")}
		old := store.SourceDelegation{DelegationID: "first", Attached: 1, ComputerID: "target", SubagentID: row.ID,
			Phase: "admitting", CreatedAt: at, UpdatedAt: at, LastContactAt: at, RequestJSON: "original"}
		if _, _, err := db.ReserveRemoteSubagent(ctx, &row, &old); err != nil {
			t.Fatal(err)
		}
		next := old
		next.RequestJSON = "different"
		if err := db.SaveSourceDelegation(ctx, &old, &next, nil); !errors.Is(err, store.ErrDelegationConflict) {
			t.Fatal(err)
		}
		next = old
		if err := db.SaveSourceDelegation(ctx, &old, &next, func(r *store.SessionSubagent) error {
			r.Status = store.SubagentStatusCompleted
			r.SettledAt = &now
			r.Result = new("final")
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		stale := old
		if err := db.SaveSourceDelegation(ctx, &old, &stale, nil); !errors.Is(err, store.ErrDelegationConflict) {
			t.Fatal(err)
		}
		retry := next
		if err := db.SaveSourceDelegation(ctx, &next, &retry, func(r *store.SessionSubagent) error {
			r.Status = store.SubagentStatusRunning
			r.Result = nil
			r.RemoteJSON = "{}"
			r.FileReturnJSON = "[]"
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		got, err := db.GetSubagent(ctx, ws, row.ID)
		if err != nil || got.Status != store.SubagentStatusCompleted || got.Result == nil || *got.Result != "final" ||
			got.PendingTask != nil || got.RemoteJSON != "{}" || got.FileReturnJSON != "[]" {
			t.Fatalf("retry: %+v %v", got, err)
		}
		detached := retry
		detached.Attached = 0
		if err := db.SaveSourceDelegation(ctx, &retry, &detached, nil); err != nil {
			t.Fatal(err)
		}
		sent := detached
		sent.StartSentAt = at
		if err := db.SaveSourceDelegation(ctx, &detached, &sent, nil); !errors.Is(err, store.ErrDelegationConflict) {
			t.Fatal(err)
		}
	})
	t.Run("Should keep accepted target facts immutable (UT-054)", func(t *testing.T) {
		t.Parallel()
		db, _, _, now := subagentFixture(t)
		at := store.FormatTimestamp(now)
		old := store.TargetDelegation{
			SourceComputerID: "source",
			DelegationID:     "id",
			Phase:            "settled",
			RequestJSON:      "request",
			PreparedJSON:     "prepared",
			ResultJSON:       "result",
			CreatedAt:        at,
			UpdatedAt:        at,
			LastSeenAt:       at,
		}
		ctx := t.Context()
		if err := db.InsertTargetDelegation(ctx, &old); err != nil {
			t.Fatal(err)
		}
		for _, change := range []func(*store.TargetDelegation){
			func(r *store.TargetDelegation) { r.RequestJSON = "new" },
			func(r *store.TargetDelegation) { r.PreparedJSON = "new" },
			func(r *store.TargetDelegation) { r.ResultJSON = "new" },
		} {
			next := old
			change(&next)
			if err := db.SaveTargetDelegation(ctx, &old, &next); !errors.Is(err, store.ErrDelegationConflict) {
				t.Fatal(err)
			}
		}
		next := old
		if err := db.SaveTargetDelegation(ctx, &old, &next); err != nil {
			t.Fatal(err)
		}
		stale := old
		if err := db.SaveTargetDelegation(ctx, &old, &stale); !errors.Is(err, store.ErrDelegationConflict) {
			t.Fatal(err)
		}
	})
	t.Run(
		"Should reject a late write after deletion and a new admission with the same key (UT-054)",
		func(t *testing.T) {
			t.Parallel()
			db, ws, parent, now := subagentFixture(t)
			ctx := t.Context()
			row := store.SessionSubagent{
				ID:                 "remote",
				WorkspaceID:        ws,
				ParentSessionID:    parent,
				ParentTurnID:       "turn",
				Depth:              1,
				Origin:             store.SubagentOriginDelegated,
				WakePolicy:         store.SubagentWakePolicySettledOnly,
				RequestFingerprint: "original",
				IdempotencyKey:     "same",
			}
			at := store.FormatTimestamp(now)
			first := store.SourceDelegation{
				DelegationID:  "first",
				Attached:      1,
				ComputerID:    "target",
				SubagentID:    row.ID,
				Phase:         "admitting",
				CreatedAt:     at,
				UpdatedAt:     at,
				LastContactAt: at,
			}
			if _, created, err := db.ReserveRemoteSubagent(ctx, &row, &first); err != nil || !created {
				t.Fatalf("reserve: %v %v", created, err)
			}
			second := first
			second.DelegationID = "second"
			if _, created, err := db.ReserveRemoteSubagent(ctx, &row, &second); err != nil || created {
				t.Fatalf("replay: %v %v", created, err)
			}
			if err := db.DeleteSubagent(ctx, ws, row.ID); err != nil {
				t.Fatal(err)
			}
			old, err := db.SourceDelegation(ctx, first.DelegationID)
			if err != nil || old.Attached != 0 || old.CancelRequestedAt == "" {
				t.Fatalf("pending stop: %+v %v", old, err)
			}
			if _, created, err := db.ReserveRemoteSubagent(ctx, &row, &second); err != nil || !created {
				t.Fatalf("new admission: %v %v", created, err)
			}
			if err := db.SaveSourceDelegation(ctx, &first, &first, func(*store.SessionSubagent) error {
				t.Fatal("late reply reached new admission")
				return nil
			}); !errors.Is(err, store.ErrDelegationConflict) {
				t.Fatalf("late reply: %v", err)
			}
			owner, err := db.AttachedDelegation(ctx, row.ID)
			if err != nil || owner.DelegationID != second.DelegationID {
				t.Fatalf("owner: %+v %v", owner, err)
			}
		},
	)
}
