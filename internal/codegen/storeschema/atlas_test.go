package storeschema

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ariga.io/atlas/sql/migrate"
	"ariga.io/atlas/sql/sqltool"
	"github.com/compozy/compozy/internal/testutil"
)

func TestSchemaSource(t *testing.T) {
	t.Run("Should execute directory fragments in lexical order", func(t *testing.T) {
		t.Parallel()

		directory := t.TempDir()
		writeSchemaTestFile(t, directory, "20_index.sql", "CREATE INDEX idx_records_name ON records(name);")
		writeSchemaTestFile(
			t,
			directory,
			"10_table.sql",
			"CREATE TABLE records (id TEXT PRIMARY KEY, name TEXT NOT NULL);",
		)
		writeSchemaTestFile(t, directory, "README.md", "ignored")

		source := schemaSource{path: directory}
		files, err := source.files()
		if err != nil {
			t.Fatalf("schemaSource.files() error = %v", err)
		}
		if len(files) != 2 || filepath.Base(files[0]) != "10_table.sql" || filepath.Base(files[1]) != "20_index.sql" {
			t.Fatalf("schemaSource.files() = %v, want lexical SQL files", files)
		}
		realm, err := readDesiredRealm(testutil.Context(t), source)
		if err != nil {
			t.Fatalf("readDesiredRealm() error = %v", err)
		}
		if len(realm.Schemas) != 1 {
			t.Fatalf("schema count = %d, want 1", len(realm.Schemas))
		}
		table, exists := realm.Schemas[0].Table("records")
		if !exists {
			t.Fatal("records table missing from desired realm")
		}
		if _, exists := table.Index("idx_records_name"); !exists {
			t.Fatal("idx_records_name missing from desired realm")
		}
	})

	t.Run("Should reject an empty schema directory", func(t *testing.T) {
		t.Parallel()

		_, err := (schemaSource{path: t.TempDir()}).files()
		if err == nil {
			t.Fatal("schemaSource.files() error = nil, want empty-directory failure")
		}
	})
}

func TestCloseAtlasDatabase(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve a typed close failure with stream context", func(t *testing.T) {
		t.Parallel()

		closeErr := errors.New("close failed")
		closed := false
		err := closeAtlasDatabase(func() error {
			closed = true
			return closeErr
		}, "memory")
		if !closed {
			t.Fatal("closeAtlasDatabase() did not invoke the closer")
		}
		if !errors.Is(err, closeErr) {
			t.Fatalf("closeAtlasDatabase() error = %v, want typed close failure", err)
		}
	})
}

func TestSequentialGooseFormatter(t *testing.T) {
	t.Run("Should emit only the forward plan for append-only migration streams", func(t *testing.T) {
		t.Parallel()

		files, err := (sequentialGooseFormatter{}).Format(&migrate.Plan{
			Name:       "schema",
			Version:    "00002",
			Reversible: true,
			Changes: []*migrate.Change{
				{
					Cmd:     "CREATE TABLE records (id TEXT PRIMARY KEY)",
					Reverse: "DROP TABLE records",
				},
			},
		})
		if err != nil {
			t.Fatalf("sequentialGooseFormatter.Format() error = %v", err)
		}
		if len(files) != 1 {
			t.Fatalf("len(files) = %d, want 1", len(files))
		}
		contents := string(files[0].Bytes())
		if !strings.Contains(contents, "-- +goose Up") ||
			!strings.Contains(contents, "CREATE TABLE records") {
			t.Fatalf("formatted migration does not contain the forward plan:\n%s", contents)
		}
		if strings.Contains(contents, "-- +goose Down") || strings.Contains(contents, "DROP TABLE records") {
			t.Fatalf("formatted append-only migration contains a reverse plan:\n%s", contents)
		}
		if !strings.HasSuffix(contents, "\n") || strings.HasSuffix(contents, "\n\n") {
			t.Fatalf("formatted append-only migration must end with exactly one newline:\n%q", contents)
		}
	})

	t.Run("Should wrap trigger bodies in Goose statement delimiters", func(t *testing.T) {
		t.Parallel()

		files, err := (sequentialGooseFormatter{}).Format(&migrate.Plan{
			Name:    "schema",
			Version: "00002",
			Changes: []*migrate.Change{{
				Cmd: `CREATE TRIGGER trg_records_guard
BEFORE UPDATE ON records
BEGIN
    SELECT RAISE(ABORT, 'guarded');
END`,
			}},
		})
		if err != nil {
			t.Fatalf("sequentialGooseFormatter.Format() error = %v", err)
		}
		contents := string(files[0].Bytes())
		if !strings.Contains(contents, "-- +goose StatementBegin\nCREATE TRIGGER") ||
			!strings.Contains(contents, "END;\n-- +goose StatementEnd") {
			t.Fatalf("formatted trigger is missing Goose statement delimiters:\n%s", contents)
		}
	})
}

