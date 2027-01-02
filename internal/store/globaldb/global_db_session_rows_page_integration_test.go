//go:build integration

package globaldb

import (
	"context"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessionrows"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type catalogPageProbe struct {
	*SessionRepo
	pages, ancestors, facets int
}

func (p *catalogPageProbe) PageSessions(
	ctx context.Context,
	q store.SessionCatalogPageQuery,
) (store.SessionCatalogPage, error) {
	p.pages++
	return p.SessionRepo.PageSessions(ctx, q)
}

func (p *catalogPageProbe) SessionCatalogAncestors(
	ctx context.Context,
	q store.SessionCatalogPageQuery,
	ids []string,
) ([]store.SessionInfo, error) {
	p.ancestors++
	return p.SessionRepo.SessionCatalogAncestors(ctx, q, ids)
}

func (p *catalogPageProbe) SessionCatalogFacets(
	ctx context.Context,
	q store.SessionCatalogPageQuery,
) (store.SessionCatalogFacetResult, error) {
	p.facets++
	return p.SessionRepo.SessionCatalogFacets(ctx, q)
}

type pageContract struct {
	t        *testing.T
	db       *GlobalDB
	rows     *sessionrows.Store
	fallback *catalogPageProbe
	scope    store.SessionLayoutScope
	query    store.SessionCatalogPageQuery
	main     string
}

