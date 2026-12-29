package telemetrydb

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	eventspkg "github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/store"
	_ "modernc.org/sqlite"
)

func TestTelemetryCleanupOptions(t *testing.T) {
	t.Run("Should roll back only an optional row that would exceed live storage", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db := openActivityStore(t)
		var before int64
		if err := store.ExecuteWrite(ctx, db.db, func(ctx context.Context, tx *store.WriteTx) error {
			var err error
			before, err = occupiedTelemetryBytes(ctx, tx)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		optional := store.EventSummary{
			ID:        "too-large",
			Type:      "agent_message",
			ProfileID: "a",
			Timestamp: time.Now(),
		}
		optional.SetActivityContent(nil, before+1)
		optional.SetContent([]byte(`"` + strings.Repeat("x", 1<<20) + `"`))
		required := store.EventSummary{ID: "keep", Type: "permission", ProfileID: "a", Timestamp: time.Now()}
		if err := db.Write(
			ctx,
			[]store.EventSummary{optional, required},
			func(context.Context) error { return nil },
		); err != nil {
			t.Fatal(err)
		}
		var count int
		var id string
		if err := db.readDB.QueryRowContext(ctx, "SELECT COUNT(*),MIN(id) FROM event_summaries").
			Scan(&count, &id); err != nil || count != 1 ||
			id != "keep" {
			t.Fatalf("retained count = %d, ID = %q, err = %v", count, id, err)
		}
	})
	for _, testCase := range []struct {
		name          string
		options       []OpenOption
		wantBatchSize int64
	}{
		{name: "Should complete cleanup with the default batch", wantBatchSize: 256},
		{name: "Should complete every configured cleanup batch", options: []OpenOption{WithCleanupBatchSize(2)}, wantBatchSize: 2},
		{name: "Should use the default for a zero batch", options: []OpenOption{WithCleanupBatchSize(0)}, wantBatchSize: 256},
		{name: "Should use the default for a negative batch", options: []OpenOption{WithCleanupBatchSize(-1)}, wantBatchSize: 256},
		{name: "Should ignore a nil option", options: []OpenOption{nil}, wantBatchSize: 256},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db, err := Open(ctx, filepath.Join(t.TempDir(), "telemetry.db"), testCase.options...)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(context.Background()); err != nil {
					t.Error(err)
				}
			})
			if db.cleanupBatchSize != testCase.wantBatchSize {
				t.Fatalf("cleanup batch size = %d, want %d", db.cleanupBatchSize, testCase.wantBatchSize)
			}
			cutoff := time.Date(2026, 4, 24, 12, 0, 0, 0, time.UTC)
			summaries := make([]store.EventSummary, 0, 11)
			for i := range 7 {
				summaries = append(summaries, store.EventSummary{
					ID: fmt.Sprintf("expired-%d", i), ProfileID: "a", WorkspaceID: "a",
					Type: "settings.changed", Timestamp: cutoff.Add(-time.Nanosecond),
				})
			}
			for _, scope := range []struct{ profile, workspace string }{
				{profile: "a", workspace: "a"},
				{profile: "a", workspace: "b"},
				{profile: "b", workspace: "a"},
				{profile: "b", workspace: "b"},
			} {
				summaries = append(summaries, store.EventSummary{
					ID: scope.profile + "-" + scope.workspace, ProfileID: scope.profile, WorkspaceID: scope.workspace,
					Type: "settings.changed", Timestamp: cutoff,
				})
			}
			if err := db.Write(ctx, summaries, func(context.Context) error { return nil }); err != nil {
				t.Fatal(err)
			}
			if deleted, err := db.Sweep(ctx, cutoff); err != nil || deleted != 7 {
				t.Fatalf("sweep deleted = %d, %v, want 7", deleted, err)
			}
			if deleted, err := db.DeleteScope(ctx, "workspace", "a"); err != nil || deleted != 2 {
				t.Fatalf("workspace cleanup deleted = %d, %v, want 2", deleted, err)
			}
			if deleted, err := db.DeleteScope(ctx, "profile", "b"); err != nil || deleted != 1 {
				t.Fatalf("profile cleanup deleted = %d, %v, want 1", deleted, err)
			}
			var count int
			var id string
			if err := db.readDB.QueryRowContext(ctx, "SELECT COUNT(*), MIN(id) FROM event_summaries").
				Scan(&count, &id); err != nil {
				t.Fatal(err)
			}
			if count != 1 || id != "a-b" {
				t.Fatalf("remaining summaries = %d, %q, want only a-b", count, id)
			}
		})
	}
}

