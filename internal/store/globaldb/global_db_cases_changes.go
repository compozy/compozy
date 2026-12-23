package globaldb

import (
	"context"
	"encoding/json/v2"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// caseChangeBatch bounds the changes that one read of the case stream handles.
const caseChangeBatch = 500

// ChangeHead returns the position after the last committed change.
func (r *CaseRepo) ChangeHead(ctx context.Context) (int64, error) {
	return r.readQueries.GetCaseChangeHead(ctx)
}

// Changes returns the readable cases that changed after a position, and the position to read from next.
// The position is a sequence that SQLite assigns inside the writing transaction, so it follows commit order.
func (r *CaseRepo) Changes(
	ctx context.Context,
	access cases.AccessFilter,
	after int64,
) ([]cases.Change, int64, error) {
	workspaces, err := json.Marshal(access.WorkspaceIDs)
	if err != nil {
		return nil, after, err
	}
	rows, err := r.readQueries.ListCaseChanges(ctx, sqlcgen.ListCaseChangesParams{
		ProfileID:     access.ProfileID,
		AllProfiles:   boolInt64(access.AllProfiles),
		AllWorkspaces: boolInt64(access.AllWorkspaces),
		WorkspaceIds:  string(workspaces),
		AfterSeq:      after,
		BatchLimit:    caseChangeBatch,
	})
	if err != nil {
		return nil, after, err
	}
	changes := make([]cases.Change, 0, len(rows))
	for _, row := range rows {
		after = row.Seq
		if row.Visible != 0 {
			changes = append(changes, cases.Change{CaseID: row.ID, Revision: row.Revision})
		}
	}
	return changes, after, nil
}
