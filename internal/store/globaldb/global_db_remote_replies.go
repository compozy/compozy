package globaldb

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// InsertRemoteReplyCollector returns the original collector, including its request ID, on retry.
func (g *SessionRepo) InsertRemoteReplyCollector(
	ctx context.Context,
	c store.RemoteReplyCollector,
) (store.RemoteReplyCollector, error) {
	var row store.RemoteReplyCollector
	err := g.withImmediateTransaction(ctx, "insert remote reply collector", func(tx globalSQLExecutor) error {
		var err error
		row, err = g.InsertRemoteReplyCollectorTx(ctx, tx, c)
		return err
	})
	if err != nil {
		return store.RemoteReplyCollector{}, err
	}
	return row, nil
}

func (g *SessionRepo) InsertRemoteReplyCollectorTx(
	ctx context.Context, tx store.DBTX, c store.RemoteReplyCollector,
) (store.RemoteReplyCollector, error) {
	if c.ID == "" || c.SenderSessionID == "" || c.TargetComputerID == "" || c.TargetAddress == "" ||
		c.MessageID == "" ||
		c.TargetSessionID != "" ||
		c.RemoteWatchID != "" ||
		c.LastRevision != 0 ||
		(c.State != "" && c.State != store.RemoteReplySending) ||
		c.CreatedAt.IsZero() ||
		!c.ExpiresAt.After(c.CreatedAt) {
		return store.RemoteReplyCollector{}, errors.New("store: invalid initial reply collector")
	}
	q := sqlcgen.New(tx)
	inserted, err := q.InsertRemoteReplyCollector(ctx, sqlcgen.InsertRemoteReplyCollectorParams{
		ID:               c.ID,
		SenderSessionID:  c.SenderSessionID,
		TargetComputerID: c.TargetComputerID,
		TargetAddress:    c.TargetAddress,
		MessageID:        c.MessageID,
		Hop:              int64(c.Hop),
		SentAs:           c.SentAs,
		ExpiresAt:        store.FormatTimestamp(c.ExpiresAt),
		CreatedAt:        store.FormatTimestamp(c.CreatedAt),
	})
	if err != nil {
		return store.RemoteReplyCollector{}, err
	}
	row := c
	row.State = store.RemoteReplySending
	if inserted == 0 {
		row, err = collectorFromSQL(q.FindRemoteReplyCollector(ctx, sqlcgen.FindRemoteReplyCollectorParams{
			SenderSessionID: c.SenderSessionID, SentAs: c.SentAs, TargetComputerID: c.TargetComputerID,
			TargetAddress: c.TargetAddress, MessageID: c.MessageID,
		}))
	}
	if err != nil || row.State != store.RemoteReplySending {
		return row, err
	}
	// Reuse the durable request ID. Count each possible admission before the send.
	err = q.RecordRemoteReplyAttempt(ctx, sqlcgen.RecordRemoteReplyAttemptParams{
		CollectorID: row.ID, Hop: int64(c.Hop), LastAttemptAt: store.FormatTimestamp(c.CreatedAt),
	})
	return row, err
}

func (g *SessionRepo) RefuseRemoteReplyAttempt(ctx context.Context, id string, hop int) error {
	return g.withImmediateTransaction(ctx, "refuse remote reply attempt", func(tx globalSQLExecutor) error {
		q := sqlcgen.New(tx)
		if err := q.RefuseRemoteReplyAttempt(
			ctx,
			sqlcgen.RefuseRemoteReplyAttemptParams{CollectorID: id, Hop: int64(hop)},
		); err != nil {
			return err
		}
		return q.DeleteRefusedRemoteReplyCollector(ctx, id)
	})
}

func (g *SessionRepo) GetRemoteReplyCollector(ctx context.Context, id string) (store.RemoteReplyCollector, error) {
	return collectorFromSQL(g.readQueries.GetRemoteReplyCollector(ctx, id))
}

