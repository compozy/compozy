package storagereport

import (
	"encoding/json"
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
		report, err := Read(t.Context(), home)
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
		report, err := Read(t.Context(), home)
		if err != nil {
			t.Fatal(err)
		}
		group := report.Databases[3]
		if !report.Sampled || group.Files != sampleLimit+1 || len(group.Samples) != sampleLimit {
			t.Fatalf("session files = %+v", group)
		}
		for _, sample := range group.Samples {
			if !sample.ContentSampled || len(sample.Content) != 1 || sample.Content[0].Rows != eventLimit {
				t.Fatalf("events = %+v", sample)
			}
		}
	})

	t.Run("Should count malformed files and leave absent databases absent", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		if err := os.WriteFile(filepath.Join(home, store.GlobalDatabaseName), []byte("invalid"), 0o600); err != nil {
			t.Fatal(err)
		}
		report, err := Read(t.Context(), home)
		if err != nil {
			t.Fatal(err)
		}
		if !report.Sampled || report.Databases[0].Unreadable != 1 {
			t.Fatalf("report = %+v", report)
		}
		entries, err := os.ReadDir(home)
		if err != nil || len(entries) != 1 {
			t.Fatalf("files = %v, error = %v", entries, err)
		}
	})
}
