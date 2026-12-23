package globaldb

import (
	"context"
	"encoding/json/v2"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (r *CaseRepo) Changes(ctx context.Context, access cases.AccessFilter) ([]cases.Change, error) {
	workspaces, err := json.Marshal(access.WorkspaceIDs)
	if err != nil {
		return nil, err
	}
	rows, err := r.readQueries.ListCaseRevisions(ctx, sqlcgen.ListCaseRevisionsParams{
		ProfileID:     access.ProfileID,
		AllProfiles:   boolInt64(access.AllProfiles),
		AllWorkspaces: boolInt64(access.AllWorkspaces),
		WorkspaceIds:  string(workspaces),
	})
	if err != nil {
		return nil, err
	}
	changes := make([]cases.Change, 0, len(rows))
	for _, row := range rows {
		changes = append(changes, cases.Change{CaseID: row.ID, Revision: row.Revision})
	}
	return changes, nil
}