func TestTelemetryActivityBatches(t *testing.T) {
	t.Parallel()

	const plenty = 1 << 20
	const tight = 32 << 10
	for _, tc := range []struct {
		name                   string
		smallSpace, largeSpace int64
		collide                bool
		want                   []string
	}{
		{
			name:       "Should preserve optional and required rows in order below the limit",
			smallSpace: plenty, largeSpace: plenty,
			want: []string{"small", "start", "large", "tail", "end"},
		},
		{
			name:       "Should keep small rows on both sides of a row that crosses the limit",
			smallSpace: tight, largeSpace: tight,
			want: []string{"small", "start", "tail", "end"},
		},
		{
			name: "Should keep required rows at the limit",
			want: []string{"start", "end"},
		},
		{
			name:       "Should apply each limit when optional rows have different limits",
			smallSpace: plenty, largeSpace: 0,
			want: []string{"small", "start", "tail", "end"},
		},
		{
			name:       "Should retain a required row when a rejected row has the same ID",
			smallSpace: tight, largeSpace: tight, collide: true,
			want: []string{"small", "start", "tail", "end"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db, reference := openActivityStore(t), openActivityStore(t)
			before, err := occupiedTelemetryBytes(ctx, db.db)
			if err != nil {
				t.Fatal(err)
			}
			batch := activityBatch(before+tc.smallSpace, before+tc.largeSpace)
			if tc.collide {
				batch[2].ID = batch[4].ID
			}
			validate := func(context.Context) error { return nil }
			for i := range batch {
				if err := reference.Write(ctx, batch[i:i+1], validate); err != nil {
					t.Fatalf("row %d: %v", i, err)
				}
			}
			if err := db.Write(ctx, batch, validate); err != nil {
				t.Fatal(err)
			}
			got, want := readActivityLedger(t, db), readActivityLedger(t, reference)
			if !slices.Equal(got.ids, tc.want) || !slices.Equal(got.ids, want.ids) ||
				!slices.Equal(got.sequences, want.sequences) || !maps.Equal(got.sessions, want.sessions) ||
				!maps.Equal(got.hooks, want.hooks) {
				t.Fatalf("batch = %+v, row writer = %+v, want IDs %v", got, want, tc.want)
			}
		})
	}

	t.Run("Should reject the entire batch when both rows with the same ID fit", func(t *testing.T) {
		t.Parallel()
		db := openActivityStore(t)
		batch := activityBatch(16<<20, 16<<20)
		batch[2].ID = batch[4].ID
		err := db.Write(t.Context(), batch, func(context.Context) error { return nil })
		if !store.IsSQLiteIdentityConstraint(err) {
			t.Fatalf("Write() = %v, want a duplicate ID error", err)
		}
		if got := readActivityLedger(t, db); len(got.ids) != 0 {
			t.Fatalf("failed batch left rows %v", got.ids)
		}
	})

	t.Run("Should keep the row that fills the last page and skip later activity", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, reference := openActivityStore(t), openActivityStore(t)
		validate := func(context.Context) error { return nil }
		if err := reference.Write(ctx, activityBatch(0, 0)[:3], validate); err != nil {
			t.Fatal(err)
		}
		limit, err := occupiedTelemetryBytes(ctx, reference.db)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Write(ctx, activityBatch(limit, limit), validate); err != nil {
			t.Fatal(err)
		}
		if got := readActivityLedger(t, db); !slices.Equal(got.ids, []string{"small", "start", "large", "end"}) ||
			!slices.Equal(got.sequences, []int64{1, 2, 3, 4}) {
			t.Fatalf("ledger at the exact limit = %+v", got)
		}
	})

	t.Run("Should measure occupied pages twice for each batch below the limit", func(t *testing.T) {
		t.Parallel()
		db := openActivityStore(t)
		err := store.ExecuteWrite(t.Context(), db.db, func(ctx context.Context, tx *store.WriteTx) error {
			for i := range 2 {
				batch := activityBatch(16<<20, 16<<20)
				for j := range batch {
					batch[j].ID = fmt.Sprintf("%d-%s", i, batch[j].ID)
				}
				probe := &activitySizeProbe{WriteTx: tx}
				if err := insertEventSummaries(ctx, probe, batch); err != nil {
					return err
				}
				if probe.reads != 2 {
					return fmt.Errorf("batch %d measured the size %d times, want 2", i, probe.reads)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}

type activitySizeProbe struct {
	*store.WriteTx
	reads int
}

func (p *activitySizeProbe) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	if strings.Contains(query, "pragma_page_count") {
		p.reads++
	}
	return p.WriteTx.QueryRowContext(ctx, query, args...)
}

func openActivityStore(t *testing.T) *Store {
	t.Helper()
	db, err := Open(t.Context(), filepath.Join(t.TempDir(), "telemetry.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return db
}

func activityBatch(smallLimit, largeLimit int64) []store.EventSummary {
	batch := []store.EventSummary{
		{ID: "small", SessionID: "a", Type: "agent_message"},
		{ID: "start", SessionID: "a", Type: eventspkg.HookDispatchStart},
		{ID: "large", SessionID: "b", Type: "agent_message"},
		{ID: "tail", SessionID: "b", Type: "agent_message"},
		{ID: "end", SessionID: "b", Type: eventspkg.HookDispatchStart},
	}
	for i := range batch {
		batch[i].Timestamp = time.Date(2026, 5, 1, 12, 0, 0, i, time.UTC)
		batch[i].ProfileID = "p1"
	}
	batch[0].SetActivityContent(nil, smallLimit)
	batch[1].HookName = "summarize"
	batch[2].SetActivityContent([]byte(`"`+strings.Repeat("x", 256<<10)+`"`), largeLimit)
	batch[3].SetActivityContent(nil, smallLimit)
	batch[4].HookName = "summarize"
	return batch
}

type activityLedger struct {
	ids             []string
	sequences       []int64
	sessions, hooks map[string]int
}

func readActivityLedger(t *testing.T, db *Store) activityLedger {
	t.Helper()
	rows, err := db.readDB.QueryContext(t.Context(),
		"SELECT id, seq, session_id, type, hook_name FROM event_summaries ORDER BY seq")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	ledger := activityLedger{sessions: make(map[string]int), hooks: make(map[string]int)}
	for rows.Next() {
		var id, session, kind, hook string
		var seq int64
		if err := rows.Scan(&id, &seq, &session, &kind, &hook); err != nil {
			t.Fatal(err)
		}
		ledger.ids = append(ledger.ids, id)
		ledger.sequences = append(ledger.sequences, seq)
		ledger.sessions[session]++
		if kind == eventspkg.HookDispatchStart {
			ledger.hooks[hook]++
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return ledger
}

func TestTelemetryIncrementalAutoVacuumAndOutbox(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should enable incremental auto_vacuum on fresh telemetry DB and reclaim freed pages on sweep",
		func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db, err := Open(ctx, filepath.Join(t.TempDir(), "telemetry-vacuum.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(context.Background()); err != nil {
					t.Error(err)
				}
			})

			var mode int
			if err := db.DB().QueryRowContext(ctx, "PRAGMA auto_vacuum").Scan(&mode); err != nil {
				t.Fatal(err)
			}
			if mode != sqliteAutoVacuumIncremental {
				t.Fatalf("auto_vacuum = %d, want %d (INCREMENTAL)", mode, sqliteAutoVacuumIncremental)
			}

			cutoff := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
			payload := strings.Repeat("x", 2048)
			summaries := make([]store.EventSummary, 0, 200)
			for i := range 200 {
				summaries = append(summaries, store.EventSummary{
					ID: fmt.Sprintf("bulk-%03d", i), ProfileID: "p1", WorkspaceID: "ws1",
					Type: "agent.message", Summary: payload, Timestamp: cutoff.Add(-time.Hour),
				})
			}
			if err := db.Write(ctx, summaries, func(context.Context) error { return nil }); err != nil {
				t.Fatal(err)
			}
			var pagesBefore int64
			if err := db.DB().QueryRowContext(ctx, "PRAGMA page_count").Scan(&pagesBefore); err != nil {
				t.Fatal(err)
			}
			deleted, err := db.Sweep(ctx, cutoff)
			if err != nil || deleted != 200 {
				t.Fatalf("Sweep() = (%d, %v), want (200, nil)", deleted, err)
			}
			var pagesAfter, freelistAfter int64
			if err := db.DB().QueryRowContext(ctx, "PRAGMA page_count").Scan(&pagesAfter); err != nil {
				t.Fatal(err)
			}
			if err := db.DB().QueryRowContext(ctx, "PRAGMA freelist_count").Scan(&freelistAfter); err != nil {
				t.Fatal(err)
			}
			if pagesAfter >= pagesBefore || freelistAfter != 0 {
				t.Fatalf("page_count before=%d after=%d freelist=%d; want reclaimed pages and 0 freelist",
					pagesBefore, pagesAfter, freelistAfter)
			}
		},
	)

	t.Run("Should reclaim the pages that a schema change freed when the sweep deletes no row", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, err := Open(ctx, filepath.Join(t.TempDir(), "telemetry-freelist.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		for _, statement := range []string{
			"CREATE TABLE retired (payload BLOB)",
			"INSERT INTO retired (payload) VALUES (zeroblob(262144))",
			"DROP TABLE retired",
		} {
			if _, err := db.DB().ExecContext(ctx, statement); err != nil {
				t.Fatalf("%s: %v", statement, err)
			}
		}
		freePages := func() (count int64) {
			t.Helper()
			if err := db.DB().QueryRowContext(ctx, "PRAGMA freelist_count").Scan(&count); err != nil {
				t.Fatal(err)
			}
			return count
		}
		if before := freePages(); before == 0 {
			t.Fatal("the schema change freed no page")
		}
		if deleted, err := db.Sweep(ctx, time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)); err != nil || deleted != 0 {
			t.Fatalf("Sweep() = (%d, %v), want (0, nil)", deleted, err)
		}
		if after := freePages(); after != 0 {
			t.Fatalf("freelist_count after sweep = %d, want 0", after)
		}
	})

	t.Run("Should upgrade existing auto_vacuum=NONE telemetry DB to INCREMENTAL without data loss", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		dbPath := filepath.Join(t.TempDir(), "legacy-telemetry.db")

		// Seed a legacy DB with auto_vacuum = NONE and pre-00006 state.
		raw, err := sql.Open("sqlite", "file:"+store.SqliteFilePath(dbPath))
		if err != nil {
			t.Fatal(err)
		}
		closedRaw := false
		t.Cleanup(func() {
			if !closedRaw {
				if err := raw.Close(); err != nil {
					t.Error(err)
				}
			}
		})
		if _, err := raw.ExecContext(ctx, "PRAGMA auto_vacuum = NONE"); err != nil {
			t.Fatal(err)
		}
		if err := store.Apply(ctx, raw, MigrationStream()); err != nil {
			t.Fatal(err)
		}
		if _, err := raw.ExecContext(
			ctx,
			`INSERT INTO event_summaries (id, profile_id, workspace_id, type, summary, timestamp)
			 VALUES ('keep-1', 'p1', 'ws1', 'settings.changed', 'preserved', '2026-05-01T00:00:00Z')`,
		); err != nil {
			t.Fatal(err)
		}
		var legacyMode int
		if err := raw.QueryRowContext(ctx, "PRAGMA auto_vacuum").Scan(&legacyMode); err != nil {
			t.Fatal(err)
		}
		closedRaw = true
		if err := raw.Close(); err != nil {
			t.Fatal(err)
		}
		if legacyMode != 0 {
			t.Fatalf("seeded legacy auto_vacuum = %d, want 0", legacyMode)
		}

		reopened, err := Open(ctx, dbPath)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		var upgradedMode int
		if err := reopened.DB().QueryRowContext(ctx, "PRAGMA auto_vacuum").Scan(&upgradedMode); err != nil {
			t.Fatal(err)
		}
		if upgradedMode != sqliteAutoVacuumIncremental {
			t.Fatalf("upgraded auto_vacuum = %d, want %d", upgradedMode, sqliteAutoVacuumIncremental)
		}
		var summary string
		if err := reopened.readDB.QueryRowContext(ctx, "SELECT summary FROM event_summaries WHERE id = 'keep-1'").
			Scan(&summary); err != nil {
			t.Fatal(err)
		}
		if summary != "preserved" {
			t.Fatalf("preserved summary = %q, want preserved", summary)
		}
	})

	t.Run("Should handle WriteOutbox fresh insert, idempotent replay, and collision error", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, err := Open(ctx, filepath.Join(t.TempDir(), "telemetry-outbox.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		base := store.EventSummary{
			ID: "outbox-1", ProfileID: "p1", WorkspaceID: "ws1",
			Type: "session.created", Summary: "created", Outcome: "info",
			Timestamp: time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC),
		}
		if errs := db.WriteOutbox(ctx, []store.EventSummary{base}, nil); len(errs) != 1 || errs[0] != nil {
			t.Fatalf("WriteOutbox(fresh) = %v, want [nil]", errs)
		}
		if errs := db.WriteOutbox(ctx, []store.EventSummary{base}, nil); len(errs) != 1 || errs[0] != nil {
			t.Fatalf("WriteOutbox(identical replay) = %v, want [nil]", errs)
		}
		collision := base
		collision.Summary = "mutated"
		if errs := db.WriteOutbox(ctx, []store.EventSummary{collision}, nil); len(errs) != 1 || errs[0] == nil {
			t.Fatalf("WriteOutbox(collision) = %v, want collision error", errs)
		}
	})
}

// Invariant: the planner always sees the ledger as a large table, whatever an earlier version measured.
// Owner: the telemetry store. Canonical suite: this file.
func TestTelemetryPlannerStatistics(t *testing.T) {
	t.Parallel()

	statistics := func(t *testing.T, db *Store) map[string]string {
		t.Helper()
		rows, err := db.readDB.QueryContext(t.Context(), `SELECT i.name, COALESCE(s.stat, '')
			FROM sqlite_schema AS i LEFT JOIN sqlite_stat1 AS s ON s.tbl = i.tbl_name AND s.idx = i.name
			WHERE i.type = 'index' AND i.tbl_name = 'event_summaries'`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		found := make(map[string]string)
		for rows.Next() {
			var index, stat string
			if err := rows.Scan(&index, &stat); err != nil {
				t.Fatal(err)
			}
			found[index] = stat
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return found
	}

	t.Run("Should describe each ledger index in a new database", func(t *testing.T) {
		t.Parallel()
		db, err := Open(t.Context(), filepath.Join(t.TempDir(), "telemetry.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		found := statistics(t, db)
		if len(found) == 0 {
			t.Fatal("the ledger has no index")
		}
		for index, stat := range found {
			if stat == "" {
				t.Errorf("index %s has no planner statistics; add it to eventSummaryStatistics", index)
			}
		}
	})

	t.Run("Should replace the measured statistics of an earlier version", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), "telemetry.db")
		db, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		want := statistics(t, db)
		if err := db.Write(ctx, []store.EventSummary{{
			ID: "only", ProfileID: "p1", WorkspaceID: "ws1", SessionID: "sess-1",
			Type: "settings.changed", Timestamp: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
		}}, func(context.Context) error { return nil }); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB().ExecContext(ctx, "ANALYZE"); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(context.Background()); err != nil {
			t.Fatal(err)
		}

		reopened, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		if got := statistics(t, reopened); !maps.Equal(got, want) {
			t.Fatalf("planner statistics after reopen = %v, want %v", got, want)
		}
		var samples, rows int
		if err := reopened.readDB.QueryRowContext(ctx, `SELECT
			(SELECT COUNT(*) FROM sqlite_stat4 WHERE tbl = 'event_summaries'),
			(SELECT COUNT(*) FROM event_summaries WHERE id = 'only')`).Scan(&samples, &rows); err != nil {
			t.Fatal(err)
		}
		if samples != 0 || rows != 1 {
			t.Fatalf("measured samples = %d and ledger rows = %d, want 0 and 1", samples, rows)
		}
	})
}

func BenchmarkTelemetryWriteOutbox(b *testing.B) {
	ctx := b.Context()
	db, err := Open(ctx, filepath.Join(b.TempDir(), "telemetry-bench.db"))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			b.Error(err)
		}
	})
	ts := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	batch := make([]store.EventSummary, 16)
	b.ReportAllocs()
	seq := 0
	for b.Loop() {
		for i := range batch {
			seq++
			batch[i] = store.EventSummary{
				ID:          fmt.Sprintf("sum-%08d", seq),
				ProfileID:   "00000000000000000000000000",
				SessionID:   "sess-bench",
				WorkspaceID: "ws-bench",
				Type:        "agent.tool_call",
				AgentName:   "coder",
				Provider:    "claude",
				Outcome:     "info",
				Summary:     "tool call completed",
				Timestamp:   ts.Add(time.Duration(seq) * time.Millisecond),
			}
		}
		for _, writeErr := range db.WriteOutbox(ctx, batch, nil) {
			if writeErr != nil {
				b.Fatal(writeErr)
			}
		}
	}
}