func newPageContract(t *testing.T) *pageContract {
	t.Helper()
	db, main := catalogMainFixture(t)
	scope := store.SessionLayoutScope{ProfileID: main.ProfileID, WorkspaceID: main.WorkspaceID}
	ctx := t.Context()
	f := &pageContract{t: t, db: db, scope: scope, main: main.MainSessionID}
	f.query = store.SessionCatalogPageQuery{
		ReadScope: store.ReadScope{ProfileID: scope.ProfileID}, WorkspaceID: scope.WorkspaceID,
		Sort: "recent", Limit: 50, RepositoryKeys: map[string]string{scope.WorkspaceID: "repo"},
		DefaultBranches: map[string][]string{scope.WorkspaceID: {"main"}},
		InstanceSignals: store.SessionInstanceSignals{f.main: {
			ProfileID: scope.ProfileID, WorkspaceID: scope.WorkspaceID, InstanceID: main.ID,
			AgentName: "coder", Column: store.SessionBoardWaiting,
			ReportAt: new(time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)),
		}},
	}
	for _, id := range []string{
		"parent", "child", "thread", "continued", "fork", "sub", "remote-sub", "old", "middle", "new", "worker",
		"side-child", "parked", "archived", "queued", "linked", "working", "needs", "unseen", "review",
		"job", "job-child", "verdict", "move", "expired", "lease", "triage",
	} {
		registerLayoutSession(ctx, t, db, scope.WorkspaceID, id)
	}
	other := registerWorkspaceForGlobalTests(t, db, "other", t.TempDir())
	registerLayoutSession(ctx, t, db, other, "other-project")
	foreign := sessionInfoForWorkspaceStateIndexTest("other-profile", scope.WorkspaceID, "stopped",
		time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC))
	foreign.ProfileID = "00000000000000000000000001"
	f.exec(`INSERT INTO profiles(id,name,color,icon,state,created_at)
 VALUES (?,'other','#E8572A','circle','active',?)`, foreign.ProfileID, store.FormatTimestamp(foreign.CreatedAt))
	if err := db.RegisterSession(ctx, &foreign); err != nil {
		t.Fatal(err)
	}
	f.exec(`UPDATE sessions SET name='École', provider='codex',model='a' WHERE id IN ('child','sub');
 UPDATE sessions SET name='éCOLE',agent_name='second',provider='codex',model='b' WHERE id='worker';
 UPDATE sessions SET name='  Title  ' WHERE id='parent';
 UPDATE sessions SET state='active',last_settled_revision=1,attention_changed_at=created_at WHERE id='unseen';
 UPDATE sessions SET state='active',last_update_at=created_at,activity_json='{"turn_id":"running"}' WHERE id='working';
 UPDATE sessions SET state='active',pending_clarify_count=1,blocker_revision=2 WHERE id='needs';
 UPDATE sessions SET state='active',attached_to='one',attach_expires_at='2099-01-01T00:00:00.000000000Z' WHERE id='lease';
 UPDATE sessions SET state='active',attached_to='two',attach_expires_at='2001-01-01T00:00:00.000000000Z' WHERE id='expired';
 UPDATE sessions SET archived_at=created_at WHERE id='archived';
 UPDATE sessions SET parked_at=created_at WHERE id='parked';
 UPDATE sessions SET session_type='triage' WHERE id='triage';
 INSERT INTO session_creation_profiles VALUES ('verdict','{"runtime_mode":"verdict-only"}','2026-12-21T00:00:00Z');
 UPDATE sessions SET session_type='system',creation_profile_ref='verdict' WHERE id='verdict';
 INSERT INTO session_moves(move_id,role,session_id,protocol,phase,phase_entered_at,created_at,updated_at)
 SELECT 'target','target',id,'fixture','preparing',created_at,created_at,updated_at FROM sessions WHERE id='move'`)
	f.seedHierarchy()
	f.seedBoard()
	for _, id := range []string{"sfold-a", "sfold-b"} {
		createLayoutFolder(ctx, t, db, scope, id, id)
	}
	for id, folder := range map[string]string{"parent": "sfold-a", "new": "sfold-b"} {
		if err := db.MoveSession(ctx, scope, id, folder); err != nil {
			t.Fatal(err)
		}
	}
	f.fallback = &catalogPageProbe{SessionRepo: db.SessionRepo}
	f.rows = sessionrows.New(db.SessionRowsTracker(), db, f.fallback, db.now)
	if err := f.rows.Warm(ctx); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *pageContract) exec(statement string, args ...any) {
	f.t.Helper()
	if _, err := f.db.DB().ExecContext(f.t.Context(), statement, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *pageContract) seedHierarchy() {
	f.t.Helper()
	for _, edge := range []struct{ id, parent, root, kind string }{
		{"child", "parent", "parent", "provenance"}, {"sub", "child", "parent", "spawn"},
		{"thread", f.main, f.main, "provenance"}, {"continued", "gone", f.main, "continue"},
		{"fork", "thread", f.main, "fork"}, {"side-child", "deleted-side", "parent", "provenance"},
		{"worker", "old", "old", "provenance"}, {"middle", "old", "old", "continue"},
		{"new", "middle", "old", "continue"}, {"job-child", "job", "job", "spawn"},
	} {
		f.exec(`UPDATE sessions SET parent_session_id=?,root_session_id=?,lineage_kind=?,spawn_depth=1,
 origin_agent_name=CASE WHEN ? IN ('fork','continue') THEN 'coder' ELSE '' END WHERE id=?`,
			edge.parent, edge.root, edge.kind, edge.kind, edge.id)
	}
	f.exec(`UPDATE sessions SET spawn_role='subagent' WHERE id='sub';
 UPDATE sessions SET spawn_role='subagent',lineage_kind='spawn',root_session_id=id,spawn_depth=1,
 started_by_kind='computer',started_by_computer_id='source',started_by_session_id='other-parent' WHERE id='remote-sub';
 INSERT INTO session_replacements VALUES ('old','middle'),('middle','new');
 UPDATE sessions SET initiator_kind='automation',initiator_id='gone-job',session_type='system' WHERE id IN ('job','job-child');
 INSERT INTO automation_runs(id,job_id,session_id,status) VALUES ('run','gone-job','job','completed');
 UPDATE sessions SET pinned_at=created_at,pin_position=4 WHERE id IN ('parent','new');
 UPDATE sessions SET pinned_at=created_at,pin_position=1 WHERE id IN ('child','continued')`)
	f.exec("UPDATE sessions SET pinned_at=created_at,pin_position=0 WHERE id=?", f.main)
	for _, receipt := range []struct{ parent, id, kind string }{
		{"thread", "gone", "continue"}, {"parent", "deleted-side", "side"},
	} {
		f.exec(`INSERT INTO session_derivations(workspace_id,idempotency_key,profile_id,request_fingerprint,
 source_session_id,child_session_id,kind,outcome_json,created_at,child_deleted_at)
 VALUES(?,?,?,'hash',?,?,?,'{}','2026-12-10T00:00:00Z','2026-12-11T00:00:00Z')`,
			f.scope.WorkspaceID, receipt.id, f.scope.ProfileID, receipt.parent, receipt.id, receipt.kind)
	}
}

func (f *pageContract) seedBoard() {
	f.t.Helper()
	f.exec(`INSERT INTO worktrees(id,profile_id,workspace_id,name,branch,path,state,origin,created_at,updated_at)
 SELECT 'wt',profile_id,workspace_id,'review','base','/review','ready','manual',created_at,updated_at
 FROM sessions WHERE id='review';
 INSERT INTO worktree_status(worktree_id,branch,detached) VALUES ('wt','review',0);
 UPDATE sessions SET worktree_id='wt' WHERE id='review';
 UPDATE sessions SET branch='review',state='active' WHERE id='queued';
 INSERT INTO session_input_queue(id,session_id,status,mode,text,origin_class,enqueued_at,updated_at)
 SELECT 'input',id,'queued','queue','message','agent',created_at,updated_at FROM sessions WHERE id='queued';
 INSERT INTO forge_pull_requests(workspace_id,repo_key,branch,pr_number,pr_state)
 SELECT workspace_id,'repo','review',5,'open' FROM sessions WHERE id='review';
 INSERT INTO session_work_links(session_id,workspace_id,repo_key,branch,pr_number,provenance)
 SELECT id,workspace_id,'repo','review',5,'user' FROM sessions WHERE id='linked'`)
}

func (f *pageContract) page(q store.SessionCatalogPageQuery) store.SessionCatalogPage {
	f.t.Helper()
	ctx := f.t.Context()
	want, err := f.db.PageSessions(ctx, q)
	if err != nil {
		f.t.Fatalf("SQL query %+v: %v", q, err)
	}
	got, err := f.rows.PageSessions(ctx, q)
	if err != nil || !reflect.DeepEqual(got, want) || f.fallback.pages != 0 {
		f.t.Fatalf("query %+v: memory %v (%d/%d/%d), SQL %v (%d/%d/%d), fallbacks %d, error %v",
			q, sessionIDsFromInfos(got.Sessions), got.Total, got.Working, got.NeedsYou,
			sessionIDsFromInfos(want.Sessions), want.Total, want.Working, want.NeedsYou, f.fallback.pages, err)
	}
	return got
}

func (f *pageContract) ancestors(q store.SessionCatalogPageQuery) {
	f.t.Helper()
	ctx := f.t.Context()
	ids := []string{
		"child",
		"old",
		"middle",
		"new",
		"side-child",
		"parent",
		"missing",
		"other-profile",
		"continued",
		"parent",
		f.main,
	}
	want, err := f.db.SessionCatalogAncestors(ctx, q, ids)
	if err != nil {
		f.t.Fatal(err)
	}
	got, err := f.rows.SessionCatalogAncestors(ctx, q, ids)
	if err != nil || !reflect.DeepEqual(got, want) || f.fallback.ancestors != 0 {
		f.t.Fatalf("ancestors for %+v: memory %v SQL %v fallback %d error %v", q, sessionIDsFromInfos(got),
			sessionIDsFromInfos(want), f.fallback.ancestors, err)
	}
}

func (f *pageContract) walk(sort string) {
	f.t.Helper()
	q := f.query
	q.Sort = sort
	if sort == "pinned" {
		q.Pinned = store.SessionPinnedOnly
	} else {
		f.ancestors(q)
	}
	full := f.page(q)
	q.Limit = 3
	if sort == "pinned" {
		q.Limit = 1
	}
	var walked []string
	for {
		page := f.page(q)
		if len(page.Sessions) == 0 {
			break
		}
		walked = append(walked, sessionIDsFromInfos(page.Sessions)...)
		if len(walked) > len(full.Sessions) {
			f.t.Fatalf("%s repeated a page: %v", sort, walked)
		}
		q.After = f.cursor(q, &page.Sessions[len(page.Sessions)-1])
		q.SkipTotal = !q.SkipTotal
	}
	if want := sessionIDsFromInfos(full.Sessions); !slices.Equal(walked, want) {
		f.t.Fatalf("%s walk %v, want %v", sort, walked, want)
	}
}

func (f *pageContract) cursor(q store.SessionCatalogPageQuery, row *store.SessionInfo) *store.SessionCatalogPosition {
	f.t.Helper()
	at := row.UpdatedAt
	p := &store.SessionCatalogPosition{ID: row.ID, CreatedAt: row.CreatedAt, PrimaryAt: at, SecondaryAt: at}
	if q.Sort == "pinned" {
		p.PinPosition, p.PinRootID = new(row.PinScope.Position), row.PinScope.RootID
		return p
	}
	source, args, err := sessionCatalogPageSource(q)
	if err != nil {
		f.t.Fatal(err)
	}
	var name, activity string
	var rank, folder, position int
	// Use the SQL keys as independent cursor inputs for both readers.
	statement := "SELECT " + sessionCatalogNameExpression + ", " + catalogPageActivity(q) + ", " +
		catalogPageRank(q) + ", " + sessionCatalogManualFolderRankExpression + ", " +
		sessionCatalogManualPositionExpression + " FROM " + source + " WHERE id=?"
	if err := f.db.ReadDB().QueryRowContext(f.t.Context(), statement, append(args, row.ID)...).
		Scan(&name, &activity, &rank, &folder, &position); err != nil {
		f.t.Fatal(err)
	}
	switch q.Sort {
	case "name":
		p.Name = &name
	case "manual":
		p.ManualFolderRank, p.ManualPosition = &folder, &position
	case "last_activity":
		p.PrimaryAt, err = store.ParseTimestamp(activity)
		if err != nil {
			f.t.Fatal(err)
		}
	case "navigator", "attention":
		if q.Sort == "navigator" {
			p.NavigatorBand = &rank
		} else {
			p.AttentionRank = store.SessionCatalogAttentionRank(rank)
		}
		if a := row.Attention; a != nil && a.AttentionChangedAt != nil {
			p.PrimaryAt = *a.AttentionChangedAt
		}
	}
	return p
}

func TestSessionRowsPageContract(t *testing.T) {
	t.Parallel()
	t.Run("Should match all SQL keys across the complete page walk", func(t *testing.T) {
		t.Parallel()
		f := newPageContract(t)
		for _, sort := range []string{"recent", "created", "name", "manual", "pinned", "last_activity", "navigator", "attention"} {
			f.walk(sort)
		}
	})
	t.Run("Should match SQL for filters and generated combinations", func(t *testing.T) {
		t.Parallel()
		f := newPageContract(t)
		f.filterCases()
		rng := rand.New(rand.NewPCG(23, 764)) // #nosec G404 -- reproducible query fixture.
		for range 500 {
			q := f.generated(rng)
			f.page(q)
		}
	})
	t.Run("Should recompute family and folder facts after a commit", func(t *testing.T) {
		t.Parallel()
		f := newPageContract(t)
		f.mutations()
	})
	t.Run("Should carry a twice-replaced child under the outer pin", func(t *testing.T) {
		t.Parallel()
		f := newPageContract(t)
		f.exec(`UPDATE sessions SET parent_session_id='parent', root_session_id='parent',
 lineage_kind='provenance', spawn_depth=1 WHERE id='old';
 UPDATE sessions SET root_session_id='parent', spawn_depth=2 WHERE id IN ('middle','new','worker')`)
		q := f.query
		q.Sort, q.Pinned, q.Limit = "pinned", store.SessionPinnedOnly, 1
		first := f.page(q)
		if first.Total != 2 || len(first.Sessions) == 0 || first.Sessions[0].ID != f.main {
			t.Fatalf("unexpected pin roots %v", first.PinnedRootIDs)
		}
		q.After = f.cursor(q, &first.Sessions[len(first.Sessions)-1])
		next := f.page(q)
		ids := sessionIDsFromInfos(next.Sessions)
		if !slices.Contains(ids, "new") || !slices.Contains(ids, "worker") ||
			slices.Contains(ids, "old") || slices.Contains(ids, "middle") {
			t.Fatalf("unexpected replacement members %v", ids)
		}
		for i := range next.Sessions {
			row := &next.Sessions[i]
			if row.PinScope == nil || row.PinScope.RootID != "parent" {
				t.Fatalf("pin of %s = %+v", row.ID, row.PinScope)
			}
		}
	})
	t.Run("Should preserve a run link when the automation root is gone", func(t *testing.T) {
		t.Parallel()
		f := newPageContract(t)
		f.exec("DELETE FROM sessions WHERE id='job'")
		q := f.query
		q.ExcludeAutomation = true
		if ids := sessionIDsFromInfos(f.page(q).Sessions); slices.Contains(ids, "job-child") {
			t.Fatalf("unprompted run child is visible: %v", ids)
		}
		f.exec("DELETE FROM automation_runs WHERE id='run'")
		if ids := sessionIDsFromInfos(f.page(q).Sessions); !slices.Contains(ids, "job-child") {
			t.Fatalf("orphan is hidden after the run link was removed: %v", ids)
		}
	})
	t.Run("Should expire Later at the same instant on SQL and memory reads", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, scope := openSessionLayoutTestDB(t, "return")
		registerLayoutSession(ctx, t, db, scope.WorkspaceID, "later")
		deadline := time.Date(2026, 12, 29, 15, 0, 0, 0, time.UTC)
		now := deadline.Add(-time.Nanosecond)
		db.now = func() time.Time { return now }
		if _, err := db.ParkSession(ctx, store.SessionLaterPark{
			WorkspaceID: scope.WorkspaceID, SessionID: "later", ReturnAt: &deadline,
		}); err != nil {
			t.Fatal(err)
		}
		f := newSavedCatalog(t, db, scope.WorkspaceID)
		f.q.Later = store.SessionLaterOnly
		if page := f.equal(t); page.Total != 1 || len(page.Sessions) != 1 ||
			page.Sessions[0].ID != "later" || page.Sessions[0].LaterState() == nil {
			t.Fatalf("Later shelf before the deadline = %+v", page)
		}
		f.q.Later = store.SessionLaterExclude
		if page := f.equal(t); page.Total != 0 {
			t.Fatal("session appeared before the deadline")
		}
		now = deadline
		page := f.equal(t)
		if page.Total != 1 || len(page.Sessions) != 1 || page.Sessions[0].LaterState() != nil || f.loader.loads != 1 {
			t.Fatalf("page at the deadline %+v, loads %d", page, f.loader.loads)
		}
		f.q.Later = store.SessionLaterOnly
		if page := f.equal(t); page.Total != 0 || len(page.Sessions) != 0 || f.loader.loads != 1 {
			t.Fatalf("Later shelf at the deadline = %+v, loads %d", page, f.loader.loads)
		}
		later, _, err := db.SessionLaterState(ctx, scope.WorkspaceID, "later")
		if err != nil || later == nil {
			t.Fatalf("the read changed the durable park: later=%+v error=%v", later, err)
		}
	})
	t.Run("Should delegate only unsupported query shapes after the warm read", func(t *testing.T) {
		t.Parallel()
		f := newPageContract(t)
		for i := range 3 {
			q := f.query
			switch i {
			case 0:
				q.Search = "parent"
			case 1:
				q.Labels = &store.LabelQuery{Include: true, View: "rows"}
			case 2:
				q.AnnotationFilter = &store.SessionAnnotationFilter{Namespace: "example"}
			}
			beforePages, beforeAncestors := f.fallback.pages, f.fallback.ancestors
			if _, err := f.rows.PageSessions(t.Context(), q); err != nil {
				t.Fatal(err)
			}
			if _, err := f.rows.SessionCatalogAncestors(t.Context(), q, []string{"parent"}); err != nil {
				t.Fatal(err)
			}
			if f.rows.Supports(q) || f.fallback.pages != beforePages+1 || f.fallback.ancestors != beforeAncestors+1 {
				t.Fatalf("SQL fallback counts for %+v: %+v", q, f.fallback)
			}
		}
	})
}

