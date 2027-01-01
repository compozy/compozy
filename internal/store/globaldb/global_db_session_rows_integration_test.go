//go:build integration

package globaldb

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessionrows"
)

type countedRowLoader struct {
	*SessionRepo
	loads int
	last  sessionrows.Change
	onPin func()
}

func (l *countedRowLoader) LoadSessionRows(
	ctx context.Context,
	pin func() (sessionrows.Change, bool),
) (sessionrows.Rows, error) {
	l.loads++
	return l.SessionRepo.LoadSessionRows(ctx, func() (sessionrows.Change, bool) {
		if l.onPin != nil {
			l.onPin()
		}
		change, ok := pin()
		if ok {
			l.last = change
		}
		return change, ok
	})
}

type savedCatalog struct {
	db     *GlobalDB
	loader *countedRowLoader
	probe  *catalogPageProbe
	reads  *sessionrows.Store
	q      store.SessionCatalogPageQuery
}

func newSavedCatalog(t *testing.T, db *GlobalDB, workspace string) *savedCatalog {
	t.Helper()
	f := &savedCatalog{
		db:     db,
		loader: &countedRowLoader{SessionRepo: db.SessionRepo},
		probe:  &catalogPageProbe{SessionRepo: db.SessionRepo},
		q: store.SessionCatalogPageQuery{
			ReadScope:      store.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID:    workspace,
			Limit:          25,
			Sort:           "recent",
			RepositoryKeys: map[string]string{workspace: "repo"},
		},
	}
	f.reads = sessionrows.New(db.SessionRowsTracker(), f.loader, f.probe, db.now)
	if err := f.reads.Warm(t.Context()); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *savedCatalog) write(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := f.db.db.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatalf("write %q: %v", query, err)
	}
}

func (f *savedCatalog) equal(t *testing.T) store.SessionCatalogPage {
	t.Helper()
	q := f.q
	ctx := t.Context()
	got, err := f.reads.PageSessions(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	want, err := f.db.PageSessions(ctx, q)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("memory=%+v SQL=%+v error=%v", got, want, err)
	}
	f.equalFacets(t, q)
	if f.probe.pages != 0 {
		t.Fatalf("unexpected SQL pages=%d", f.probe.pages)
	}
	return got
}

