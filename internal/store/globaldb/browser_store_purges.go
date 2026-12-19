package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type DesktopPartitionPurge struct {
	ID, Partition, ProfileID, WorkspaceID string
	Generation                            uint64
}

type BrowserPurges struct{ DB *sql.DB }

func (p BrowserPurges) Stage(ctx context.Context, rows []DesktopPartitionPurge) error {
	if len(rows) == 0 {
		return nil
	}
	return store.ExecuteWrite(ctx, p.DB, func(ctx context.Context, tx *store.WriteTx) error {
		q := sqlcgen.New(tx)
		for _, row := range rows {
			params, err := browserPurgeParams(row)
			if err != nil {
				return err
			}
			if err := q.StageDesktopPartitionPurge(ctx, sqlcgen.StageDesktopPartitionPurgeParams(params)); err != nil {
				return err
			}
		}
		return nil
	})
}

func browserPurgeParams(row DesktopPartitionPurge) (sqlcgen.EnqueueDesktopPartitionPurgeParams, error) {
	if row.Generation > math.MaxInt64 {
		return sqlcgen.EnqueueDesktopPartitionPurgeParams{}, errors.New("store: desktop purge generation exceeds int64")
	}
	return sqlcgen.EnqueueDesktopPartitionPurgeParams{
		PurgeID:     row.ID,
		ProfileID:   row.ProfileID,
		WorkspaceID: row.WorkspaceID,
		Partition:   row.Partition,
		ProfileGen:  int64(row.Generation),
		RequestedAt: time.Now().UnixMilli(),
	}, nil
}

func (p BrowserPurges) FinishStage(ctx context.Context, ws string, commit bool) error {
	q := sqlcgen.New(p.DB)
	if commit {
		_, err := q.PromoteStagedDesktopPartitionPurges(ctx, ws)
		return err
	}
	_, err := q.DiscardStagedDesktopPartitionPurges(ctx, ws)
	return err
}

func (p BrowserPurges) StagedWorkspaces(ctx context.Context) ([]string, error) {
	return sqlcgen.New(p.DB).ListStagedDesktopPurgeWorkspaces(ctx)
}

func (p BrowserPurges) Enqueue(ctx context.Context, row DesktopPartitionPurge) error {
	params, err := browserPurgeParams(row)
	if err != nil {
		return err
	}
	return sqlcgen.New(p.DB).EnqueueDesktopPartitionPurge(ctx, params)
}

func (p BrowserPurges) Pending(ctx context.Context) ([]DesktopPartitionPurge, error) {
	rows, err := sqlcgen.New(p.DB).ListPendingDesktopPartitionPurges(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]DesktopPartitionPurge, 0, len(rows))
	for _, r := range rows {
		if r.ProfileGen < 0 {
			return nil, errors.New("store: desktop purge generation is negative")
		}
		out = append(
			out,
			DesktopPartitionPurge{
				ID:          r.PurgeID,
				ProfileID:   r.ProfileID,
				WorkspaceID: r.WorkspaceID,
				Partition:   r.Partition,
				Generation:  uint64(r.ProfileGen),
			},
		)
	}
	return out, nil
}

func (p BrowserPurges) Acknowledge(ctx context.Context, id string) error {
	_, err := sqlcgen.New(p.DB).AcknowledgeDesktopPartitionPurge(ctx, sqlcgen.AcknowledgeDesktopPartitionPurgeParams{
		PurgeID:        id,
		AcknowledgedAt: sql.NullInt64{Int64: time.Now().UnixMilli(), Valid: true},
	})
	return err
}

func (p BrowserPurges) WorkspaceExists(ctx context.Context, ws string) (bool, error) {
	_, err := sqlcgen.New(p.DB).GetWorkspace(ctx, ws)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (p BrowserPurges) PruneAcknowledged(ctx context.Context, cutoff int64) error {
	_, err := sqlcgen.New(p.DB).PruneAcknowledgedDesktopPartitionPurges(ctx, cutoff)
	return err
}