func TestPlanAtlasStreamExpressionIndex(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve expression indexes when rebuilding a table", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		migrationsDir := filepath.Join(root, "migrations")
		if err := os.MkdirAll(migrationsDir, 0o700); err != nil {
			t.Fatalf("create migrations directory: %v", err)
		}
		writeSchemaTestFile(t, migrationsDir, "00001_schema.sql", `-- +goose Up
CREATE TABLE owners (id TEXT PRIMARY KEY);
CREATE TABLE records (
    id TEXT PRIMARY KEY,
    owner_id TEXT,
    updated_at TEXT,
    fallback_at TEXT
);
CREATE INDEX idx_records_activity
    ON records(
        id, owner_id, COALESCE(updated_at, fallback_at) DESC,
        updated_at DESC
    );
-- +goose StatementBegin
CREATE TRIGGER trg_records_owner_guard
    BEFORE UPDATE ON records
    WHEN NEW.owner_id IS NULL
    BEGIN
        SELECT RAISE(ABORT, 'owner is required');
    END;
-- +goose StatementEnd
`)
		dir, err := sqltool.NewGooseDir(migrationsDir)
		if err != nil {
			t.Fatalf("open migration directory: %v", err)
		}
		if err := writeAtlasSum(dir, "test"); err != nil {
			t.Fatalf("write migration checksum: %v", err)
		}

		desiredPath := filepath.Join(root, "schema.sql")
		writeSchemaTestFile(t, root, "schema.sql", `CREATE TABLE owners (id TEXT PRIMARY KEY);
CREATE TABLE records (
    id TEXT PRIMARY KEY,
    owner_id TEXT REFERENCES owners(id),
    updated_at TEXT,
    fallback_at TEXT
);
CREATE INDEX idx_records_activity
    ON records(
        id, owner_id, COALESCE(updated_at, fallback_at) DESC,
        updated_at DESC
    );
CREATE TRIGGER trg_records_owner_guard
    BEFORE UPDATE ON records
    WHEN NEW.owner_id IS NULL
    BEGIN
        SELECT RAISE(ABORT, 'owner is required');
    END;
`)
		plan, dev, closeDev, err := planAtlasStream(testutil.Context(t), stream{
			name:          "test",
			schemaSource:  schemaSource{path: desiredPath},
			migrationsDir: migrationsDir,
		}, dir)
		if err != nil {
			t.Fatalf("planAtlasStream() error = %v", err)
		}
		defer func() {
			if err := closeDev(); err != nil {
				t.Errorf("close Atlas database: %v", err)
			}
		}()
		if err := lintAtlasPlan(testutil.Context(t), "test", plan, dev); err != nil {
			t.Fatalf("lintAtlasPlan() error = %v", err)
		}

		var statements strings.Builder
		for _, change := range plan.migration.Changes {
			statements.WriteString(change.Cmd)
			statements.WriteByte('\n')
		}
		migrationSQL := statements.String()
		if strings.Contains(migrationSQL, "<unsupported>") {
			t.Fatalf("planned migration contains an unsupported index expression:\n%s", migrationSQL)
		}
		if !strings.Contains(migrationSQL, "COALESCE(updated_at, fallback_at)") {
			t.Fatalf("planned migration lost expression index:\n%s", migrationSQL)
		}
		if strings.Contains(migrationSQL, "(COALESCE(updated_at, fallback_at))") {
			t.Fatalf("planned migration rewrote the declarative expression index:\n%s", migrationSQL)
		}
		if !strings.Contains(migrationSQL, "CREATE TRIGGER trg_records_owner_guard") {
			t.Fatalf("planned migration lost a trigger owned by the rebuilt table:\n%s", migrationSQL)
		}
	})

	t.Run("Should drop and recreate a changed expression index without rebuilding its table", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		migrationsDir := filepath.Join(root, "migrations")
		if err := os.MkdirAll(migrationsDir, 0o700); err != nil {
			t.Fatalf("create migrations directory: %v", err)
		}
		writeSchemaTestFile(t, migrationsDir, "00001_schema.sql", `-- +goose Up
CREATE TABLE records (id TEXT PRIMARY KEY, state TEXT NOT NULL, marked_at TEXT);
CREATE INDEX idx_records_band
    ON records((CASE
    WHEN state = 'stopped' THEN 1
    ELSE 0 END), id);
`)
		dir, err := sqltool.NewGooseDir(migrationsDir)
		if err != nil {
			t.Fatalf("open migration directory: %v", err)
		}
		if err := writeAtlasSum(dir, "test"); err != nil {
			t.Fatalf("write migration checksum: %v", err)
		}
		desiredPath := filepath.Join(root, "schema.sql")
		writeSchemaTestFile(
			t,
			root,
			"schema.sql",
			`CREATE TABLE records (id TEXT PRIMARY KEY, state TEXT NOT NULL, marked_at TEXT);
CREATE INDEX idx_records_band
    ON records((CASE
    WHEN state = 'stopped' AND marked_at IS NOT NULL THEN 2
    WHEN state = 'stopped' THEN 1
    ELSE 0 END), id);
`,
		)
		plan, _, closeDev, err := planAtlasStream(testutil.Context(t), stream{
			name:          "test",
			schemaSource:  schemaSource{path: desiredPath},
			migrationsDir: migrationsDir,
		}, dir)
		if err != nil {
			t.Fatalf("planAtlasStream() error = %v", err)
		}
		defer func() {
			if err := closeDev(); err != nil {
				t.Errorf("close Atlas database: %v", err)
			}
		}()
		var statements strings.Builder
		for _, change := range plan.migration.Changes {
			statements.WriteString(change.Cmd)
			statements.WriteByte('\n')
		}
		migrationSQL := statements.String()
		if strings.Contains(migrationSQL, "new_records") || strings.Contains(migrationSQL, "DROP TABLE") {
			t.Fatalf("planned migration rebuilt the table to change an index:\n%s", migrationSQL)
		}
		if !strings.Contains(migrationSQL, "DROP INDEX") ||
			!strings.Contains(migrationSQL, "marked_at IS NOT NULL THEN 2") {
			t.Fatalf("planned migration did not drop and recreate the changed index:\n%s", migrationSQL)
		}
	})

	t.Run("Should recreate triggers that reference a rebuilt table", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		migrationsDir := filepath.Join(root, "migrations")
		if err := os.MkdirAll(migrationsDir, 0o700); err != nil {
			t.Fatalf("create migrations directory: %v", err)
		}
		writeSchemaTestFile(t, migrationsDir, "00001_schema.sql", `-- +goose Up
CREATE TABLE records (id TEXT PRIMARY KEY, value TEXT);
CREATE TABLE audit_log (record_id TEXT);
-- +goose StatementBegin
CREATE TRIGGER trg_audit_records
AFTER INSERT ON audit_log
BEGIN
    SELECT value FROM records WHERE id = NEW.record_id;
END;
-- +goose StatementEnd
`)
		dir, err := sqltool.NewGooseDir(migrationsDir)
		if err != nil {
			t.Fatalf("open migration directory: %v", err)
		}
		if err := writeAtlasSum(dir, "test"); err != nil {
			t.Fatalf("write migration checksum: %v", err)
		}

		desiredPath := filepath.Join(root, "schema.sql")
		writeSchemaTestFile(t, root, "schema.sql", `CREATE TABLE records (
    id TEXT PRIMARY KEY,
    value TEXT CHECK (length(value) > 0)
);
CREATE TABLE audit_log (record_id TEXT);
CREATE TRIGGER trg_audit_records
AFTER INSERT ON audit_log
BEGIN
    SELECT value FROM records WHERE id = NEW.record_id;
END;
`)
		plan, _, closeDev, err := planAtlasStream(testutil.Context(t), stream{
			name:          "test",
			schemaSource:  schemaSource{path: desiredPath},
			migrationsDir: migrationsDir,
		}, dir)
		if err != nil {
			t.Fatalf("planAtlasStream() error = %v", err)
		}
		defer func() {
			if err := closeDev(); err != nil {
				t.Errorf("close Atlas database: %v", err)
			}
		}()

		var statements strings.Builder
		for _, change := range plan.migration.Changes {
			statements.WriteString(change.Cmd)
			statements.WriteByte('\n')
		}
		migrationSQL := statements.String()
		dropTrigger := strings.Index(migrationSQL, "DROP TRIGGER IF EXISTS `trg_audit_records`")
		dropTable := strings.Index(migrationSQL, "DROP TABLE `records`")
		recreateTrigger := strings.LastIndex(migrationSQL, "CREATE TRIGGER trg_audit_records")
		if dropTrigger < 0 || dropTable < 0 || recreateTrigger < 0 ||
			dropTrigger >= dropTable || dropTable >= recreateTrigger {
			t.Fatalf("planned migration does not bracket the rebuilt table with trigger repair:\n%s", migrationSQL)
		}
	})
}

