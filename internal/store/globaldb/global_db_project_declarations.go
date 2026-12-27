package globaldb

import (
	"context"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (g *GlobalDB) PendingProjectBackfill(ctx context.Context, profileID, workspaceID string) (bool, error) {
	count, err := sqlcgen.New(g.readDB).
		PendingProjectBackfill(ctx, sqlcgen.PendingProjectBackfillParams{ProfileID: profileID, WorkspaceID: workspaceID})
	return count != 0, err
}

func (g *GlobalDB) ListProjectApprovals(
	ctx context.Context,
	profileID, workspaceID string,
) ([]store.ProjectApproval, error) {
	rows, err := sqlcgen.New(g.readDB).
		ListProjectApprovals(ctx, sqlcgen.ListProjectApprovalsParams{ProfileID: profileID, WorkspaceID: workspaceID})
	if err != nil {
		return nil, err
	}
	records := make([]store.ProjectApproval, 0, len(rows))
	for _, row := range rows {
		at, err := store.ParseTimestamp(row.ApprovedAt)
		if err != nil {
			return nil, err
		}
		records = append(
			records,
			store.ProjectApproval{
				Kind:       row.Kind,
				Source:     row.Source,
				Name:       row.Name,
				Digest:     row.Digest,
				ApprovedAt: at,
			},
		)
	}
	return records, nil
}

func (g *GlobalDB) SaveProjectApprovals(
	ctx context.Context,
	profileID, workspaceID string,
	records []store.ProjectApproval,
	backfill bool,
) error {
	return store.ExecuteWrite(ctx, g.db, func(ctx context.Context, tx *store.WriteTx) error {
		q := sqlcgen.New(tx)
		if backfill {
			// The transaction that consumes the marker owns the complete first snapshot.
			n, err := q.ConsumeProjectBackfill(
				ctx,
				sqlcgen.ConsumeProjectBackfillParams{ProfileID: profileID, WorkspaceID: workspaceID},
			)
			if err != nil || n == 0 {
				return err
			}
		}
		for _, record := range records {
			if err := q.PutProjectApproval(ctx, sqlcgen.PutProjectApprovalParams{
				ProfileID:   profileID,
				WorkspaceID: workspaceID,
				Kind:        record.Kind,
				Source:      record.Source,
				Name:        record.Name,
				Digest:      record.Digest,
				ApprovedAt:  store.FormatTimestamp(record.ApprovedAt),
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (g *GlobalDB) DeleteProjectApproval(
	ctx context.Context,
	profileID, workspaceID string,
	record store.ProjectApproval,
) error {
	return store.ExecuteWrite(ctx, g.db, func(ctx context.Context, tx *store.WriteTx) error {
		return sqlcgen.New(tx).DeleteProjectApproval(ctx, sqlcgen.DeleteProjectApprovalParams{
			ProfileID: profileID, WorkspaceID: workspaceID, Kind: record.Kind, Source: record.Source, Name: record.Name,
		})
	})
}
