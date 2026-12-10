package store

import (
	"strings"

	actorpkg "github.com/compozy/compozy/internal/actor"
)

// Phase 1-2 bridge: ReadScope moved to internal/actor; keep alias for existing store callers.
var ErrReadScopeInvalid = actorpkg.ErrReadScopeInvalid

// ReadScope selects exactly one profile or the explicit labeled aggregate.
type ReadScope = actorpkg.ReadScope

// ReadScopeClause builds the SQL predicate for a validated scope. Invalid
// input produces an always-false predicate as a second fail-closed guard.
func ReadScopeClause(column string, scope ReadScope) Clause {
	if err := scope.Validate(); err != nil {
		return alwaysFalseClause()
	}
	if scope.AllProfiles {
		return Clause{}
	}
	return StringClause(column, scope.ProfileID)
}

// ReadScopeCoalescedClause builds a scoped owner predicate across nullable,
// ordered owner columns.
func ReadScopeCoalescedClause(columns []string, scope ReadScope) Clause {
	if err := scope.Validate(); err != nil {
		return alwaysFalseClause()
	}
	if scope.AllProfiles {
		return Clause{}
	}
	if len(columns) == 0 {
		return alwaysFalseClause()
	}
	for _, column := range columns {
		if err := validateSQLiteColumnReference(column); err != nil {
			return alwaysFalseClause()
		}
	}
	return Clause{
		sql:    "COALESCE(" + strings.Join(columns, ", ") + ") = ?",
		arg:    strings.TrimSpace(scope.ProfileID),
		ok:     true,
		hasArg: true,
	}
}
