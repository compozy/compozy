package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const (
	restartNotePending   = "pending"
	restartNoteDelivered = "delivered"
)

func (g *SessionRepo) PromoteRestartNotes(ctx context.Context, id string, at time.Time) error {
	return g.executeWriteQuery(
		ctx,
		"globaldb.PromoteRestartNotes",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			if err := q.PromoteRestartNotes(ctx, sqlcgen.PromoteRestartNotesParams{
				RestartID: id, Stamp: store.FormatTimestamp(at),
			}); err != nil {
				return err
			}
			return q.PruneDeliveredRestartNotes(ctx)
		},
	)
}

func (g *SessionRepo) AddRestartNoteItems(
	ctx context.Context,
	restartID string,
	at time.Time,
	items map[string][]string,
) error {
	return g.executeWriteQuery(
		ctx,
		"globaldb.AddRestartNoteItems",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			for sessionID, refs := range items {
				for _, ref := range refs {
					if _, err := q.AddRestartNoteItem(ctx, sqlcgen.AddRestartNoteItemParams{
						SessionID: sessionID, RestartID: restartID, Stamp: store.FormatTimestamp(at), Item: ref,
					}); err != nil {
						return err
					}
				}
			}
			return nil
		},
	)
}

func (g *SessionRepo) AttachedRestartTurns(ctx context.Context) ([]store.RestartNoteTurn, error) {
	rows, err := g.readQueries.AttachedRestartTurns(ctx)
	if err != nil {
		return nil, err
	}
	turns := make([]store.RestartNoteTurn, 0, len(rows))
	for _, r := range rows {
		turns = append(turns, store.RestartNoteTurn{SessionID: r.SessionID, TurnID: r.TurnID})
	}
	return turns, nil
}

func (g *SessionRepo) AttachRestartNotes(ctx context.Context, turn store.RestartNoteTurn) ([]string, error) {
	// Most prompts have no note. Keep those dispatches off the writer.
	pending, err := g.readQueries.HasPendingRestartNotes(ctx, turn.SessionID)
	if err != nil || !pending {
		return nil, err
	}
	return executeWriteQueryResult(
		ctx,
		g.repoBase,
		"globaldb.AttachRestartNotes",
		func(ctx context.Context, q *sqlcgen.Queries) ([]string, error) {
			return q.AttachRestartNotes(ctx, sqlcgen.AttachRestartNotesParams{
				SessionID: turn.SessionID, TurnID: turn.TurnID, UpdatedAt: store.FormatTimestamp(g.now()),
			})
		},
	)
}

func (g *SessionRepo) SettleRestartNotes(ctx context.Context, turn store.RestartNoteTurn, completed bool) error {
	state := restartNotePending
	if completed {
		state = restartNoteDelivered
	}
	return g.executeWriteQuery(ctx, "globaldb.SettleRestartNotes", func(ctx context.Context, q *sqlcgen.Queries) error {
		return q.SettleRestartNotes(ctx, sqlcgen.SettleRestartNotesParams{
			SessionID: turn.SessionID, TurnID: turn.TurnID, State: state, Stamp: store.FormatTimestamp(g.now()),
		})
	})
}

func (g *SessionRepo) RestartNoteTerminal(
	ctx context.Context,
	sessionID, id string,
) (store.RestartNoteTerminal, error) {
	r, err := g.readQueries.RestartNoteTerminal(
		ctx,
		sqlcgen.RestartNoteTerminalParams{SessionID: sessionID, TerminalID: id},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return store.RestartNoteTerminal{}, nil
	}
	return store.RestartNoteTerminal{
		Run: int(
			r.Run,
		),
		State:             r.State,
		Command:           r.Command,
		Cwd:               r.Cwd,
		OutputState:       r.OutputState,
		NotRunnableReason: r.NotRunnableReason,
		Relaunch:          r.Relaunch,
		RelaunchReason:    r.RelaunchReason,
		ReadyJSON:         r.ReadyJson,
	}, err
}

func (g *SessionRepo) RestartNotePermission(ctx context.Context, sessionID, id string) (string, error) {
	title, err := g.readQueries.RestartNotePermission(
		ctx,
		sqlcgen.RestartNotePermissionParams{SessionID: sessionID, InteractionID: id},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return title, err
}
