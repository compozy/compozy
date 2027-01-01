package globaldb

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"

	"github.com/compozy/compozy/internal/agentmemory"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (r *InstanceRepo) ExtraMemorySources(k agentmemory.Key) (map[string][]agentmemory.Source, error) {
	rows, err := r.readQueries.ListExtraMemorySources(
		context.Background(),
		sqlcgen.ListExtraMemorySourcesParams{ProfileID: k.ProfileID, Origin: k.Origin, AgentName: k.Agent},
	)
	if err != nil {
		return nil, err
	}
	all := map[string][]agentmemory.Source{}
	for _, row := range rows {
		all[row.EntryDigest] = append(all[row.EntryDigest], agentmemory.Source{
			ImportID: row.ImportID, SessionID: row.SessionID, TurnID: row.TurnID,
			Quote: row.Quote, CreatedAt: row.CreatedAt,
		})
	}
	return all, nil
}

func (r *InstanceRepo) PendingMemoryKeys(ctx context.Context) ([]agentmemory.Key, error) {
	rows, err := r.readQueries.ListStagedMemoryKeys(ctx)
	if err != nil {
		return nil, err
	}
	keys := make([]agentmemory.Key, 0, len(rows))
	for _, row := range rows {
		keys = append(keys, agentmemory.Key{ProfileID: row.ProfileID, Origin: row.Origin, Agent: row.AgentName})
	}
	return keys, nil
}

func (r *InstanceRepo) MemoryChanges(k agentmemory.Key, staged bool) ([]agentmemory.Record, error) {
	state := "applied"
	if staged {
		state = "staged"
	}
	rows, err := r.readQueries.ListMemoryChanges(
		context.Background(),
		sqlcgen.ListMemoryChangesParams{ProfileID: k.ProfileID, Origin: k.Origin, AgentName: k.Agent, State: state},
	)
	if err != nil {
		return nil, err
	}
	records := make([]agentmemory.Record, len(rows))
	for i, row := range rows {
		item := &records[i]
		item.ID, item.Author, item.Kind, item.CreatedAt = row.ChangeID, row.Author, row.Kind, row.CreatedAt
		item.Undone, item.UndoOf = row.Undone != 0, row.UndoOf
		if err := errors.Join(json.Unmarshal([]byte(row.LinesJson), &item.Lines),
			json.Unmarshal([]byte(row.ArchiveJson), &item.Archive),
			json.Unmarshal([]byte(row.SourcesJson), &item.Sources)); err != nil {
			return nil, errors.New("cannot decode a memory change")
		}
	}
	return records, nil
}

func (r *InstanceRepo) StageMemoryChange(k agentmemory.Key, item *agentmemory.Record) error {
	lines, err := json.Marshal(item.Lines)
	if err != nil {
		return err
	}
	archive, err := json.Marshal(item.Archive)
	if err != nil {
		return err
	}
	sources, err := json.Marshal(item.Sources)
	if err != nil {
		return err
	}
	return r.executeWriteQuery(
		context.Background(),
		"stage memory change",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			return q.StageMemoryChange(ctx, sqlcgen.StageMemoryChangeParams{
				ProfileID:   k.ProfileID,
				Origin:      k.Origin,
				AgentName:   k.Agent,
				ChangeID:    item.ID,
				Author:      item.Author,
				Kind:        item.Kind,
				CreatedAt:   item.CreatedAt,
				UndoOf:      item.UndoOf,
				LinesJson:   string(lines),
				ArchiveJson: string(archive),
				SourcesJson: string(sources),
			})
		},
	)
}

func (r *InstanceRepo) DiscardMemoryChange(k agentmemory.Key, id string) error {
	return r.executeWriteQuery(
		context.Background(),
		"discard memory change",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			return q.DiscardMemoryChange(
				ctx,
				sqlcgen.DiscardMemoryChangeParams{
					ProfileID: k.ProfileID,
					Origin:    k.Origin,
					AgentName: k.Agent,
					ChangeID:  id,
				},
			)
		},
	)
}

func (r *InstanceRepo) ApplyMemoryChange(k agentmemory.Key, item *agentmemory.Record) error {
	return store.ExecuteWriteOperation(
		context.Background(),
		r.db,
		"apply memory change",
		func(ctx context.Context, tx *store.WriteTx) error {
			q := sqlcgen.New(tx)
			count, err := q.ApplyMemoryChange(
				ctx,
				sqlcgen.ApplyMemoryChangeParams{
					ProfileID: k.ProfileID,
					Origin:    k.Origin,
					AgentName: k.Agent,
					ChangeID:  item.ID,
				},
			)
			if err != nil {
				return err
			}
			if count != 1 {
				return agentmemory.ErrConflict
			}
			if item.UndoOf != "" {
				count, err = q.SetMemoryUndone(
					ctx,
					sqlcgen.SetMemoryUndoneParams{
						ProfileID: k.ProfileID,
						Origin:    k.Origin,
						AgentName: k.Agent,
						ChangeID:  item.UndoOf,
					},
				)
				if err != nil {
					return err
				}
				if count != 1 {
					return agentmemory.ErrAlreadyBack
				}
			}
			if err := r.applySourceDelta(ctx, q, k, &item.Sources); err != nil {
				return err
			}
			return q.TrimMemoryChanges(
				ctx,
				sqlcgen.TrimMemoryChangesParams{ProfileID: k.ProfileID, Origin: k.Origin, AgentName: k.Agent},
			)
		},
	)
}

