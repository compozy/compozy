//go:build integration

package globaldb

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"maps"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessionrows"
)

type catalogStatement struct {
	sql  string
	args []any
}

type catalogConnector struct {
	driver.Connector
	statements []catalogStatement
}

func (c *catalogConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &catalogConn{Conn: conn, owner: c}, nil
}

type catalogConn struct {
	driver.Conn
	owner *catalogConnector
}

func (c *catalogConn) BeginTx(ctx context.Context, options driver.TxOptions) (driver.Tx, error) {
	return c.Conn.(driver.ConnBeginTx).BeginTx(ctx, options)
}

func (c *catalogConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	statement := catalogStatement{sql: query, args: make([]any, len(args))}
	for i, arg := range args {
		statement.args[i] = arg.Value
	}
	c.owner.statements = append(c.owner.statements, statement)
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
}

func recordingCatalogReader(t *testing.T, db *GlobalDB) (*SessionRepo, *catalogConnector) {
	t.Helper()
	connector, err := store.NewSQLiteConnector(db.Path())
	if err != nil {
		t.Fatal(err)
	}
	log := &catalogConnector{Connector: connector}
	reader := sql.OpenDB(log)
	reader.SetMaxOpenConns(1)
	t.Cleanup(func() {
		if err := reader.Close(); err != nil {
			t.Error(err)
		}
	})
	repo := &SessionRepo{repoBase: newRepoBase(db.db, reader, db.now, &db.closed)}
	return repo, log
}

func TestSessionRowDependencies(t *testing.T) {
	t.Parallel()
	t.Run("Should track every source of the SQL readers and of both snapshot queries", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		repo, log := recordingCatalogReader(t, db)
		captureCatalogReaders(t, repo)
		checkCatalogTables(t, db, log.statements)
		log.statements = nil
		for _, change := range []sessionrows.Change{{All: true}, {SessionIDs: []string{"session"}, WorktreeIDs: []string{"tree"}}} {
			if _, err := repo.LoadSessionRows(
				t.Context(),
				func() (sessionrows.Change, bool) { return change, true },
			); err != nil {
				t.Fatal(err)
			}
		}
		checkCatalogTables(t, db, log.statements)
	})
	t.Run("Should count all sessions before either loader projects an oversized catalog", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		workspace := registerSessionForGlobalTests(t, db, "visible")
		ctx := t.Context()
		repo, log := recordingCatalogReader(t, db)
		// The workspace contains only one row. The memory limit includes the other scopes.
		const bulk = `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < ?)
 INSERT INTO sessions(id,profile_id,scope,workspace_id,agent_name,state,created_at,updated_at)
 SELECT printf('other-%d',i),?,'global','','coder','stopped','2026-12-28T00:00:00Z','2026-12-28T00:00:00Z' FROM n`
		if _, err := db.db.ExecContext(ctx, bulk, 49_999, store.DefaultProfileID); err != nil {
			t.Fatal(err)
		}
		delta := sessionrows.Change{SessionIDs: []string{"visible"}}
		result, err := repo.LoadSessionRows(ctx, func() (sessionrows.Change, bool) { return delta, true })
		if err != nil || result.OverLimit || len(result.Sessions) != 1 || result.Sessions[0].ID != "visible" {
			t.Fatalf("50,000 rows: overflow=%t loaded=%d err=%v", result.OverLimit, len(result.Sessions), err)
		}
		registerLayoutSession(ctx, t, db, workspace, "extra")
		for _, change := range []sessionrows.Change{delta, {All: true}} {
			log.statements = nil
			rows, err := repo.LoadSessionRows(ctx, func() (sessionrows.Change, bool) { return change, true })
			if err != nil || !rows.OverLimit || len(rows.Sessions) != 0 || len(log.statements) != 1 {
				t.Fatalf("50,001 rows: all=%t overflow=%t loaded=%d statements=%d err=%v", change.All,
					rows.OverLimit, len(rows.Sessions), len(log.statements), err)
			}
		}
		f := newSavedCatalog(t, db, workspace)
		if f.reads.Supports(f.q) {
			t.Fatal("an oversized catalog advertised memory support")
		}
		page, err := f.reads.PageSessions(ctx, f.q)
		if err != nil || page.Total != 2 || f.probe.pages != 1 {
			t.Fatalf("SQL page=%+v calls=%d err=%v", page, f.probe.pages, err)
		}
		facets, err := f.reads.SessionCatalogFacets(ctx, f.q)
		if err != nil || facets.Facets.All != 2 || f.probe.facets != 1 {
			t.Fatalf("SQL facets=%+v calls=%d err=%v", facets, f.probe.facets, err)
		}
		parents, err := f.reads.SessionCatalogAncestors(ctx, f.q, []string{"visible"})
		if err != nil || len(parents) != 1 || parents[0].ID != "visible" || f.probe.ancestors != 1 ||
			f.loader.loads != 1 {
			t.Fatalf("SQL ancestors=%+v calls=%d loads=%d err=%v", parents, f.probe.ancestors, f.loader.loads, err)
		}
	})
}

