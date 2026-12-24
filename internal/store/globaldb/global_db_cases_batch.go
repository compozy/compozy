package globaldb

import (
	"context"

	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func loadCaseBatch(ctx context.Context, q *sqlcgen.Queries, snapshot *cases.Snapshot) error {
	rows, err := q.ListCaseBatch(ctx, snapshot.Summary.ID)
	if err != nil {
		return err
	}
	batch := cases.Batch{Cases: []cases.BatchCase{}}
	for _, row := range rows {
		batch.SignalCount += int(row.SignalCount)
		if row.ID != snapshot.Summary.ID {
			batch.Cases = append(batch.Cases, cases.BatchCase{CaseID: row.ID, Title: row.Title, State: row.State})
		}
	}
	if batch.SignalCount > 1 {
		snapshot.Summary.Batch = &batch
		for i := range snapshot.Attempts {
			if snapshot.Attempts[i].Shared {
				for _, peer := range batch.Cases {
					snapshot.Attempts[i].SharedWithCaseIDs = append(snapshot.Attempts[i].SharedWithCaseIDs, peer.CaseID)
				}
			}
		}
	}
	return nil
}