func TestPlanAtlasStreamTriggerDiff(t *testing.T) {
	t.Run("Should generate a migration when only a declarative trigger is added", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		migrationsDir := filepath.Join(root, "migrations")
		if err := os.MkdirAll(migrationsDir, 0o700); err != nil {
			t.Fatalf("create migrations directory: %v", err)
		}
		writeSchemaTestFile(t, migrationsDir, "00001_schema.sql", `-- +goose Up
CREATE TABLE records (id TEXT PRIMARY KEY, owner_id TEXT NOT NULL);
`)
		dir, err := sqltool.NewGooseDir(migrationsDir)
		if err != nil {
			t.Fatalf("open migration directory: %v", err)
		}
		if err := writeAtlasSum(dir, "test"); err != nil {
			t.Fatalf("write migration checksum: %v", err)
		}

		desiredPath := filepath.Join(root, "schema.sql")
		writeSchemaTestFile(t, root, "schema.sql", `CREATE TABLE records (id TEXT PRIMARY KEY, owner_id TEXT NOT NULL);
CREATE TRIGGER records_owner_immutable
BEFORE UPDATE OF owner_id ON records
WHEN NEW.owner_id <> OLD.owner_id
BEGIN SELECT RAISE(ABORT, 'owner_immutable'); END;
`)
		plan, _, closeDev, err := planAtlasStream(testutil.Context(t), stream{
			name:          "test",
			schemaSource:  schemaSource{path: desiredPath},
			migrationsDir: migrationsDir,
		}, dir)
		if err != nil {
			t.Fatalf("planAtlasStream() error = %v", err)
		}
		defer func() {
			if err := closeDev(); err != nil {
				t.Errorf("close Atlas database: %v", err)
			}
		}()
		if len(plan.migration.Changes) != 1 ||
			!strings.Contains(plan.migration.Changes[0].Cmd, "CREATE TRIGGER records_owner_immutable") {
			t.Fatalf("trigger-only plan = %#v, want one CREATE TRIGGER", plan.migration.Changes)
		}
	})

	t.Run("Should create a virtual table before its triggers and without its shadow tables", func(t *testing.T) {
		t.Parallel()
		const source = `CREATE TABLE notes (id INTEGER PRIMARY KEY, body TEXT NOT NULL);
`
		const search = `CREATE VIRTUAL TABLE notes_fts USING fts5(body, content='notes', content_rowid='id');
`
		const trigger = `CREATE TRIGGER notes_fts_insert AFTER INSERT ON notes BEGIN
	INSERT INTO notes_fts(rowid, body) VALUES (NEW.id, NEW.body);
END;
`
		created := planVirtualTableChanges(t, source, source+search+trigger)
		if len(created) != 2 || !strings.HasPrefix(created[0], "CREATE VIRTUAL TABLE notes_fts") ||
			!strings.HasPrefix(created[1], "CREATE TRIGGER notes_fts_insert") {
			t.Fatalf("plan = %q, want the virtual table and then its trigger", created)
		}
		// Goose reads a trigger body as one statement only inside these marks.
		history := source + search + "-- +goose StatementBegin\n" + trigger + "-- +goose StatementEnd\n"
		if unchanged := planVirtualTableChanges(t, history, source+search+trigger); len(unchanged) != 0 {
			t.Fatalf("plan = %q, want no change for the same virtual table", unchanged)
		}
	})
}