func (g *SessionRepo) FindRemoteReplyCollector(
	ctx context.Context,
	route remoteproto.ReplyRoute,
	sender, address, message string,
) (store.RemoteReplyCollector, error) {
	return collectorFromSQL(g.readQueries.FindRemoteReplyCollector(ctx, sqlcgen.FindRemoteReplyCollectorParams{
		TargetComputerID: string(route.Computer), SentAs: string(route.SentAs), SenderSessionID: sender,
		TargetAddress: address, MessageID: message,
	}))
}

func collectorFromSQL(c sqlcgen.RemoteReplyCollector, err error) (store.RemoteReplyCollector, error) {
	if err != nil {
		return store.RemoteReplyCollector{}, err
	}
	created, err := store.ParseTimestamp(c.CreatedAt)
	if err != nil {
		return store.RemoteReplyCollector{}, err
	}
	expires, err := store.ParseTimestamp(c.ExpiresAt)
	if err != nil {
		return store.RemoteReplyCollector{}, err
	}
	return store.RemoteReplyCollector{
		Hop:              int(c.Hop),
		SentAs:           c.SentAs,
		ExpiresAt:        expires,
		ID:               c.ID,
		SenderSessionID:  c.SenderSessionID,
		TargetComputerID: c.TargetComputerID,
		TargetAddress:    c.TargetAddress,
		TargetSessionID:  c.TargetSessionID,
		MessageID:        c.MessageID,
		CreatedAt:        created,
		RemoteWatchID:    c.RemoteWatchID,
		State:            c.State,
		LastRevision:     c.LastRevision,
	}, nil
}

func (g *SessionRepo) ListRemoteReplyCollectors(
	ctx context.Context,
	f store.RemoteReplyCollectorQuery,
) ([]store.RemoteReplyCollector, error) {
	if f.Limit < 1 {
		return nil, errors.New("store: the collector page size must be positive")
	}
	rows, err := g.readQueries.ListRemoteReplyCollectors(ctx, sqlcgen.ListRemoteReplyCollectorsParams{
		Computer: f.TargetComputerID, Sender: f.SenderSessionID, AfterID: f.AfterID, PageSize: int64(f.Limit),
	})
	if err != nil {
		return nil, err
	}
	return mapRemoteReplyCollectors(rows)
}

func (g *SessionRepo) ListWaitingRemoteReplyCollectors(
	ctx context.Context,
	route remoteproto.ReplyRoute,
	after string,
	limit int,
) ([]store.RemoteReplyCollector, error) {
	if limit < 1 {
		return nil, errors.New("store: the collector page size must be positive")
	}
	rows, err := g.readQueries.ListWaitingRemoteReplyCollectors(ctx, sqlcgen.ListWaitingRemoteReplyCollectorsParams{
		TargetComputerID: string(route.Computer), SentAs: string(route.SentAs), ID: after, Limit: int64(limit),
	})
	if err != nil {
		return nil, err
	}
	return mapRemoteReplyCollectors(rows)
}