func (f *pageContract) filterCases() {
	f.t.Helper()
	for _, narrow := range []func(*store.SessionCatalogPageQuery){
		func(q *store.SessionCatalogPageQuery) { q.WorktreeID = "wt" },
		func(q *store.SessionCatalogPageQuery) { q.State = "active" },
		func(q *store.SessionCatalogPageQuery) { q.SessionType = "system"; q.ExcludeVerdictOnly = true },
		func(q *store.SessionCatalogPageQuery) { q.AgentName = "second" },
		func(q *store.SessionCatalogPageQuery) { q.ParentSessionID = "parent" },
		func(q *store.SessionCatalogPageQuery) { q.RootSessionID = "parent" },
		func(q *store.SessionCatalogPageQuery) { q.ExcludeRootSessionID = "parent" },
		func(q *store.SessionCatalogPageQuery) { q.LineageKind = store.LineageKindContinue },
		func(q *store.SessionCatalogPageQuery) { q.Archive = store.SessionArchiveOnly },
		func(q *store.SessionCatalogPageQuery) { q.Later = store.SessionLaterOnly },
		func(q *store.SessionCatalogPageQuery) { q.Pinned = store.SessionPinnedExclude },
		func(q *store.SessionCatalogPageQuery) { q.Resumable = true },
		func(q *store.SessionCatalogPageQuery) { q.Subagents = "only" },
		func(q *store.SessionCatalogPageQuery) { q.Subagents = "exclude" },
		func(q *store.SessionCatalogPageQuery) { q.HideChildren = true },
		func(q *store.SessionCatalogPageQuery) { q.ExcludeAutomation = true },
		func(q *store.SessionCatalogPageQuery) { q.ExcludeFinishedAutomation = true },
		func(q *store.SessionCatalogPageQuery) { q.AttentionOnly = true },
		func(q *store.SessionCatalogPageQuery) { q.Badges = []string{"waiting", "done", "running"} },
		func(q *store.SessionCatalogPageQuery) {
			q.ExcludeIDs = []string{" child ", "child", "parent"}
			q.ExcludeSessionTypes = []string{"SYSTEM"}
			q.ExcludeSpawnRoles = []string{" SUBAGENT "}
		},
		func(q *store.SessionCatalogPageQuery) {
			q.Facets = &store.SessionListFacets{Kinds: []string{store.SessionKindAlwaysOn}}
		},
		func(q *store.SessionCatalogPageQuery) {
			q.Facets = &store.SessionListFacets{Kinds: []string{store.SessionKindRoot, store.SessionKindChild}}
			q.ExcludeIDs = []string{f.main, "missing"}
		},
		func(q *store.SessionCatalogPageQuery) {
			q.Facets = &store.SessionListFacets{Agents: []string{"coder"}, AgentsMatch: store.SessionFacetIsNot}
		},
		func(q *store.SessionCatalogPageQuery) {
			q.Facets = &store.SessionListFacets{Models: []string{"codex/a", "claude/*"}}
		},
		func(q *store.SessionCatalogPageQuery) {
			q.WorkspaceID = ""
			q.ReadScope = store.ReadScope{AllProfiles: true}
			q.WorkspaceIDs = []string{workspaceaccess.UserSelector, f.scope.WorkspaceID}
		},
		func(q *store.SessionCatalogPageQuery) {
			q.WorkspaceID = ""
			q.WorkspaceIDs = []string{workspaceaccess.UserSelector}
			q.Facets = &store.SessionListFacets{WorkspaceMatch: store.SessionFacetIsNot, WorkspaceScopeIDs: []string{f.scope.WorkspaceID}}
		},
		func(q *store.SessionCatalogPageQuery) {
			q.Folder = "sfold-a"
			q.ExcludeIDs = []string{"parent", "child", "worker", "sub"}
		},
		func(q *store.SessionCatalogPageQuery) {
			q.Folder = store.SessionCatalogRootFolder
			q.ExcludeIDs = []string{"parent", "child", "worker", "sub"}
		},
	} {
		q := f.query
		narrow(&q)
		f.page(q)
		f.ancestors(q)
	}
	for _, column := range []string{
		store.SessionBoardNeedsYou, store.SessionBoardWorking, store.SessionBoardWaiting,
		store.SessionBoardInReview, store.SessionBoardDone,
	} {
		q := f.query
		q.Columns = []string{column}
		if f.page(q).Total == 0 {
			f.t.Fatalf("fixture lacks a %s row", column)
		}
		q.DefaultBranches = map[string][]string{f.scope.WorkspaceID: {"main", "review"}}
		f.page(q)
	}
	for _, mode := range []store.SessionInstanceThreads{
		store.SessionInstanceThreadsInclude, store.SessionInstanceThreadsExclude, store.SessionInstanceThreadsOnly,
	} {
		q := f.query
		q.Facets = &store.SessionListFacets{InstanceThreads: mode, InstanceThreadMainIDs: []string{f.main}}
		ids := sessionIDsFromInfos(f.page(q).Sessions)
		if slices.Contains(ids, "continued") != (mode != store.SessionInstanceThreadsExclude) ||
			slices.Contains(ids, "fork") != (mode != store.SessionInstanceThreadsOnly) {
			f.t.Fatalf("thread mode %q returned %v", mode, ids)
		}
		f.ancestors(q)
	}
}