func (f *savedCatalog) equalFacets(t *testing.T, q store.SessionCatalogPageQuery) store.SessionCatalogFacetResult {
	t.Helper()
	want, err := f.db.SessionCatalogFacets(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.reads.SessionCatalogFacets(t.Context(), q)
	if err != nil || !reflect.DeepEqual(got, want) || f.probe.facets != 0 {
		t.Fatalf("memory=%+v SQL=%+v fallback calls=%d error=%v", got, want, f.probe.facets, err)
	}
	return got
}

func TestSavedSessionFacetContract(t *testing.T) {
	t.Parallel()
	t.Run("Should scope counts and keep the durable terminal approvals of live sessions", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		ws := registerWorkspaceForGlobalTests(t, db, "facets", t.TempDir())
		other := registerWorkspaceForGlobalTests(t, db, "foreign", t.TempDir())
		at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		f := newSavedCatalog(t, db, ws)
		const second = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
		f.write(
			t,
			`INSERT INTO profiles(id,name,color,icon,state,created_at) VALUES (?, 'other','#8E8EB5','circle','active',?)`,
			second,
			store.FormatTimestamp(at),
		)
		for _, id := range []string{"live", "second", "outside", "main", "quiet", "clarify", "parked", "failed", "returned", "finished", "active"} {
			info := sessionInfoForWorkspaceStateIndexTest(id, ws, "stopped", at)
			switch id {
			case "live", "finished", "active":
				info.State = "active"
			case "second":
				info.ProfileID = second
			case "outside":
				info.WorkspaceID = other
			}
			if err := db.RegisterSession(ctx, &info); err != nil {
				t.Fatal(err)
			}
			if slices.Contains([]string{"live", "second", "outside"}, id) {
				if _, err := db.CreatePendingInteraction(ctx, store.PendingInteractionCreate{
					InteractionID: id + "-approval", SessionID: id, Kind: "permission", ProviderRequestID: id,
					Payload: store.PendingInteractionPayload{ToolID: "compozy__terminal_write"}, CreatedAt: at,
				}); err != nil {
					t.Fatal(err)
				}
			}
		}
		f.write(t, `UPDATE sessions SET pending_clarify_count=(id IN ('clarify','parked')),
 parked_at=CASE WHEN id='parked' THEN updated_at END, later_returned_at=CASE WHEN id='returned' THEN updated_at END,
 failure_kind=CASE WHEN id='failed' THEN ? END, instance_id=CASE WHEN id='main' THEN 'inst' END,
 last_settled_revision=(id='finished'),attention_revision=(id='finished')`, string(store.FailureProcess))
		q := f.q
		q.Limit, q.Later = 1, store.SessionLaterExclude
		q.Overlay = &store.SessionCatalogOverlay{FacetIDs: []string{"live"}}
		q.Badges = []string{"running"}
		q.Columns = []string{store.SessionBoardWorking}
		q.AttentionOnly = true
		full := f.equalFacets(t, q)
		if full.Facets.TerminalApprovals != 1 || full.Later != 1 || full.Facets.All <= q.Limit {
			t.Fatalf("full=%+v", full)
		}
		signals := store.SessionInstanceSignals{"main": {InstanceID: "inst", ProfileID: store.DefaultProfileID,
			WorkspaceID: ws, AgentName: "coder", Column: store.SessionBoardWorking}}
		q.Overlay.WorkingSignals = signals
		summary := f.equalFacets(t, q)
		if !summary.WorkingProfiles[store.DefaultProfileID] || summary.Facets.TerminalApprovals != 1 ||
			summary.Facets.NeedsYou != full.Facets.NeedsYou {
			t.Fatalf("summary=%+v", summary)
		}
		q.ReadScope = store.ReadScope{AllProfiles: true}
		if summary := f.equalFacets(t, q); summary.Facets.TerminalApprovals != 2 || len(summary.ByProfile) != 2 {
			t.Fatalf("profiles=%+v", summary)
		}
		q.ExcludeIDs = []string{"live"}
		if summary := f.equalFacets(t, q); summary.Facets.TerminalApprovals != 1 {
			t.Fatalf("explicit exclusion=%+v", summary)
		}
		q.WorkspaceID = ""
		q.InstanceSignals = signals
		q.Overlay.WorkingSignals = nil
		f.equalFacets(t, q)
		q.WorkspaceIDs = []string{other}
		f.equalFacets(t, q)

		// Change only the interaction. A session write would mask a missing interaction hook.
		q = f.q
		q.Overlay = &store.SessionCatalogOverlay{FacetIDs: []string{"live"}}
		if got := f.equalFacets(t, q); got.Facets.TerminalApprovals != 1 {
			t.Fatalf("initial approvals=%+v", got)
		}
		before := f.loader.loads
		f.write(t, `UPDATE session_pending_interactions SET payload_json='{"tool_id":"compozy__read"}'
 WHERE interaction_id='live-approval'`)
		if got := f.equalFacets(t, q); got.Facets.TerminalApprovals != 0 || f.loader.loads != before+1 ||
			f.loader.last.All || !slices.Equal(f.loader.last.SessionIDs, []string{"live"}) {
			t.Fatalf("changed approval=%+v change=%+v loads=%d", got, f.loader.last, f.loader.loads)
		}
	})
}

