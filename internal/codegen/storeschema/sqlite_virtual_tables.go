package storeschema

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"ariga.io/atlas/sql/migrate"
	"ariga.io/atlas/sql/schema"
	"ariga.io/atlas/sql/sqlite"
)

// sqliteVirtualTable is a declarative virtual table. Atlas reads it and the tables that its module
// creates as normal tables, and would then plan a CREATE TABLE for each of them.
type sqliteVirtualTable struct {
	name      string
	createSQL string
}

var sqliteCreateVirtualTable = regexp.MustCompile(`(?i)^CREATE\s+VIRTUAL\s+TABLE\s`)

// fts5ShadowSuffixes names the tables that SQLite creates and drops together with an FTS5 table.
var fts5ShadowSuffixes = []string{"_data", "_idx", "_content", "_docsize", "_config"}

// detachSQLiteVirtualTables removes virtual tables and their shadow tables from realm and returns
// the virtual tables by name.
func detachSQLiteVirtualTables(realm *schema.Realm) []sqliteVirtualTable {
	virtual := make([]sqliteVirtualTable, 0)
	if realm == nil {
		return virtual
	}
	for _, schemaObject := range realm.Schemas {
		hidden := make(map[string]bool)
		for _, table := range schemaObject.Tables {
			statement := sqliteTableStatement(table)
			if !sqliteCreateVirtualTable.MatchString(statement) {
				continue
			}
			virtual = append(virtual, sqliteVirtualTable{name: table.Name, createSQL: statement})
			hidden[table.Name] = true
			for _, suffix := range fts5ShadowSuffixes {
				hidden[table.Name+suffix] = true
			}
		}
		schemaObject.Tables = slices.DeleteFunc(schemaObject.Tables, func(table *schema.Table) bool {
			return hidden[table.Name]
		})
	}
	slices.SortFunc(virtual, func(left, right sqliteVirtualTable) int {
		return strings.Compare(left.name, right.name)
	})
	return virtual
}

func sqliteTableStatement(table *schema.Table) string {
	for _, attribute := range table.Attrs {
		if statement, ok := attribute.(*sqlite.CreateStmt); ok {
			return strings.TrimSpace(statement.S)
		}
	}
	return ""
}

// appendSQLiteVirtualTableChanges drops removed and changed virtual tables and creates new and
// changed ones. It runs before the trigger changes because triggers write to virtual tables.
func appendSQLiteVirtualTableChanges(plan *migrate.Plan, current, desired []sqliteVirtualTable) {
	statements := make(map[string]string, len(desired))
	for _, table := range desired {
		statements[table.name] = table.createSQL
	}
	unchanged := make(map[string]bool, len(current))
	for _, table := range current {
		if normalizeSQLiteTriggerSQL(statements[table.name]) == normalizeSQLiteTriggerSQL(table.createSQL) {
			unchanged[table.name] = true
			continue
		}
		plan.Changes = append(plan.Changes, &migrate.Change{
			Cmd:     "DROP TABLE " + quoteSQLiteIdentifier(table.name),
			Comment: fmt.Sprintf("drop virtual table %q", table.name),
		})
	}
	for _, table := range desired {
		if unchanged[table.name] {
			continue
		}
		plan.Changes = append(plan.Changes, &migrate.Change{
			Cmd:     strings.TrimSuffix(table.createSQL, ";"),
			Reverse: "DROP TABLE " + quoteSQLiteIdentifier(table.name),
			Comment: fmt.Sprintf("create virtual table %q", table.name),
		})
	}
}
