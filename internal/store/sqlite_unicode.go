package store

import (
	"database/sql/driver"
	"errors"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"modernc.org/sqlite"

	"github.com/compozy/compozy/internal/searchtext"
)

// SQLite's built-in lower is ASCII-only. These functions give SQL the same text
// rules as active Go rows, without hydrating durable rows.
// Register before runtime connections (including probes and migration readers)
// open: the driver reads its function map without sharing the registration lock.
var sqliteUnicodeSearchRegistrationErr = errors.Join(
	registerSQLiteTextFunction("compozy_unicode_lower", LowerSessionCatalogSearchText),
	registerSQLiteTextFunction("compozy_search_key", searchtext.MatchKey),
)

func registerSQLiteTextFunction(name string, transform func(string) string) error {
	return sqlite.RegisterDeterministicScalarFunction(name, 1,
		func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
			if args[0] == nil {
				return nil, nil
			}
			value, ok := args[0].(string)
			if !ok {
				return nil, errors.New("store: Unicode search requires text")
			}
			return transform(value), nil
		})
}

// LowerSessionCatalogSearchText preserves the desktop's full Unicode lowercase
// semantics. Casers are stateful, so each operation owns its transformer.
func LowerSessionCatalogSearchText(value string) string {
	return cases.Lower(language.Und).String(value)
}