// planVirtualTableChanges returns the statements that take a migration history to a desired schema.
func planVirtualTableChanges(t *testing.T, history, desired string) []string {
	t.Helper()
	root := t.TempDir()
	migrationsDir := filepath.Join(root, "migrations")
	if err := os.MkdirAll(migrationsDir, 0o700); err != nil {
		t.Fatalf("create migrations directory: %v", err)
	}
	writeSchemaTestFile(t, migrationsDir, "00001_schema.sql", "-- +goose Up\n"+history)
	dir, err := sqltool.NewGooseDir(migrationsDir)
	if err != nil {
		t.Fatalf("open migration directory: %v", err)
	}
	if err := writeAtlasSum(dir, "test"); err != nil {
		t.Fatalf("write migration checksum: %v", err)
	}
	writeSchemaTestFile(t, root, "schema.sql", desired)
	plan, _, closeDev, err := planAtlasStream(testutil.Context(t), stream{
		name:          "test",
		schemaSource:  schemaSource{path: filepath.Join(root, "schema.sql")},
		migrationsDir: migrationsDir,
	}, dir)
	if errors.Is(err, migrate.ErrNoPlan) {
		return nil
	}
	if err != nil {
		t.Fatalf("planAtlasStream() error = %v", err)
	}
	defer func() {
		if err := closeDev(); err != nil {
			t.Errorf("close Atlas database: %v", err)
		}
	}()
	statements := make([]string, len(plan.migration.Changes))
	for index, change := range plan.migration.Changes {
		statements[index] = change.Cmd
	}
	return statements
}

func writeSchemaTestFile(t *testing.T, directory, name, contents string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(directory, name), []byte(contents), 0o600); err != nil {
		t.Fatalf("write schema test file %q: %v", name, err)
	}
}