func (f *pageContract) generated(rng *rand.Rand) store.SessionCatalogPageQuery {
	f.t.Helper()
	q := f.query
	sorts := []string{"recent", "created", "name", "manual", "last_activity", "navigator", "attention", "pinned"}
	q.Sort = sorts[rng.IntN(len(sorts))]
	q.SkipTotal = rng.IntN(2) == 1
	q.Limit = rng.IntN(10) + 1
	q.HideChildren = rng.IntN(4) == 1
	q.ExcludeAutomation = rng.IntN(4) == 1
	q.Archive = []store.SessionArchiveFilter{"", "exclude", "only", "include"}[rng.IntN(4)]
	q.Later = []store.SessionLaterFilter{"", "exclude", "include"}[rng.IntN(3)]
	q.Pinned = []store.SessionPinnedFilter{"", "exclude", "include"}[rng.IntN(3)]
	if q.Sort == "pinned" {
		q.Pinned = store.SessionPinnedOnly
	}
	q.Subagents = []string{"", "exclude", "include"}[rng.IntN(3)]
	switch rng.IntN(6) {
	case 0:
		q.Folder = []string{"sfold-a", "sfold-b", store.SessionCatalogRootFolder}[rng.IntN(3)]
	case 1:
		q.ReadScope = store.ReadScope{AllProfiles: true}
		q.WorkspaceID = ""
	case 2:
		q.Facets = &store.SessionListFacets{
			Kinds:     []string{store.SessionKindSubagent},
			KindMatch: store.SessionFacetIsNot,
		}
	case 3:
		q.Facets = &store.SessionListFacets{Models: []string{"codex/*"}, ModelMatch: store.SessionFacetIsNot}
	case 4:
		q.Facets = &store.SessionListFacets{
			InstanceThreads:       store.SessionInstanceThreadsExclude,
			InstanceThreadMainIDs: []string{f.main},
		}
	}
	if rng.IntN(3) == 0 {
		columns := []string{"needs_you", "working", "waiting", "in_review", "done"}
		q.Columns = []string{columns[rng.IntN(len(columns))]}
	}
	if rng.IntN(3) == 0 {
		q.InstanceSignals = nil
	}
	if rng.IntN(2) == 0 {
		q.ExcludeIDs = []string{f.main, "parent", "review", "child"}
	}
	return q
}

