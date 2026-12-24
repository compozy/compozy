package globaldb

import (
	"context"
	"slices"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// currentCaseStatements keeps the standing statements about the current period of the case. An earlier one
// describes a period that ended, so it is never a repeat of a new statement, and it is never retired or withdrawn.
func currentCaseStatements(
	ctx context.Context,
	q *sqlcgen.Queries,
	caseID string,
	rows []sqlcgen.CaseFact,
) ([]sqlcgen.CaseFact, error) {
	standing, err := standingCaseStatements(rows)
	if err != nil || len(standing) == 0 {
		return standing, err
	}
	snapshot, err := loadCaseSnapshot(ctx, q, caseID)
	if err != nil {
		return nil, err
	}
	start := cases.CurrentPeriodStart(&snapshot)
	return slices.DeleteFunc(standing, func(f sqlcgen.CaseFact) bool { return f.At < start }), nil
}