func TestSessionRowPublication(t *testing.T) {
	t.Parallel()
	t.Run("Should publish manager and observe writes and remove deleted workspace rows", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ws := registerWorkspaceForGlobalTests(t, db, "reconcile", t.TempDir())
		f := newSavedCatalog(t, db, ws)
		at := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
		// A missing stop reason must not force the saved catalog to read the full SQL page.
		info := sessionInfoForWorkspaceStateIndexTest("saved", ws, "stopped", at)
		if err := db.RegisterSession(t.Context(), &info); err != nil {
			t.Fatal(err)
		}
		if p := f.equal(t); p.Total != 1 || !slices.Equal(f.loader.last.SessionIDs, []string{"saved"}) {
			t.Fatalf("creation=%+v change=%+v", p, f.loader.last)
		}
		observed := sessionInfoForWorkspaceStateIndexTest("observed", ws, "stopped", at)
		if _, err := db.ReconcileSessionChanges(
			t.Context(),
			[]store.SessionInfo{observed},
			[]string{"saved"},
		); err != nil {
			t.Fatal(err)
		}
		if p := f.equal(t); p.Total != 2 {
			t.Fatalf("observed=%+v", p)
		}
		if err := db.DeleteWorkspace(t.Context(), ws); err != nil {
			t.Fatal(err)
		}
		if p := f.equal(t); p.Total != 0 {
			t.Fatalf("after deletion=%+v", p)
		}
	})
	t.Run("Should publish prepared statements and RETURNING on exhaustion or early close", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ws := registerSessionForGlobalTests(t, db, "saved")
		f := newSavedCatalog(t, db, ws)
		prepared, err := db.db.PrepareContext(t.Context(), "UPDATE sessions SET name=? WHERE id='saved'")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := prepared.Close(); err != nil {
				t.Error(err)
			}
		})
		if _, err := prepared.ExecContext(t.Context(), "prepared"); err != nil {
			t.Fatal(err)
		}
		f.equal(t)
		for i := range 2 {
			name := fmt.Sprintf("return-%d", i)
			rows, err := db.db.QueryContext(t.Context(), "UPDATE sessions SET name=? RETURNING id", name)
			if err != nil {
				t.Fatal(err)
			}
			if i == 0 {
				for rows.Next() {
					var id string
					if err := rows.Scan(&id); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := rows.Close(); err != nil {
				t.Fatal(err)
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			if got := f.equal(t); len(got.Sessions) != 1 || got.Sessions[0].Name != name {
				t.Fatalf("write %d: %+v", i, got)
			}
		}
	})
	t.Run("Should discard rolled back writes and preserve a committed savepoint sibling", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ws := registerSessionForGlobalTests(t, db, "saved")
		f := newSavedCatalog(t, db, ws)
		for i := range 3 {
			tx, err := db.db.BeginTx(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}
			exec := func(query string) {
				t.Helper()
				if _, err := tx.ExecContext(t.Context(), query); err != nil {
					t.Fatal(err)
				}
			}
			switch i {
			case 0:
				exec("UPDATE sessions SET name='kept'")
				exec("SAVEPOINT nested")
				exec("UPDATE sessions SET name='discarded'")
				exec("ROLLBACK TO nested")
				if err := tx.Commit(); err != nil {
					t.Fatal(err)
				}
			case 1:
				exec("UPDATE sessions SET name='discarded'")
				if err := tx.Rollback(); err != nil {
					t.Fatal(err)
				}
			case 2:
				exec("PRAGMA defer_foreign_keys = ON")
				// An owner change fails in a BEFORE trigger. The worktree FK fails at commit.
				exec("UPDATE sessions SET name='discarded',worktree_id='missing'")
				if err := tx.Commit(); !isSQLiteForeignKeyConstraint(err) {
					t.Fatalf("commit error = %v, want a deferred worktree constraint", err)
				}
			}
			if got := f.equal(t); len(got.Sessions) != 1 || got.Sessions[0].Name != "kept" {
				t.Fatalf("transaction %d: %+v", i, got)
			}
		}
	})
	t.Run("Should resume incremental tracking on the same writer after a bulk statement", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openTestGlobalDB(t)
		ws := registerWorkspaceForGlobalTests(t, db, "bulk", t.TempDir())
		conn, err := db.db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := conn.Close(); err != nil {
				t.Error(err)
			}
		})
		exec := func(query string, args ...any) {
			t.Helper()
			if _, err := conn.ExecContext(ctx, query, args...); err != nil {
				t.Fatalf("write %q: %v", query, err)
			}
		}
		const batchSize = 502
		exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < ?)
 INSERT INTO sessions(id,profile_id,workspace_id,agent_name,name,state,created_at,updated_at)
 SELECT printf('bulk-%d',i),?,?,'coder','initial','stopped','2026-12-28T00:00:00Z','2026-12-28T00:00:00Z' FROM n`,
			batchSize, store.DefaultProfileID, ws)
		f := newSavedCatalog(t, db, ws)
		f.q.Limit = batchSize
		checkRows := func(batchName, firstName string) {
			t.Helper()
			page := f.equal(t)
			if page.Total != batchSize || len(page.Sessions) != batchSize {
				t.Fatalf("total=%d rows=%d", page.Total, len(page.Sessions))
			}
			for i := range page.Sessions {
				row := &page.Sessions[i]
				want := batchName
				if row.ID == "bulk-1" {
					want = firstName
				}
				if row.Name != want {
					t.Fatalf("session %q name=%q want=%q", row.ID, row.Name, want)
				}
			}
		}
		checkDelta := func(before int, batchName, firstName string) {
			t.Helper()
			checkRows(batchName, firstName)
			if f.loader.loads != before+1 || f.loader.last.All ||
				!slices.Equal(f.loader.last.SessionIDs, []string{"bulk-1"}) {
				t.Fatalf("loads=%d want=%d change=%+v", f.loader.loads, before+1, f.loader.last)
			}
		}
		writeOne := func(name string) {
			t.Helper()
			before := f.loader.loads
			exec("UPDATE sessions SET name=? WHERE id='bulk-1'", name)
			checkDelta(before, "committed", name)
		}
		exec("UPDATE sessions SET name='automatic'")
		checkRows("automatic", "automatic")
		exec("BEGIN")
		exec("UPDATE sessions SET name='committed'")
		checkRows("automatic", "automatic")
		exec("COMMIT")
		checkRows("committed", "committed")
		if !f.loader.last.All {
			t.Fatalf("bulk commit change=%+v", f.loader.last)
		}
		writeOne("after-commit")
		exec("BEGIN")
		exec("UPDATE sessions SET name='discarded'")
		exec("ROLLBACK")
		checkRows("committed", "after-commit")
		writeOne("after-rollback")

		// Count trigger invocations instead of assuming a particular SQLite update order.
		exec(`CREATE TEMP TABLE batch_steps(n INTEGER NOT NULL);
 INSERT INTO batch_steps VALUES (0);
 CREATE TEMP TRIGGER fail_bulk AFTER UPDATE OF name ON main.sessions
 WHEN NEW.name IN ('abort','rollback') BEGIN
 UPDATE batch_steps SET n=n+1;
 SELECT RAISE(ABORT,'abort after 501') WHERE NEW.name='abort' AND (SELECT n FROM batch_steps)>501;
 SELECT RAISE(ROLLBACK,'rollback after 501') WHERE NEW.name='rollback' AND (SELECT n FROM batch_steps)>501;
 END`)
		first := "after-rollback"
		for _, mode := range []string{"abort", "rollback"} {
			exec("BEGIN")
			if _, err := conn.ExecContext(ctx, "UPDATE sessions SET name=?", mode); err == nil ||
				!strings.Contains(err.Error(), mode+" after 501") {
				t.Fatalf("%s on row 502: %v", mode, err)
			}
			if mode == "abort" {
				exec("ROLLBACK")
			}
			checkRows("committed", first)
			first = "after-trigger-" + mode
			writeOne(first)
		}

		before := f.loader.loads
		exec(`BEGIN; UPDATE sessions SET name='discarded'; ROLLBACK;
 UPDATE sessions SET name='after-script-rollback' WHERE id='bulk-1'`)
		checkDelta(before, "committed", "after-script-rollback")
		exec(`BEGIN; UPDATE sessions SET name='first-commit'; COMMIT;
 BEGIN; UPDATE sessions SET name='second-commit' WHERE id='bulk-1'`)
		// Consume the first publication while the next transaction is still private.
		checkRows("first-commit", "first-commit")
		before = f.loader.loads
		exec("COMMIT")
		checkDelta(before, "first-commit", "second-commit")
	})
	t.Run("Should include trigger writes and cascades in the next snapshot", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ws := registerSessionForGlobalTests(t, db, "saved")
		f := newSavedCatalog(t, db, ws)
		f.write(t, `CREATE TABLE changes(name TEXT)`)
		f.write(t, `CREATE TRIGGER update_saved AFTER INSERT ON changes BEGIN UPDATE sessions SET name=NEW.name; END`)
		f.write(t, `INSERT INTO changes VALUES ('triggered')`)
		if got := f.equal(t); len(got.Sessions) != 1 || got.Sessions[0].Name != "triggered" {
			t.Fatalf("trigger=%+v", got)
		}
		f.write(t, `INSERT INTO session_folders VALUES ('folder',?,?,'Folder',1,'t','t')`, store.DefaultProfileID, ws)
		f.write(t, `INSERT INTO session_folders VALUES ('other',?,?,'Other',2,'t','t')`, store.DefaultProfileID, ws)
		f.write(t, `INSERT INTO session_placements VALUES ('saved',?,?,'folder',0,'t')`, store.DefaultProfileID, ws)
		f.q.Folder = "folder"
		if got := f.equal(t); got.Total != 1 {
			t.Fatalf("folder membership=%+v", got)
		}
		f.write(t, `UPDATE session_placements SET folder_id='other' WHERE session_id='saved'`)
		if got := f.equal(t); got.Total != 0 || f.loader.last.All ||
			!slices.Equal(f.loader.last.SessionIDs, []string{"saved"}) {
			t.Fatalf("old folder=%+v change=%+v", got, f.loader.last)
		}
		f.q.Folder = "other"
		if got := f.equal(t); got.Total != 1 {
			t.Fatalf("new folder=%+v", got)
		}
		f.write(t, `UPDATE session_placements SET folder_id='folder' WHERE session_id='saved'`)
		f.q.Folder = "folder"
		if got := f.equal(t); got.Total != 1 {
			t.Fatalf("restored folder membership=%+v", got)
		}
		f.write(t, `DELETE FROM session_folders WHERE id='folder'`)
		if got := f.equal(t); got.Total != 0 {
			t.Fatalf("cascade=%+v", got)
		}
	})
	t.Run("Should never combine two commits when a writer moves two sessions after the first read", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ws := registerSessionForGlobalTests(t, db, "one")
		other := registerSessionForGlobalTests(t, db, "two")
		f := newSavedCatalog(t, db, ws)
		f.write(t, `UPDATE sessions SET name='first' WHERE id='one'`)
		var once sync.Once
		f.loader.onPin = func() {
			once.Do(func() {
				f.write(t, `UPDATE sessions SET workspace_id=CASE id WHEN 'one' THEN ? ELSE ? END`, other, ws)
			})
		}
		if p := f.equal(t); p.Total != 1 || len(p.Sessions) != 1 || p.Sessions[0].ID != "two" || f.loader.loads != 3 {
			t.Fatalf("snapshot=%+v loads=%d", p, f.loader.loads)
		}
	})
}