func mapRemoteReplyCollectors(rows []sqlcgen.RemoteReplyCollector) ([]store.RemoteReplyCollector, error) {
	var err error
	result := make([]store.RemoteReplyCollector, len(rows))
	for i := range rows {
		result[i], err = collectorFromSQL(rows[i], nil)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

func (g *SessionRepo) BindRemoteReplyCollector(ctx context.Context, id, watch, target string) (bool, error) {
	if target == "" || watch == "" {
		return false, errors.New("store: the remote watch ID is empty")
	}
	n, err := executeWriteQueryResult(
		ctx,
		g.repoBase,
		"globaldb.BindRemoteReplyCollector",
		func(ctx context.Context, q *sqlcgen.Queries) (int64, error) {
			return q.BindRemoteReplyCollector(
				ctx,
				sqlcgen.BindRemoteReplyCollectorParams{ID: id, RemoteWatchID: watch, TargetSessionID: target},
			)
		},
	)
	return n == 1, err
}

func (g *SessionRepo) DeleteRemoteReplyCollector(ctx context.Context, id string) error {
	return g.executeWriteQuery(
		ctx,
		"globaldb.DeleteRemoteReplyCollector",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			_, err := q.DeleteRemoteReplyCollector(ctx, id)
			return err
		},
	)
}

func (g *SessionRepo) DeleteOldRemoteReplyCollectors(ctx context.Context, before time.Time) (int64, error) {
	return executeWriteQueryResult(
		ctx,
		g.repoBase,
		"globaldb.DeleteOldRemoteReplyCollectors",
		func(ctx context.Context, q *sqlcgen.Queries) (int64, error) {
			return q.DeleteOldRemoteReplyCollectors(ctx, store.FormatTimestamp(before))
		},
	)
}

func (g *SessionRepo) InsertRemoteReplyOutboxTx(ctx context.Context, tx store.DBTX, r store.RemoteReplyOutbox) error {
	return sqlcgen.New(tx).InsertRemoteReplyOutbox(ctx, sqlcgen.InsertRemoteReplyOutboxParams{
		WatchID:         r.WatchID,
		Revision:        r.Revision,
		Hop:             int64(r.Hop),
		FromSessionID:   r.FromSessionID,
		FromWorkspaceID: r.FromWorkspaceID,
		FromProfileID:   r.FromProfileID,
		FromAgentName:   r.FromAgentName,
		FromTitle:       r.FromTitle,
		Final:           boolToInt64(r.Final),
		Interim:         boolToInt64(r.Interim),
		Outcome:         r.Outcome,
		ReplyText:       r.ReplyText,
		ReplyTruncated:  boolToInt64(r.ReplyTruncated),
		CreatedAt:       store.FormatTimestamp(r.CreatedAt),
	})
}

func (g *SessionRepo) ListRemoteReplyOutbox(
	ctx context.Context,
	watch string,
	after int64,
	limit int,
) ([]store.RemoteReplyOutbox, error) {
	if limit < 1 || after < 0 {
		return nil, errors.New("store: invalid reply cursor or page size")
	}
	rows, err := g.readQueries.ListRemoteReplyOutbox(ctx, sqlcgen.ListRemoteReplyOutboxParams{
		WatchID: watch, Revision: after, Limit: int64(limit),
	})
	if err != nil {
		return nil, err
	}
	result := make([]store.RemoteReplyOutbox, len(rows))
	for i, r := range rows {
		created, err := store.ParseTimestamp(r.CreatedAt)
		if err != nil {
			return nil, err
		}
		result[i] = store.RemoteReplyOutbox{
			WatchID: r.WatchID, Revision: r.Revision, Hop: int(r.Hop),
			FromSessionID: r.FromSessionID, FromWorkspaceID: r.FromWorkspaceID, FromProfileID: r.FromProfileID,
			FromAgentName: r.FromAgentName, FromTitle: r.FromTitle,
			Final: r.Final != 0, Interim: r.Interim != 0,
			Outcome: r.Outcome, ReplyText: r.ReplyText, ReplyTruncated: r.ReplyTruncated != 0, CreatedAt: created,
		}
	}
	return result, nil
}

func (g *SessionRepo) AckRemoteReplyOutbox(ctx context.Context, watch string, revision int64) error {
	return g.executeWriteQuery(
		ctx,
		"globaldb.AckRemoteReplyOutbox",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			return q.AckRemoteReplyOutbox(ctx, sqlcgen.AckRemoteReplyOutboxParams{WatchID: watch, Revision: revision})
		},
	)
}

func (g *SessionRepo) DeleteOldRemoteReplyOutbox(ctx context.Context, before time.Time) (int64, error) {
	return executeWriteQueryResult(
		ctx,
		g.repoBase,
		"globaldb.DeleteOldRemoteReplyOutbox",
		func(ctx context.Context, q *sqlcgen.Queries) (int64, error) {
			return q.DeleteOldRemoteReplyOutbox(ctx, store.FormatTimestamp(before))
		},
	)
}
