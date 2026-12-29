package storagereport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/store"
)

func TestStorageReport(t *testing.T) {
	t.Run("Should measure committed WAL pages during a write without disclosing content", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		dir := filepath.Join(home, "sessions", "secret-id")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		db, err := store.OpenSQLiteDatabase(t.Context(), store.SessionDBFile(dir), nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(); err != nil {
				t.Error(err)
			}
		})
		_, err = db.ExecContext(t.Context(), `
   CREATE TABLE events(type TEXT,content TEXT);
   CREATE INDEX idx_events_type ON events(type);
   CREATE TABLE secret_name(id INTEGER);
   INSERT INTO events VALUES ('agent_message','á'),('secret-type','secret');
   CREATE TABLE garbage(data BLOB);
   INSERT INTO garbage VALUES (zeroblob(32768));
   DROP TABLE garbage;`)
		if err != nil {
			t.Fatal(err)
		}
		tx, err := db.BeginTx(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := tx.Rollback(); err != nil {
				t.Error(err)
			}
		}()
		if _, err := tx.ExecContext(t.Context(), `INSERT INTO events VALUES ('agent_message','pending')`); err != nil {
			t.Fatal(err)
		}
		report, err := Read(t.Context(), home, Options{})
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(report)
		if err != nil {
			t.Fatal(err)
		}
		if report.Sampled || strings.Contains(string(data), "secret") || strings.Contains(string(data), home) {
			t.Fatalf("unexpected report %s", data)
		}
		dbReport := report.Databases[3]
		if dbReport.Files != 1 || dbReport.WALBytes == 0 || len(dbReport.Samples) != 1 {
			t.Fatalf("session files = %+v", dbReport)
		}
		sample := dbReport.Samples[0]
		if dbReport.Totals.Partial || dbReport.Totals.FreeBytes != sample.FreePages*sample.PageSize {
			t.Fatalf("free bytes = %v", dbReport.Totals)
		}
		if sample.FreePages == 0 || sample.PageSize == 0 || len(sample.Content) != 2 ||
			sample.Content[0] != (Content{Type: "other", Rows: 1, Bytes: 6}) ||
			sample.Content[1] != (Content{Type: "agent_message", Rows: 1, Bytes: 2}) {
			t.Fatalf("unexpected sample %+v", sample)
		}
		sizes := map[string]int64{}
		for _, obj := range sample.Objects {
			sizes[obj.Kind+"/"+obj.Name] = obj.Bytes
		}
		if sizes["table/events"] < sample.PageSize || sizes["index/idx_events_type"] < sample.PageSize {
			t.Fatalf("sizes = %v", sizes)
		}
	})

	t.Run("Should limit details to the largest files and disclose partial event reads", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		for i := range sampleLimit + 1 {
			dir := filepath.Join(home, "sessions", strings.Repeat("x", i+1))
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			db, err := store.OpenSQLiteDatabase(t.Context(), store.SessionDBFile(dir), nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.ExecContext(t.Context(), `CREATE TABLE events(type TEXT,content TEXT)`); err != nil {
				if closeErr := db.Close(); closeErr != nil {
					t.Error(closeErr)
				}
				t.Fatal(err)
			}
			_, err = db.ExecContext(
				t.Context(),
				`WITH RECURSIVE n(i) AS (VALUES (1) UNION ALL SELECT i+1 FROM n WHERE i<=?)
    INSERT INTO events SELECT 'tool_result','x' FROM n`,
				eventLimit,
			)
			if closeErr := db.Close(); closeErr != nil {
				t.Error(closeErr)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		report, err := Read(t.Context(), home, Options{})
		if err != nil {
			t.Fatal(err)
		}
		group := report.Databases[3]
		if group.SampleFraction <= 0 || group.SampleFraction >= 1 || !report.Sampled || group.Files != sampleLimit+1 ||
			len(group.Samples) != sampleLimit {
			t.Fatalf("session files = %+v", group)
		}
		if !group.Totals.Partial || len(group.Totals.Content) != 1 ||
			group.Totals.Content[0].Bytes != sampleLimit*eventLimit {
			t.Fatalf("sample totals = %v", group.Totals)
		}
		full, err := Read(t.Context(), home, Options{Full: true, Kind: sessionKind})
		if err != nil {
			t.Fatal(err)
		}
		totals := full.Databases[0].Totals
		if totals.Partial || len(totals.Content) != 1 || totals.Content[0].Rows != (sampleLimit+1)*(eventLimit+1) ||
			len(totals.Objects) != 1 ||
			totals.Objects[0].Bytes != full.Databases[0].Samples[0].Objects[0].Bytes*(sampleLimit+1) {
			t.Fatalf("full totals = %+v", totals)
		}
		for _, sample := range group.Samples {
			if !sample.ContentSampled || len(sample.Content) != 1 || sample.Content[0].Rows != eventLimit {
				t.Fatalf("events = %+v", sample)
			}
		}
	})

	t.Run("Should replace a lower bound with the exact object size in full mode", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		db, err := sql.Open("sqlite", filepath.Join(home, store.GlobalDatabaseName))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(); err != nil {
				t.Error(err)
			}
		})
		if _, err := db.ExecContext(t.Context(), `PRAGMA page_size=512;
   CREATE TABLE workspaces(content BLOB);
   INSERT INTO workspaces VALUES (zeroblob(9000000));`); err != nil {
			t.Fatal(err)
		}
		var exact int64
		if err := db.QueryRowContext(t.Context(), `SELECT sum(pgsize) FROM dbstat WHERE name='workspaces'`).
			Scan(&exact); err != nil {
			t.Fatal(err)
		}
		for _, full := range []bool{false, true} {
			report, err := Read(t.Context(), home, Options{Kind: "core", Full: full})
			if err != nil || len(report.Databases) != 1 || len(report.Databases[0].Samples) != 1 {
				t.Fatalf("report = %+v, error = %v", report, err)
			}
			sample := report.Databases[0].Samples[0]
			if len(sample.Objects) != 1 {
				t.Fatalf("objects = %v", sample.Objects)
			}
			obj := sample.Objects[0]
			if report.Sampled == full || obj.LowerBound == full || (full && obj.Bytes != exact) ||
				(!full && obj.Bytes >= exact) {
				t.Fatalf("full = %v, object = %+v, exact = %d", full, obj, exact)
			}
		}
	})
	t.Run("Should honor cancellation before a full scan", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := Read(ctx, t.TempDir(), Options{Full: true}); !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("Should count malformed files and leave absent databases absent", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		if err := os.WriteFile(filepath.Join(home, store.GlobalDatabaseName), []byte("invalid"), 0o600); err != nil {
			t.Fatal(err)
		}
		report, err := Read(t.Context(), home, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if !report.Sampled || !report.Databases[0].Totals.Partial || report.Databases[0].Unreadable != 1 {
			t.Fatalf("report = %+v", report)
		}
		entries, err := os.ReadDir(home)
		if err != nil || len(entries) != 1 {
			t.Fatalf("files = %v, error = %v", entries, err)
		}
	})
}
