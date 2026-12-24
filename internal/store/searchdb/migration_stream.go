package searchdb

import (
	"github.com/compozy/compozy/internal/store"
	searchschema "github.com/compozy/compozy/internal/store/searchdb/schema"
)

func MigrationStream() store.MigrationStream {
	return store.MigrationStream{
		Name: "search", FS: searchschema.Files, Dir: "migrations",
		VersionTable: "goose_db_version_search",
		LegacyTables: []string{"schema_migrations", "goose_db_version_global"},
		Bootstrap: &store.MigrationBootstrap{
			FS: searchschema.Files, MigrationDir: "migrations", SchemaSource: "schema.sql",
		},
	}
}
