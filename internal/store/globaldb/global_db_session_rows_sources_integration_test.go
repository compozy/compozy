//go:build integration

package globaldb

import (
	"slices"
	"testing"

	"github.com/compozy/compozy/internal/store"
)

func TestSessionRowSources(t *testing.T) {
	t.Parallel()
	t.Run("Should retain both keys and changes beyond the first columns in repeated updates", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ws := registerWorkspaceForGlobalTests(t, db, "row-keys", t.TempDir())
		f := newSavedCatalog(t, db, ws)
		f.write(t, `INSERT INTO sessions(id,profile_id,agent_name,workspace_id,state,created_at,updated_at)
 VALUES ('old',?,'coder',?,'stopped','2026-12-28T00:00:00Z','2026-12-28T00:00:00Z')`, store.DefaultProfileID, ws)
		f.equal(t)
		f.write(t, `BEGIN;
 UPDATE sessions SET name='changed' WHERE id='old';
 UPDATE sessions SET state='active' WHERE id='old';
 UPDATE sessions SET id='new' WHERE id='old';
 UPDATE sessions SET pending_clarify_count=1 WHERE id='new';
 COMMIT`)
		got := f.equal(t)
		keys := slices.Clone(f.loader.last.SessionIDs)
		slices.Sort(keys)
		if f.loader.last.All || !slices.Equal(keys, []string{"new", "old"}) ||
			len(got.Sessions) != 1 || got.Sessions[0].ID != "new" || got.Sessions[0].State != "active" {
			t.Fatalf("rows=%+v change=%+v", got, f.loader.last)
		}
		before := f.loader.loads
		f.write(t, `UPDATE sessions SET pending_clarify_count=0 WHERE id='new'`)
		f.equal(t)
		if f.loader.loads != before+1 || !slices.Equal(f.loader.last.SessionIDs, []string{"new"}) {
			t.Fatalf("late column change=%+v loads=%d", f.loader.last, f.loader.loads)
		}
		f.write(t, `UPDATE sessions SET pending_clarify_count=0 WHERE id='new'`)
		f.equal(t)
		if f.loader.loads != before+1 {
			t.Fatalf("unchanged value caused %d extra loads", f.loader.loads-before-1)
		}
	})
	t.Run("Should refresh review membership after a worktree, link, queue or forge write", func(t *testing.T) {
		t.Parallel()
		f := newPageContract(t)
		q := f.query
		q.Columns = []string{store.SessionBoardInReview}
		assertReview := func(id string, want bool) {
			t.Helper()
			ids := sessionIDsFromInfos(f.page(q).Sessions)
			if slices.Contains(ids, id) != want {
				t.Fatalf("review=%v, want %s present=%t", ids, id, want)
			}
		}
		assertReview("review", true)
		assertReview("linked", true)
		assertReview("queued", false)
		f.exec("UPDATE worktree_status SET detached=1")
		assertReview("review", false)
		f.exec("UPDATE worktree_status SET detached=0")
		assertReview("review", true)
		f.exec("UPDATE worktrees SET state='missing' WHERE id='wt'")
		assertReview("review", false)
		f.exec("UPDATE session_input_queue SET dispatchable=0 WHERE id='input'")
		assertReview("queued", true)
		f.exec("UPDATE session_work_links SET unlinked=1 WHERE session_id='linked'")
		assertReview("linked", false)
		f.exec("UPDATE forge_pull_requests SET pr_state='closed'")
		assertReview("queued", false)
	})
	t.Run(
		"Should hide replaced sessions, verdict sessions, move targets and descendants of deleted side chats",
		func(t *testing.T) {
			t.Parallel()
			f := newPageContract(t)
			q := f.query
			q.ExcludeVerdictOnly = true
			initial := f.page(q)
			f.exec("DELETE FROM session_replacements WHERE source_session_id='old'")
			if p := f.page(q); p.Total != initial.Total+1 {
				t.Fatalf("removed replacement: %+v", p)
			}
			f.exec("UPDATE session_creation_profiles SET profile_json='{}' WHERE profile_ref='verdict'")
			if p := f.page(q); p.Total != initial.Total+2 {
				t.Fatalf("changed profile: %+v", p)
			}
			f.exec("UPDATE session_moves SET phase='active' WHERE session_id='move'")
			if p := f.page(q); p.Total != initial.Total+3 {
				t.Fatalf("activated target: %+v", p)
			}
			f.exec("DELETE FROM session_derivations WHERE child_session_id='deleted-side'")
			if p := f.page(q); p.Total != initial.Total+4 {
				t.Fatalf("removed side receipt: %+v", p)
			}
			f.exec(`INSERT INTO session_derivations(workspace_id,idempotency_key,profile_id,request_fingerprint,
 source_session_id,child_session_id,kind,outcome_json,created_at,child_deleted_at)
 VALUES(?,'delete-side',?,'hash','parent','deleted-side','side','{}','2026-12-10T00:00:00Z','2026-12-11T00:00:00Z')`,
				f.scope.WorkspaceID, f.scope.ProfileID)
			if p := f.page(q); p.Total != initial.Total+3 {
				t.Fatalf("deleted side: %+v", p)
			}
		},
	)
	t.Run("Should reevaluate always-on ownership and automation definitions after each commit", func(t *testing.T) {
		t.Parallel()
		f := newPageContract(t)
		q := f.query
		q.Facets = &store.SessionListFacets{Kinds: []string{store.SessionKindAlwaysOn}}
		if p := f.page(q); p.Total != 1 {
			t.Fatalf("initial mains=%+v", p)
		}
		f.exec("UPDATE agent_instances SET archived_at=created_at WHERE main_session_id=?", f.main)
		if p := f.page(q); p.Total != 0 {
			t.Fatalf("archived mains=%+v", p)
		}
		q.Facets = nil
		q.ExcludeAutomation = true
		base := f.page(q).Total
		f.exec("DELETE FROM automation_runs WHERE id='run'")
		if p := f.page(q); p.Total != base+2 {
			t.Fatalf("removed run=%+v", p)
		}
		f.exec(
			`INSERT INTO automation_jobs(id,profile_id,scope,name,agent_name,prompt,retry,fire_limit,created_at,updated_at)
 VALUES ('gone-job',?,'global','Job','coder','prompt','{}','{}','t','t')`,
			store.DefaultProfileID,
		)
		if p := f.page(q); p.Total != base {
			t.Fatalf("job=%+v", p)
		}
		f.exec("DELETE FROM automation_jobs WHERE id='gone-job'")
		if p := f.page(q); p.Total != base+2 {
			t.Fatalf("removed job=%+v", p)
		}
		f.exec(
			`INSERT INTO automation_triggers(id,profile_id,scope,name,agent_name,prompt,event,retry,fire_limit,created_at,updated_at)
 VALUES ('gone-job',?,'global','Trigger','coder','prompt','event','{}','{}','t','t')`,
			store.DefaultProfileID,
		)
		if p := f.page(q); p.Total != base {
			t.Fatalf("trigger=%+v", p)
		}
	})
	t.Run("Should observe a job deletion that cascades from an untracked workspace", func(t *testing.T) {
		t.Parallel()
		f := newPageContract(t)
		owner := registerWorkspaceForGlobalTests(t, f.db, "job-owner", t.TempDir())
		q := f.query
		q.ExcludeAutomation = true
		f.exec("DELETE FROM automation_runs WHERE id='run'")
		visible := f.page(q).Total
		f.exec(
			`INSERT INTO automation_jobs(id,profile_id,scope,workspace_id,name,agent_name,prompt,retry,fire_limit,created_at,updated_at)
 VALUES ('gone-job',?,'workspace',?,'Job','coder','prompt','{}','{}','t','t')`,
			f.scope.ProfileID,
			owner,
		)
		if got := f.page(q); got.Total != visible-2 {
			t.Fatalf("automation family before cascade=%+v", got)
		}
		// The workspace owns the definition. The two sessions survive in a different workspace.
		f.exec("DELETE FROM workspaces WHERE id=?", owner)
		if got := f.page(q); got.Total != visible {
			t.Fatalf("automation family after cascade=%+v", got)
		}
	})
	t.Run("Should hide descendants after the repository deletes their side chat", func(t *testing.T) {
		t.Parallel()
		f := newPageContract(t)
		registerLayoutSession(t.Context(), t, f.db, f.scope.WorkspaceID, "deleted-side")
		f.exec(`UPDATE session_derivations SET child_deleted_at=NULL WHERE child_session_id='deleted-side';
 UPDATE sessions SET session_type='user',parent_session_id='parent',root_session_id='parent',
 spawn_depth=1,lineage_kind='side',origin_agent_name='coder'
 WHERE id='deleted-side'`)
		checkHidden := func() {
			t.Helper()
			ids := sessionIDsFromInfos(f.page(f.query).Sessions)
			if slices.Contains(ids, "side-child") || slices.Contains(ids, "deleted-side") {
				t.Fatalf("visible side family=%v", ids)
			}
		}
		checkHidden()
		before, _ := f.rows.SessionRowsMemory()
		if err := f.db.DeleteSession(t.Context(), "deleted-side"); err != nil {
			t.Fatal(err)
		}
		checkHidden()
		if after, _ := f.rows.SessionRowsMemory(); after != before-1 {
			t.Fatalf("saved rows after side deletion=%d, want %d", after, before-1)
		}
		f.exec("DELETE FROM session_derivations WHERE child_session_id='deleted-side'")
		if got := f.page(f.query); !slices.Contains(sessionIDsFromInfos(got.Sessions), "side-child") {
			t.Fatal("the child did not survive the side deletion")
		}
	})
	t.Run("Should omit loads for unrelated check times, scheduler times and unchanged values", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ws := registerSessionForGlobalTests(t, db, "a")
		f := newSavedCatalog(t, db, ws)
		f.write(
			t,
			`INSERT INTO worktrees(id,profile_id,workspace_id,name,branch,path,state,origin,created_at,updated_at)
 VALUES('wt',?,?,'name','main','path','ready','manual','t','t')`,
			store.DefaultProfileID,
			ws,
		)
		f.write(t, `INSERT INTO worktree_status(worktree_id,branch,detached) VALUES('wt','main',0)`)
		f.write(t, `UPDATE sessions SET worktree_id='wt' WHERE id='a'`)
		f.write(
			t,
			`INSERT INTO automation_jobs(id,profile_id,scope,name,agent_name,prompt,retry,fire_limit,created_at,updated_at)
 VALUES ('job',?,'global','Job','coder','prompt','{}','{}','t','t')`,
			store.DefaultProfileID,
		)
		f.write(t, `INSERT INTO automation_scheduler_state(job_id,updated_at) VALUES ('job','t')`)
		f.equal(t)
		before := f.loader.loads
		f.write(t, `UPDATE worktree_status SET refreshed_at='2026-12-28T00:00:00Z'`)
		f.write(t, `UPDATE worktrees SET updated_at='2026-12-28T00:00:00Z'`)
		f.write(t, `UPDATE automation_scheduler_state SET next_run_at='2026-12-28T00:00:00Z'`)
		f.write(t, `UPDATE automation_jobs SET updated_at='2026-12-28T00:00:00Z'`)
		f.write(t, `UPDATE sessions SET name=name`)
		f.equal(t)
		if f.loader.loads != before {
			t.Fatalf("extra loads=%d", f.loader.loads-before)
		}
		f.write(t, `UPDATE worktree_status SET branch='topic'`)
		f.equal(t)
		if f.loader.loads != before+1 || !slices.Equal(f.loader.last.WorktreeIDs, []string{"wt"}) {
			t.Fatalf("last=%+v", f.loader.last)
		}
	})
	t.Run("Should read label assignments through SQL on the next list", func(t *testing.T) {
		t.Parallel()
		labels := newSessionLabelFixture(t)
		label := labels.label("Urgent", nil)
		owner := labels.seed("owner")
		f := newSavedCatalog(t, labels.db, owner.WorkspaceID)
		q := f.q
		q.Labels = &store.LabelQuery{View: "rows", Positive: []string{label}}
		before, err := f.reads.PageSessions(t.Context(), q)
		if err != nil || before.Total != 0 {
			t.Fatalf("before=%+v err=%v", before, err)
		}
		if _, err := labels.db.ChangeRootLabels(t.Context(), owner, store.RootLabelChange{
			ExpectedRevision: "r0", CatalogRevision: labels.revision, Add: []string{label},
		}); err != nil {
			t.Fatal(err)
		}
		after, err := f.reads.PageSessions(t.Context(), q)
		if err != nil || after.Total != 1 || f.probe.pages != 2 || len(after.Sessions) != 1 ||
			after.Sessions[0].ID != owner.SessionID {
			t.Fatalf("after=%+v calls=%d err=%v", after, f.probe.pages, err)
		}
	})
}
