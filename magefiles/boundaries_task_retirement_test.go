//go:build mage

package main

import (
	"slices"
	"testing"
)

func TestIT032TaskRetirementRepositoryGuard(t *testing.T) {
	t.Parallel()

	t.Run("Should pass against the current repository", func(t *testing.T) {
		t.Parallel()

		violations, err := taskRetirementBoundaryViolations(".")
		if err != nil {
			t.Fatalf("taskRetirementBoundaryViolations(.) error = %v", err)
		}
		if len(violations) > 0 {
			t.Fatalf("IT-032 repository guard violations = %#v, want none", violations)
		}
	})

	t.Run(
		"Should detect internal/task directory, imports, and live Task SQL while allowing retirement paths",
		func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			writeTestFile(t, root, "internal/task/stub.go", "package task\n")
			writeTestFile(
				t,
				root,
				"internal/example/bad_import.go",
				"package example\nimport _ \"github.com/compozy/compozy/internal/task\"\n",
			)
			writeTestFile(
				t,
				root,
				"internal/example/bad_sql.go",
				"package example\nconst q = `SELECT id FROM task_runs WHERE id = ?`\n",
			)
			writeTestFile(
				t,
				root,
				"internal/example/string_only_test.go",
				"package example\nconst forbidden = \"github.com/compozy/compozy/internal/task\"\n"+
					"const q = \"SELECT * FROM tasks\"\n",
			)
			writeTestFile(
				t,
				root,
				"internal/store/globaldb/upgrade_step3_loader.go",
				"package globaldb\nconst q = `SELECT id FROM tasks`\n",
			)
			writeTestFile(
				t,
				root,
				"internal/store/globaldb/schema/migrations/001.sql",
				"CREATE TABLE tasks (id TEXT PRIMARY KEY);\n",
			)
			writeTestFile(
				t,
				root,
				"internal/taskarchive/reader.go",
				"package taskarchive\nconst q = `SELECT id FROM task_runs`\n",
			)
			writeTestFile(
				t,
				root,
				"internal/store/globaldb/testdata/upgrade_fixtures/seed.sql",
				"INSERT INTO tasks (id) VALUES ('t1');\n",
			)
			writeTestFile(
				t,
				root,
				"internal/hooks/dispatch_tasks.go",
				"package hooks\n",
			)
			writeTestFile(
				t,
				root,
				"internal/hooks/reintroduced.go",
				"package hooks\nfunc DispatchTaskRunEnqueued() {}\n",
			)

			violations, err := taskRetirementBoundaryViolations(root)
			if err != nil {
				t.Fatalf("taskRetirementBoundaryViolations(fixture) error = %v", err)
			}
			want := []string{
				"internal/example/bad_import.go imports retired github.com/compozy/compozy/internal/task (IT-032)",
				"internal/example/bad_sql.go references live Task SQL tables outside allowed retirement boundaries (IT-032)",
				"internal/hooks/dispatch_tasks.go must not exist (IT-032)",
				"internal/hooks/reintroduced.go references retired Task hook dispatcher or descriptor (IT-032)",
				"internal/task directory must not exist (IT-032)",
			}
			if !slices.Equal(violations, want) {
				t.Fatalf("taskRetirementBoundaryViolations(fixture) = %#v, want %#v", violations, want)
			}
		})
}
