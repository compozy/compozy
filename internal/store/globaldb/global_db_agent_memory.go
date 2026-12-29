package globaldb

import (
	"context"
	"database/sql"
	"time"

	"github.com/compozy/compozy/internal/agentmemory"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var _ agentmemory.Ledger = (*InstanceRepo)(nil)

func (r *InstanceRepo) MemoryOrigins(k agentmemory.Key) (map[string]agentmemory.Source, error) {
	rows, err := r.readQueries.ListMemoryOrigins(context.Background(), sqlcgen.ListMemoryOriginsParams{
		ProfileID: k.ProfileID, Origin: k.Origin, AgentName: k.Agent,
	})
	if err != nil {
		return nil, err
	}
	out := make(map[string]agentmemory.Source, len(rows))
	for _, row := range rows {
		var previous *string
		if row.PendingReplace.Valid {
			previous = &row.PendingReplace.String
		}
		out[row.EntryDigest] = agentmemory.Source{
			PendingReplace: previous,
			SessionID:      row.SessionID,
			TurnID:         row.TurnID,
			Quote:          row.Quote,
			CreatedAt:      row.CreatedAt,
		}
	}
	return out, nil
}

func (r *InstanceRepo) RemovedMemoryDigests(k agentmemory.Key) ([]string, error) {
	return r.readQueries.ListRemovedMemoryDigests(context.Background(), sqlcgen.ListRemovedMemoryDigestsParams{
		ProfileID: k.ProfileID, Origin: k.Origin, AgentName: k.Agent,
	})
}

func (r *InstanceRepo) MemoryIntents(k agentmemory.Key) (map[string]string, error) {
	rows, err := r.readQueries.ListMemoryIntents(context.Background(), sqlcgen.ListMemoryIntentsParams{
		ProfileID: k.ProfileID, Origin: k.Origin, AgentName: k.Agent,
	})
	if err != nil {
		return nil, err
	}
	keys := make(map[string]string, len(rows))
	for _, row := range rows {
		keys[row.EntryDigest] = row.TargetDigest
	}
	return keys, nil
}

func (r *InstanceRepo) DiscardMemoryEdit(k agentmemory.Key, id string) error {
	return r.executeWriteQuery(
		context.Background(),
		"discard unpublished memory edit",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			return q.DiscardMemoryEdit(ctx, sqlcgen.DiscardMemoryEditParams{
				ProfileID: k.ProfileID, Origin: k.Origin, AgentName: k.Agent, EntryDigest: id,
			})
		},
	)
}

func (r *InstanceRepo) MemoryRemoved(k agentmemory.Key, source agentmemory.Source) (bool, error) {
	count, err := r.readQueries.MemoryTurnRemoved(context.Background(), sqlcgen.MemoryTurnRemovedParams{
		ProfileID: k.ProfileID,
		Origin:    k.Origin,
		AgentName: k.Agent,
		SessionID: source.SessionID,
		TurnID:    source.TurnID,
	})
	return count > 0, err
}

func (r *InstanceRepo) BeginMemoryRemoval(
	k agentmemory.Key,
	entries map[string]agentmemory.Source,
	target string,
) error {
	return store.ExecuteWriteOperation(
		context.Background(),
		r.db,
		"record memory removal",
		func(ctx context.Context, tx *store.WriteTx) error {
			q := sqlcgen.New(tx)
			for digest, source := range entries {
				if err := q.StartMemoryRemoval(ctx, sqlcgen.StartMemoryRemovalParams{
					ProfileID:    k.ProfileID,
					Origin:       k.Origin,
					AgentName:    k.Agent,
					EntryDigest:  digest,
					SessionID:    source.SessionID,
					TurnID:       source.TurnID,
					RemovedAt:    r.now().UnixMilli(),
					TargetDigest: target,
				}); err != nil {
					return err
				}
			}
			return nil
		},
	)
}

// CommitMemoryOrigin updates provenance after the Markdown write. An empty next digest completes a deletion.
func (r *InstanceRepo) CommitMemoryOrigin(k agentmemory.Key, old, next string, source agentmemory.Source) error {
	return store.ExecuteWriteOperation(
		context.Background(),
		r.db,
		"commit memory origin",
		func(ctx context.Context, tx *store.WriteTx) error {
			q := sqlcgen.New(tx)
			if old != "" {
				if err := q.DeleteMemoryOrigin(ctx, sqlcgen.DeleteMemoryOriginParams{
					ProfileID: k.ProfileID, Origin: k.Origin, AgentName: k.Agent, EntryDigest: old,
				}); err != nil {
					return err
				}
			}
			if next == "" {
				return q.CompleteMemoryRemoval(ctx, sqlcgen.CompleteMemoryRemovalParams{
					ProfileID: k.ProfileID, Origin: k.Origin, AgentName: k.Agent, EntryDigest: old,
				})
			}
			var pending sql.NullString
			if source.PendingReplace != nil {
				pending = sql.NullString{String: *source.PendingReplace, Valid: true}
			}
			return q.SetMemoryOrigin(ctx, sqlcgen.SetMemoryOriginParams{
				PendingReplace: pending,
				ProfileID:      k.ProfileID,
				Origin:         k.Origin,
				AgentName:      k.Agent,
				EntryDigest:    next,
				SessionID:      source.SessionID,
				TurnID:         source.TurnID,
				Quote:          source.Quote,
				CreatedAt:      source.CreatedAt,
			})
		},
	)
}

func (r *InstanceRepo) PruneMemoryRemovals(ctx context.Context, now time.Time) error {
	return store.ExecuteWriteOperation(
		ctx,
		r.db,
		"prune memory removals",
		func(ctx context.Context, tx *store.WriteTx) error {
			return sqlcgen.New(tx).PruneMemoryRemovals(ctx, now.Add(-180*24*time.Hour).UnixMilli())
		},
	)
}
