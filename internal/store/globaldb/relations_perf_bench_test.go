package globaldb

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/compozy/compozy/internal/store"
)

// BenchmarkRuntimeRelations runs unchanged on both revisions. Each linked
// root has two eight-level branches. Every descendant has an open work link,
// and the odd branch also has dispatchable input.
func BenchmarkRuntimeRelations(b *testing.B) {
	ctx := b.Context()
	db, err := OpenGlobalDB(ctx, filepath.Join(b.TempDir(), GlobalDatabaseName))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := db.Close(context.WithoutCancel(ctx)); err != nil {
			b.Error(err)
		}
	})
	if _, err := db.db.ExecContext(ctx, runtimeRelationsSeed); err != nil {
		b.Fatal(err)
	}
	for _, size := range []int{1, 10, 50} {
		for _, kind := range []string{"Unrelated", "Linked", "Annotated"} {
			b.Run(fmt.Sprintf("%s/%d", kind, size), func(b *testing.B) {
				q := store.SessionCatalogRelationsQuery{
					ReadScope:       store.ReadScope{ProfileID: store.DefaultProfileID},
					WorkspaceID:     "ws-rel",
					RepositoryKeys:  map[string]string{"ws-rel": "example.org/org/repo"},
					DefaultBranches: map[string][]string{"ws-rel": {"main"}},
					ActiveColumns:   make(map[string]string),
				}
				for i := range size {
					id := fmt.Sprintf("tree-%d-0", i)
					if kind == "Unrelated" {
						id = fmt.Sprintf("leaf-%d", i)
					}
					q.SessionIDs = append(q.SessionIDs, id)
					if kind == "Annotated" {
						q.AnnotatedRootIDs = append(q.AnnotatedRootIDs, id)
						live := fmt.Sprintf("tree-%d-1", i)
						q.ActiveIDs = append(q.ActiveIDs, live)
						q.ActiveColumns[live] = store.SessionBoardNeedsYou
					}
				}
				want := store.SessionBoardCounts{Working: 1, InReview: 1}
				switch kind {
				case "Unrelated":
					want = store.SessionBoardCounts{}
				case "Annotated":
					want.Working = 0
				}
				b.ReportAllocs()
				for b.Loop() {
					result, err := db.SessionCatalogRelations(b.Context(), q)
					if err != nil {
						b.Fatal(err)
					}
					for _, id := range q.SessionIDs {
						if got := result.Children[id]; got != want {
							b.Fatalf("%s children = %+v, want %+v", id, got, want)
						}
						if kind == "Annotated" {
							total := store.SessionBoardCounts{Working: 7, InReview: 8, NeedsYou: 1}
							if got := result.Annotated[id]; got != total {
								b.Fatalf("%s annotated = %+v, want %+v", id, got, total)
							}
						}
					}
				}
			})
		}
	}
}

const runtimeRelationsSeed = `
INSERT INTO workspaces(id,root_dir,name,created_at,updated_at)
VALUES ('ws-rel','/relations','Relations','2026-11-01T00:00:00Z','2026-11-01T00:00:00Z');
WITH RECURSIVE noise(i) AS (SELECT 0 UNION ALL SELECT i+1 FROM noise WHERE i<1999)
INSERT INTO sessions(id,profile_id,workspace_id,agent_name,provider,state,created_at,updated_at,archived_at)
SELECT printf('leaf-%d',i),'00000000000000000000000000','ws-rel','coder','codex',
 CASE WHEN i>=1000 THEN 'stopped' ELSE 'active' END,
 '2026-11-01T00:00:00Z','2026-11-01T00:00:00Z',CASE WHEN i>=1000 THEN '2026-11-02T00:00:00Z' END FROM noise;
WITH RECURSIVE roots(r) AS (SELECT 0 UNION ALL SELECT r+1 FROM roots WHERE r<49),
 nodes(n) AS (SELECT 0 UNION ALL SELECT n+1 FROM nodes WHERE n<16)
INSERT INTO sessions(id,profile_id,workspace_id,agent_name,provider,state,created_at,updated_at,
 parent_session_id,lineage_kind,annotation_namespace,annotation_key,annotation_kind,annotation_name)
SELECT printf('tree-%d-%d',r,n),'00000000000000000000000000','ws-rel','coder','codex','active',
 '2026-11-01T00:00:00Z','2026-11-01T00:00:00Z',
 CASE WHEN n>0 THEN printf('tree-%d-%d',r,max(0,n-2)) END,CASE WHEN n>0 THEN 'spawn' ELSE '' END,
 'bench',printf('group-%d',r),'task',printf('member-%d',n) FROM roots CROSS JOIN nodes;
INSERT INTO forge_pull_requests(workspace_id,repo_key,branch,pr_state)
VALUES ('ws-rel','example.org/org/repo','topic','open');
INSERT INTO session_work_links(session_id,workspace_id,repo_key,branch,provenance)
SELECT id,workspace_id,'example.org/org/repo','topic','agent' FROM sessions WHERE parent_session_id IS NOT NULL;
INSERT INTO session_input_queue(id,session_id,status,mode,text,enqueued_at,updated_at,dispatchable)
SELECT 'queue-'||id,id,'queued','queue','next',created_at,updated_at,1 FROM sessions
WHERE parent_session_id IS NOT NULL AND substr(id,-1) IN ('1','3','5','7','9');`