func (f *pageContract) mutations() {
	f.t.Helper()
	ctx := f.t.Context()
	q := f.query
	pins := q
	pins.Pinned, pins.Sort = store.SessionPinnedOnly, "pinned"
	pinned := f.page(pins)
	ids := sessionIDsFromInfos(pinned.Sessions)
	if pinned.Total != 3 || !slices.Contains(ids, "worker") || !slices.Contains(ids, "continued") {
		f.t.Fatalf("pins %v, roots %v", ids, pinned.PinnedRootIDs)
	}
	pinned.Sessions[0].PinScope.RootID = "changed"
	pinned.Sessions[0].Lineage.RootSessionID = "changed"
	f.page(pins)
	q.ExcludeAutomation = true
	before := f.page(q)
	for _, id := range []string{"old", "middle", "job", "job-child", "side-child", "move", "triage"} {
		if slices.Contains(sessionIDsFromInfos(before.Sessions), id) {
			f.t.Fatalf("unexpected row %s", id)
		}
	}
	want, err := f.db.SessionCatalogFacets(ctx, q)
	if err != nil {
		f.t.Fatal(err)
	}
	got, err := f.rows.SessionCatalogFacets(ctx, q)
	if err != nil || !reflect.DeepEqual(got, want) || f.fallback.facets != 0 || got.Facets.All != before.Total {
		f.t.Fatalf("facets %+v want %+v fallback %d error %v", got, want, f.fallback.facets, err)
	}
	f.exec(`INSERT INTO session_prompt_admissions(id,workspace_id,session_id,message_id,idempotency_key,operation,
 fingerprint_version,request_fingerprint,state,turn_id,event_id,created_at,updated_at,human_ingress)
 VALUES('admission',?,'job-child','message','key','prompt','v1','hash','completed','turn','event',
 '2026-12-21T00:00:00Z','2026-12-21T00:00:00Z',1)`, f.scope.WorkspaceID)
	if after := f.page(q); after.Total != before.Total+2 {
		f.t.Fatalf("prompted family changed the total from %d to %d", before.Total, after.Total)
	}
	q.Sort = "manual"
	first := f.page(q)
	if _, err := f.db.ReorderSessionFolders(ctx, f.scope, []string{"sfold-a", "sfold-b"}); err != nil {
		f.t.Fatal(err)
	}
	second := f.page(q)
	if first.Sessions[0].ID != "new" || second.Sessions[0].ID != "parent" {
		f.t.Fatalf(
			"folder order changed from %v to %v",
			sessionIDsFromInfos(first.Sessions),
			sessionIDsFromInfos(second.Sessions),
		)
	}
}
