//go:build integration

package globaldb

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/testutil"
)

func assertTableHasColumn(t *testing.T, db *sql.DB, table string, column string) {
	t.Helper()

	columns, err := tableColumns(testutil.Context(t), db, table)
	if err != nil {
		t.Fatalf("tableColumns(%s) error = %v", table, err)
	}
	if _, ok := columns[column]; !ok {
		t.Fatalf("tableColumns(%s) missing %q in %#v", table, column, columns)
	}
}

func assertIndexSQLContains(t *testing.T, db *sql.DB, index string, want string) {
	t.Helper()

	sqlText := schemaObjectSQL(t, db, "index", index)
	if !strings.Contains(sqlText, want) {
		t.Fatalf("sqlite schema for index %s = %q, want substring %q", index, sqlText, want)
	}
}
