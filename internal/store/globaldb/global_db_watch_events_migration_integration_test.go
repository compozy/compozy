//go:build integration

package globaldb

import (
	"path/filepath"
	"testing"
	"time"

	hookspkg "github.com/compozy/compozy/internal/hooks"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	watchpkg "github.com/compozy/compozy/internal/loop/watch"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
)

func TestGlobalDBWatchEventsCursorMigration(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve durable loop cursor semantics across migration and reopen", func(t *testing.T) {
		t.Parallel()

		// Invariant: migration 00061 preserves loop event order/public per-run seq,
		// gives the watch stream a never-reused position, and rearms legacy parked
		// cursors at the migration fence without removing them from the durable index.
		// Owning layer: GlobalDB migration stream. Canonical suite: this test.
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		prefixDB, err := openGlobalMigrationPrefixDatabase(
			t,
			path,
			globalMigrationPrefixBefore(t, "00061_schema.sql"),
		)
		if err != nil {
			t.Fatalf("open v59 GlobalDB error = %v", err)
		}
		ctx := globalMigrationTestContext(t)
		prefixClosed := false
		t.Cleanup(func() {
			if prefixClosed {
				return
			}
			if closeErr := prefixDB.Close(); closeErr != nil {
				t.Errorf("close v59 GlobalDB cleanup error = %v", closeErr)
			}
		})
		now := time.Date(2026, 8, 12, 12, 0, 0, 0, time.UTC)
		workspaceID := registerPrefixWorkspace(t, prefixDB, "watch-cursor-migration", t.TempDir())
		definition := compileLoopTerminalWatchEventsDefinitionForTest(t)
		watcher := testLoopRun("watch-cursor-legacy-watcher", now, looppkg.StatusRunning)
		watcher.WorkspaceID = looppkg.WorkspaceID(workspaceID)
		pinLoopRunDefinitionForTest(t, &watcher, definition)
		insertPrefixRow(t, prefixDB, "loop_definition_snapshots", map[string]any{
			"workspace_id":      string(watcher.WorkspaceID),
			"definition_digest": watcher.DefinitionDigest,
			"definition_version": int64(
				watcher.DefinitionVersion,
			),
			"definition_json": string(watcher.DefinitionSnapshot),
			"byte_size":       int64(len(watcher.DefinitionSnapshot)),
			"created_at":      store.FormatTimestamp(now),
			"last_used_at":    store.FormatTimestamp(now),
		})
		target := testLoopRun("watch-cursor-target", now.Add(time.Minute), looppkg.StatusRunning)
		target.WorkspaceID = looppkg.WorkspaceID(workspaceID)
		for _, run := range []looppkg.Run{watcher, target} {
			if _, err := prefixDB.ExecContext(
				ctx,
				`INSERT INTO loop_runs (
					id, workspace_id, loop_name, status, last_progress_at, inputs_json,
					created_at, started_at, definition_version, definition_digest
				) VALUES (?, ?, ?, ?, ?, '{}', ?, ?, ?, ?)`,
				run.ID,
				run.WorkspaceID,
				run.LoopName,
				run.Status,
				store.FormatTimestamp(run.LastProgressAt),
				store.FormatTimestamp(run.CreatedAt),
				store.FormatTimestamp(run.StartedAt),
				run.DefinitionVersion,
				run.DefinitionDigest,
			); err != nil {
				t.Fatalf("insert v60 loop run %q error = %v", run.ID, err)
			}
		}
		if err := appendLoopRunEventWithExecutor(
			ctx,
			prefixDB,
			target.ID,
			target.WorkspaceID,
			loopRunEventStatusChanged,
			map[string]string{"from": "running", "to": "done", "status": "done"},
			now.Add(2*time.Minute),
		); err != nil {
			t.Fatalf("append v59 terminal event error = %v", err)
		}
		var oldRowID, publicSeq int64
		var eventID string
		if err := prefixDB.QueryRowContext(
			ctx,
			`SELECT rowid, id, seq FROM loop_run_events
		 WHERE loop_run_id = ? ORDER BY rowid DESC LIMIT 1`,
			target.ID,
		).Scan(&oldRowID, &eventID, &publicSeq); err != nil {
			t.Fatalf("read v59 loop event identity error = %v", err)
		}
		legacyRef := `{"kind":"watch_events_pending","subscriptions":[{"kind":"loop.terminal"}],` +
			`"cursors":{"loop_run_events":999999}}`
		if _, err := prefixDB.ExecContext(
			ctx,
			`UPDATE loop_runs SET status = 'watching', generation = 1 WHERE id = ?`,
			watcher.ID,
		); err != nil {
			t.Fatalf("park v59 watcher run error = %v", err)
		}
		if _, err := prefixDB.ExecContext(
			ctx,
			`INSERT INTO loop_generation_outputs (
			loop_run_id, generation, node_id, item_index, status, output_ref
		 ) VALUES (?, 1, 'watch_loops', 0, 'pending', ?)`,
			watcher.ID,
			legacyRef,
		); err != nil {
			t.Fatalf("insert v59 pending cursor error = %v", err)
		}
		if err := prefixDB.Close(); err != nil {
			t.Fatalf("close v59 GlobalDB error = %v", err)
		}
		prefixClosed = true

		upgraded, err := openGlobalMigrationUpgrade(t, path)
		if err != nil {
			t.Fatalf("open upgraded GlobalDB error = %v", err)
		}
		ctx = globalMigrationTestContext(t)
		upgradedClosed := false
		t.Cleanup(func() {
			if upgradedClosed {
				return
			}
			if closeErr := upgraded.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("close upgraded GlobalDB cleanup error = %v", closeErr)
			}
		})
		var watchSeq, migratedPublicSeq int64
		if err := upgraded.db.QueryRowContext(
			ctx,
			`SELECT watch_seq, seq FROM loop_run_events WHERE id = ?`,
			eventID,
		).Scan(&watchSeq, &migratedPublicSeq); err != nil {
			t.Fatalf("read migrated loop event identity error = %v", err)
		}
		if watchSeq != oldRowID || migratedPublicSeq != publicSeq {
			t.Fatalf(
				"migrated identities = (watch %d, public %d), want old rowid/public (%d, %d)",
				watchSeq,
				migratedPublicSeq,
				oldRowID,
				publicSeq,
			)
		}
		var migratedRef string
		if err := upgraded.db.QueryRowContext(
			ctx,
			`SELECT output_ref FROM loop_generation_outputs
		 WHERE loop_run_id = ? AND generation = 1 AND node_id = 'watch_loops'`,
			watcher.ID,
		).Scan(&migratedRef); err != nil {
			t.Fatalf("read migrated pending ref error = %v", err)
		}
		state, ok, err := watchpkg.EventsPendingFromOutputRef(migratedRef)
		if err != nil || !ok {
			t.Fatalf("EventsPendingFromOutputRef(migrated) = (_, %v, %v), want pending state", ok, err)
		}
		if got, want := state.CursorVersion, watchpkg.EventsCursorVersion; got != want {
			t.Fatalf("migrated cursor version = %d, want %d", got, want)
		}
		var migrationFence int64
		if err := upgraded.db.QueryRowContext(
			ctx,
			`SELECT COALESCE(MAX(lre.watch_seq), 0)
		 FROM loop_run_events lre
		 JOIN loop_runs lr
		   ON lr.id = lre.loop_run_id AND lr.workspace_id = lre.workspace_id
		 WHERE lr.workspace_id = ?`,
			workspaceID,
		).Scan(&migrationFence); err != nil {
			t.Fatalf("read migration fence error = %v", err)
		}
		if got := state.Cursors[looppkg.WatchEventsLoopStream]; got != migrationFence || got == 999999 {
			t.Fatalf("migrated loop cursor = %d, want migration fence %d", got, migrationFence)
		}
		parked, err := upgraded.ListParkedWatchEventSubscriptions(
			ctx,
			looppkg.ParkedWatchEventScanCursor{},
			10,
		)
		if err != nil {
			t.Fatalf("ListParkedWatchEventSubscriptions(after migration) error = %v", err)
		}
		if got, want := len(parked), 1; got != want || parked[0].LoopRunID != string(watcher.ID) {
			t.Fatalf("parked subscriptions after migration = %#v, want watcher %q", parked, watcher.ID)
		}
		hasGap, err := upgraded.parkedWatchEventSubscriptionHasGap(ctx, parked[0])
		if err != nil {
			t.Fatalf("parkedWatchEventSubscriptionHasGap(at fence) error = %v", err)
		}
		if hasGap {
			t.Fatal("parkedWatchEventSubscriptionHasGap(at fence) = true, want false")
		}
		beforeNew, err := upgraded.ReadMatches(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: workspaceID,
			Streams:     map[string]int64{looppkg.WatchEventsLoopStream: migrationFence},
			Kinds:       []string{loopRunEventStatusChanged},
			Limit:       10,
		})
		if err != nil {
			t.Fatalf("ReadMatches(at migration fence) error = %v", err)
		}
		if len(beforeNew) != 0 {
			t.Fatalf("events at migration fence = %#v, want no replay", beforeNew)
		}
		if err := appendLoopRunEventWithExecutor(
			ctx,
			upgraded.db,
			target.ID,
			target.WorkspaceID,
			loopRunEventStatusChanged,
			map[string]string{"from": "running", "to": "failed", "status": "failed"},
			now.Add(3*time.Minute),
		); err != nil {
			t.Fatalf("append post-migration terminal event error = %v", err)
		}
		afterNew, err := upgraded.ReadMatches(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: workspaceID,
			Streams:     map[string]int64{looppkg.WatchEventsLoopStream: migrationFence},
			Kinds:       []string{loopRunEventStatusChanged},
			Limit:       10,
		})
		if err != nil {
			t.Fatalf("ReadMatches(after migration fence) error = %v", err)
		}
		if got, want := len(afterNew), 1; got != want || afterNew[0].Seq <= migrationFence {
			t.Fatalf("post-migration matches = %#v, want one new durable position", afterNew)
		}
		hasGap, err = upgraded.parkedWatchEventSubscriptionHasGap(ctx, parked[0])
		if err != nil {
			t.Fatalf("parkedWatchEventSubscriptionHasGap(after new event) error = %v", err)
		}
		if !hasGap {
			t.Fatal("parkedWatchEventSubscriptionHasGap(after new event) = false, want true")
		}
		if err := upgraded.Close(ctx); err != nil {
			t.Fatalf("close upgraded GlobalDB error = %v", err)
		}
		upgradedClosed = true

		ctx = globalMigrationTestContext(t)
		reopened, err := OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatalf("OpenGlobalDB(reopened) error = %v", err)
		}
		t.Cleanup(func() {
			if closeErr := reopened.Close(testutil.Context(t)); closeErr != nil {
				t.Errorf("close reopened GlobalDB error = %v", closeErr)
			}
		})
		replayed, err := reopened.ReadMatches(ctx, looppkg.WatchEventsQuery{
			ReadScope:   store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: workspaceID,
			Streams:     map[string]int64{looppkg.WatchEventsLoopStream: migrationFence},
			Kinds:       []string{loopRunEventStatusChanged},
			Limit:       10,
		})
		if err != nil {
			t.Fatalf("ReadMatches(after reopen) error = %v", err)
		}
		if got, want := len(replayed), 1; got != want || replayed[0].Seq != afterNew[0].Seq {
			t.Fatalf("reopened matches = %#v, want durable post-migration event %#v", replayed, afterNew[0])
		}
	})
}

func compileLoopTerminalWatchEventsDefinitionForTest(t *testing.T) *looppkg.ResolvedDefinition {
	t.Helper()
	resolved, err := looppkg.NewCompiler().Compile(dsl.Definition{
		APIVersion: dsl.APIVersion,
		Kind:       dsl.KindLoop,
		Graph: dsl.Graph{
			Nodes: []dsl.Node{
				{
					ID:     "watch_loops",
					Class:  dsl.NodeClassSource,
					Kind:   string(dsl.SourceWatchEvents),
					Events: []dsl.EventSubscription{{Kind: string(hookspkg.HookLoopTerminal)}},
				},
				{
					ID:    "summarize",
					Class: dsl.NodeClassAction,
					Kind:  string(dsl.ActionTransform),
					Params: dsl.NodeParams{
						"map": map[string]any{"ok": map[string]any{"value": true}},
					},
				},
			},
			Edges: []dsl.Edge{{From: "watch_loops", To: "summarize"}},
		},
	})
	if err != nil {
		t.Fatalf("Compile(loop terminal watch-events) error = %v", err)
	}
	return resolved
}