func captureCatalogReaders(t *testing.T, repo *SessionRepo) {
	t.Helper()
	ctx := t.Context()
	base := store.SessionCatalogPageQuery{
		ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID}, WorkspaceID: "ws", Limit: 2,
	}
	queries := []store.SessionCatalogPageQuery{}
	for _, sort := range []string{"recent", "created", "name", "manual", "last_activity", "navigator", "attention", "pinned"} {
		q := base
		q.Sort = sort
		if sort == "pinned" {
			q.Pinned = store.SessionPinnedOnly
		}
		queries = append(queries, q)
		capturePageVariants(t, repo, q)
	}
	base.Sort = "recent"
	base.ExcludeIDs = []string{"live"}
	base.ExcludeAutomation, base.ExcludeFinishedAutomation, base.ExcludeVerdictOnly = true, true, true
	base.Folder = store.SessionCatalogRootFolder
	base.Facets = &store.SessionListFacets{
		Kinds:                 []string{store.SessionKindRoot},
		InstanceThreads:       store.SessionInstanceThreadsExclude,
		InstanceThreadMainIDs: []string{"main"},
	}
	base.Overlay = &store.SessionCatalogOverlay{FacetIDs: []string{"live"}}
	base.Columns = []string{store.SessionBoardInReview}
	base.InstanceSignals = store.SessionInstanceSignals{"main": {Column: store.SessionBoardWorking}}
	base.RepositoryKeys = map[string]string{"ws": "repo"}
	queries = append(queries, base)
	base.RepositoryKeys = map[string]string{"ws": "repo", "second": "other"}
	base.DefaultBranches = map[string][]string{"ws": {"main"}}
	queries = append(queries, base)
	base.Overlay = &store.SessionCatalogOverlay{WorkingSignals: base.InstanceSignals}
	queries = append(queries, base)
	for _, q := range queries {
		if _, err := repo.PageSessions(ctx, q); err != nil {
			t.Fatalf("page %s: %v", q.Sort, err)
		}
		if _, err := repo.SessionCatalogFacets(ctx, q); err != nil {
			t.Fatalf("facets %s: %v", q.Sort, err)
		}
		if q.Sort != "pinned" {
			if _, err := repo.SessionCatalogAncestors(ctx, q, []string{"parent"}); err != nil {
				t.Fatalf("ancestors %s: %v", q.Sort, err)
			}
		}
	}
}

func capturePageVariants(t *testing.T, repo *SessionRepo, q store.SessionCatalogPageQuery) {
	t.Helper()
	at := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	cursor := &store.SessionCatalogPosition{
		ID: "anchor", PrimaryAt: at, SecondaryAt: at, CreatedAt: at,
		Name: new("anchor"), NavigatorBand: new(1), AttentionRank: store.SessionCatalogAttentionRankFinished,
		ManualFolderRank: new(0), ManualPosition: new(0), PinPosition: new(0), PinRootID: "anchor",
	}
	for _, variant := range []struct {
		archive   store.SessionArchiveFilter
		after     *store.SessionCatalogPosition
		skipTotal bool
	}{
		{store.SessionArchiveExclude, nil, true},
		{store.SessionArchiveInclude, cursor, false},
		{store.SessionArchiveOnly, cursor, true},
	} {
		q.Archive, q.After, q.SkipTotal = variant.archive, variant.after, variant.skipTotal
		if _, err := repo.PageSessions(t.Context(), q); err != nil {
			t.Fatalf(
				"page %s archive=%s cursor=%t skipTotal=%t: %v",
				q.Sort,
				q.Archive,
				q.After != nil,
				q.SkipTotal,
				err,
			)
		}
	}
}