func (r *InstanceRepo) applySourceDelta(
	ctx context.Context, q *sqlcgen.Queries, k agentmemory.Key, delta *agentmemory.SourceDelta,
) error {
	for id, sources := range delta.After {
		if err := replaceMemorySources(ctx, q, k, id, sources); err != nil {
			return err
		}
	}
	// A removal key uses the import ID in the turn slot for a source without a session.
	for id, sources := range delta.Mark {
		for _, source := range sources {
			if err := q.StartMemoryRemoval(ctx, sqlcgen.StartMemoryRemovalParams{
				ProfileID: k.ProfileID, Origin: k.Origin, AgentName: k.Agent, EntryDigest: id,
				SessionID: source.SessionID, TurnID: cmp.Or(source.TurnID, source.ImportID),
				RemovedAt: r.now().UnixMilli(),
			}); err != nil {
				return err
			}
		}
		if err := q.CompleteMemoryRemoval(
			ctx,
			sqlcgen.CompleteMemoryRemovalParams{
				ProfileID:   k.ProfileID,
				Origin:      k.Origin,
				AgentName:   k.Agent,
				EntryDigest: id,
			},
		); err != nil {
			return err
		}
	}
	for id, sources := range delta.Clear {
		for _, source := range sources {
			if err := q.ClearMemoryMark(
				ctx,
				sqlcgen.ClearMemoryMarkParams{
					ProfileID:   k.ProfileID,
					Origin:      k.Origin,
					AgentName:   k.Agent,
					EntryDigest: id,
					SessionID:   source.SessionID,
					TurnID:      cmp.Or(source.TurnID, source.ImportID),
				},
			); err != nil {
				return err
			}
		}
	}
	return nil
}

func replaceMemorySources(
	ctx context.Context,
	q *sqlcgen.Queries,
	k agentmemory.Key,
	id string,
	sources []agentmemory.Source,
) error {
	if err := q.DeleteExtraMemorySources(
		ctx,
		sqlcgen.DeleteExtraMemorySourcesParams{
			ProfileID:   k.ProfileID,
			Origin:      k.Origin,
			AgentName:   k.Agent,
			EntryDigest: id,
		},
	); err != nil {
		return err
	}
	// The original table stores only session provenance. Import-only notes
	// start at position zero in the ordered source table.
	if len(sources) == 0 || sources[0].ImportID != "" {
		if err := q.DeleteMemoryOrigin(ctx, sqlcgen.DeleteMemoryOriginParams{
			ProfileID: k.ProfileID, Origin: k.Origin, AgentName: k.Agent, EntryDigest: id,
		}); err != nil {
			return err
		}
	} else {
		first := sources[0]
		if err := q.SetMemoryOrigin(
			ctx,
			sqlcgen.SetMemoryOriginParams{ProfileID: k.ProfileID, Origin: k.Origin, AgentName: k.Agent, EntryDigest: id,
				SessionID: first.SessionID, TurnID: first.TurnID, Quote: first.Quote, CreatedAt: first.CreatedAt},
		); err != nil {
			return err
		}
		sources = sources[1:]
	}
	for i, source := range sources {
		if err := q.AddExtraMemorySource(
			ctx,
			sqlcgen.AddExtraMemorySourceParams{ProfileID: k.ProfileID, Origin: k.Origin, AgentName: k.Agent,
				EntryDigest: id, Position: int64(i), ImportID: source.ImportID,
				SessionID: source.SessionID, TurnID: source.TurnID,
				Quote: source.Quote, CreatedAt: source.CreatedAt},
		); err != nil {
			return err
		}
	}
	return nil
}

func (r *InstanceRepo) RetireMemory(k agentmemory.Key) error {
	return store.ExecuteWriteOperation(
		context.Background(),
		r.db,
		"retire agent memory",
		func(ctx context.Context, tx *store.WriteTx) error {
			q := sqlcgen.New(tx)
			return errors.Join(
				q.RetireMemoryChanges(
					ctx,
					sqlcgen.RetireMemoryChangesParams{ProfileID: k.ProfileID, Origin: k.Origin, AgentName: k.Agent},
				),
				q.RetireMemoryExtraSources(
					ctx,
					sqlcgen.RetireMemoryExtraSourcesParams{
						ProfileID: k.ProfileID,
						Origin:    k.Origin,
						AgentName: k.Agent,
					},
				),
				q.RetireMemoryOrigins(
					ctx,
					sqlcgen.RetireMemoryOriginsParams{ProfileID: k.ProfileID, Origin: k.Origin, AgentName: k.Agent},
				),
				q.RetireMemoryRemoved(
					ctx,
					sqlcgen.RetireMemoryRemovedParams{ProfileID: k.ProfileID, Origin: k.Origin, AgentName: k.Agent},
				),
				q.RetireMemoryTidy(
					ctx,
					sqlcgen.RetireMemoryTidyParams{ProfileID: k.ProfileID, Origin: k.Origin, AgentName: k.Agent},
				),
			)
		},
	)
}

func (r *InstanceRepo) LastMemoryTidy(k agentmemory.Key) (string, error) {
	value, err := r.readQueries.LastMemoryTidy(
		context.Background(),
		sqlcgen.LastMemoryTidyParams{ProfileID: k.ProfileID, Origin: k.Origin, AgentName: k.Agent},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return value, err
}

func (r *InstanceRepo) SetMemoryTidy(k agentmemory.Key, value string, now int64) error {
	return r.executeWriteQuery(
		context.Background(),
		"record memory maintenance",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			return q.SetMemoryTidy(
				ctx,
				sqlcgen.SetMemoryTidyParams{
					ProfileID: k.ProfileID,
					Origin:    k.Origin,
					AgentName: k.Agent,
					Digest:    value,
					LastRun:   now,
				},
			)
		},
	)
}