func checkCatalogTables(t *testing.T, db *GlobalDB, statements []catalogStatement) {
	t.Helper()
	rows, err := db.readDB.QueryContext(t.Context(), `SELECT rootpage,tbl_name FROM sqlite_schema
 WHERE type IN ('table','index') AND rootpage>0`)
	if err != nil {
		t.Fatal(err)
	}
	roots := map[int]string{}
	for rows.Next() {
		var root int
		var name string
		if err := rows.Scan(&root, &name); err != nil {
			t.Fatal(err)
		}
		roots[root] = name
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	tables := map[string]bool{}
	for _, statement := range statements {
		plan, err := db.readDB.QueryContext(t.Context(), "EXPLAIN "+statement.sql, statement.args...)
		if err != nil {
			t.Fatal(err)
		}
		for plan.Next() {
			var op string
			var p2, p3 int
			var discard any
			if err := plan.Scan(&discard, &op, &discard, &p2, &p3, &discard, &discard, &discard); err != nil {
				t.Fatal(err)
			}
			if (op == "OpenRead" || op == "ReopenIdx") && p3 == 0 && p2 > 1 {
				name, ok := roots[p2]
				if !ok {
					t.Fatalf("unknown root page %d", p2)
				}
				tables[name] = true
			}
		}
		if err := plan.Close(); err != nil {
			t.Fatal(err)
		}
		if err := plan.Err(); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := slices.Sorted(maps.Keys(tables)), sessionrows.SourceTables(); !slices.Equal(got, want) {
		t.Fatalf("EXPLAIN reads %v, tracker observes %v", got, want)
	}
}

func BenchmarkSessionRowWrites(b *testing.B) {
	ctx := b.Context()
	db, err := OpenGlobalDB(ctx, filepath.Join(b.TempDir(), GlobalDatabaseName))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			b.Error(err)
		}
	})
	plain, err := store.OpenSQLiteDatabaseWithPragmas(ctx, db.Path(), []string{sqliteWALAutocheckpointOffPragma}, nil)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := plain.Close(); err != nil {
			b.Error(err)
		}
	})
	const seed = `WITH RECURSIVE fixture(i) AS (SELECT 0 UNION ALL SELECT i+1 FROM fixture WHERE i<9999)
 INSERT INTO sessions(id,profile_id,scope,workspace_id,agent_name,state,created_at,updated_at)
 SELECT printf('session-%05d',i),?,'global','','coder','stopped','2026-12-28T00:00:00Z','2026-12-28T00:00:00Z' FROM fixture`
	if _, err := plain.ExecContext(ctx, seed, store.DefaultProfileID); err != nil {
		b.Fatal(err)
	}
	for _, test := range []struct {
		name   string
		writer *sql.DB
	}{{"SQL", plain}, {"Hooks", db.db}} {
		b.Run(test.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				result, err := test.writer.ExecContext(
					b.Context(),
					`UPDATE sessions SET name=CASE WHEN name='one' THEN 'two' ELSE 'one' END`,
				)
				if err != nil {
					b.Fatal(err)
				}
				if count, err := result.RowsAffected(); err != nil || count != 10000 {
					b.Fatalf("rows=%d error=%v", count, err)
				}
				if test.writer == db.db {
					rev, ok := db.rowTracker.Stable()
					if change, taken := db.rowTracker.Take(rev); !ok || !taken || !change.All {
						b.Fatal("tracker missed the transaction")
					}
				}
			}
			b.ReportMetric(10000, "rows/op")
		})
	}
}
