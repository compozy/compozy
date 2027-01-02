package globaldb

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// GetRemoteReplyWatchByRequest uses the verified owner prefix, including the slash before the session ID.
func (g *SessionRepo) GetRemoteReplyWatchByRequest(
	ctx context.Context,
	ownerPrefix, requestID string,
) (store.ReplyWatch, error) {
	prefix, tail, ok := strings.Cut(ownerPrefix, "/")
	if !ok || tail != "" || len(prefix) <= 4 ||
		!isRemoteSenderKey(prefix) {
		return store.ReplyWatch{}, sql.ErrNoRows
	}
	row, err := g.readQueries.GetRemoteReplyWatchByRequest(
		ctx,
		sqlcgen.GetRemoteReplyWatchByRequestParams{OwnerPrefix: ownerPrefix, RequestID: requestID},
	)
	if err != nil {
		return store.ReplyWatch{}, err
	}
	return replyWatchFromSQL(&row)
}

// DeliverRemoteReplyWatch commits the next revision and the watch transition together.
// The caller supplies the last observed revision. A concurrent delivery returns zero.
func (g *SessionRepo) DeliverRemoteReplyWatch(
	ctx context.Context,
	id string,
	previous int64,
	from remoteproto.ReplySource,
) (int64, error) {
	var revision int64
	err := g.withImmediateTransaction(ctx, "deliver remote reply", func(tx globalSQLExecutor) error {
		q := sqlcgen.New(tx)
		next, err := q.IncrementRemoteReplyRevision(
			ctx,
			sqlcgen.IncrementRemoteReplyRevisionParams{ID: id, LastRevision: previous},
		)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		row, err := q.GetReplyWatch(ctx, id)
		if err != nil {
			return err
		}
		w, err := replyWatchFromSQL(&row)
		if err != nil {
			return err
		}
		from, err = resolveReplySource(ctx, q, &w, from)
		if err != nil {
			return err
		}
		if err := q.SaveRemoteReplySource(ctx, sqlcgen.SaveRemoteReplySourceParams{
			ID:              id,
			FromWorkspaceID: from.WorkspaceID,
			FromProfileID:   from.ProfileID,
			FromTitle:       from.Title,
			FromAgentName:   from.AgentName,
		}); err != nil {
			return err
		}
		interim := w.InterimWait != ""
		if err := g.InsertRemoteReplyOutboxTx(ctx, tx, store.RemoteReplyOutbox{
			WatchID: id, Revision: next, Hop: w.Hop, Interim: interim, Final: !interim, Outcome: w.Outcome,
			ReplyText: w.ReplyText, ReplyTruncated: w.ReplyTruncated, CreatedAt: g.now(),
			FromSessionID: from.SessionID, FromWorkspaceID: from.WorkspaceID, FromProfileID: from.ProfileID,
			FromAgentName: from.AgentName, FromTitle: from.Title,
		}); err != nil {
			return err
		}
		changed, err := g.finishReplyWatchDelivery(ctx, q, w, "")
		if err != nil {
			return err
		}
		if changed != 1 {
			return errors.New("store: the remote watch changed during delivery")
		}
		revision = next
		return nil
	})
	if err != nil {
		return 0, err
	}
	return revision, nil
}

// CollectRemoteReply commits a contiguous revision, the sender wake and its receipt together.
// A missing sender leaves only the acknowledgement until its deadline.
func (g *SessionRepo) CollectRemoteReply(
	ctx context.Context,
	id string,
	r *remoteproto.RemoteReply,
	ackDeadline time.Time,
	entry store.SessionInputQueueInsert,
	receipt store.SessionMessageReceipt,
) (bool, error) {
	var changed bool
	err := g.withImmediateTransaction(ctx, "collect remote reply", func(tx globalSQLExecutor) error {
		q := sqlcgen.New(tx)
		c, err := q.GetRemoteReplyCollector(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		watch, revision := r.WatchID, r.Revision
		if c.State != store.RemoteReplyWaiting || c.RemoteWatchID != watch || c.LastRevision+1 != revision {
			return nil
		}
		sender, err := q.RemoteReplySender(ctx, c.SenderSessionID)
		gone := errors.Is(err, sql.ErrNoRows)
		if err != nil && !gone {
			return err
		}
		state := store.RemoteReplyWaiting
		if r.Final || gone {
			c.ExpiresAt = store.FormatTimestamp(ackDeadline)
			state = store.RemoteReplyClosing
		}
		n, err := q.AdvanceRemoteReplyCollector(
			ctx,
			sqlcgen.AdvanceRemoteReplyCollectorParams{
				ID:        id,
				WatchID:   watch,
				Hop:       int64(r.Hop),
				ExpiresAt: c.ExpiresAt,
				Revision:  revision,
				NextState: state,
			},
		)
		if err != nil || n == 0 {
			return err
		}
		changed = true
		if gone {
			return nil
		}
		receipt.ItemID = store.SessionAnswerReceiptID(store.RemoteReplyWatchID(c.TargetComputerID, watch), revision)
		wakeID := store.RemoteReplyWakeID(c.TargetComputerID, watch, revision)
		receipt.Kind = answerReceiptKind
		return g.insertCollectedWake(ctx, tx, sender, c.SenderSessionID, wakeID, entry, receipt)
	})
	return changed && err == nil, err
}

func (g *SessionRepo) insertCollectedWake(ctx context.Context, tx store.DBTX, sender sqlcgen.RemoteReplySenderRow,
	id, watch string, entry store.SessionInputQueueInsert, receipt store.SessionMessageReceipt) error {
	entry = entry.Normalize()
	if entry.SessionID != id || receipt.ReceiverSessionID != id {
		return errors.New("store: the reply receiver differs from the collector sender")
	}
	if err := validateReplyWakeInput(watch, entry); err != nil {
		return err
	}
	receipt.ReceiverWorkspaceID = sender.WorkspaceID
	seq, err := g.InsertSessionMessageReceiptTx(ctx, tx, receipt)
	if err != nil || seq == 0 {
		return err
	}
	entry.SessionGeneration = sender.InputGeneration
	if err := checkSessionInputQueueCap(ctx, tx, entry); err != nil {
		return err
	}
	_, err = insertSessionInputQueueEntry(ctx, tx, entry)
	return err
}

// EndRemoteReplyCollector fences failure, closure and local timeout against a concurrent bind or delivery.
// A local timeout has a wake but no revision to acknowledge on the target.
func (g *SessionRepo) EndRemoteReplyCollector(ctx context.Context, c store.RemoteReplyCollector, absentBefore time.Time,
	entry store.SessionInputQueueInsert, receipt store.SessionMessageReceipt) (bool, error) {
	var changed bool
	err := g.withImmediateTransaction(ctx, "end remote reply collector", func(tx globalSQLExecutor) error {
		q := sqlcgen.New(tx)
		n, err := q.RemoveRemoteReplyCollector(
			ctx,
			sqlcgen.RemoveRemoteReplyCollectorParams{
				ID:           c.ID,
				State:        c.State,
				LastRevision: c.LastRevision,
				AbsentBefore: store.FormatNullableTimestamp(absentBefore),
			},
		)
		if err != nil || n == 0 {
			return err
		}
		changed = true
		if entry.ID == "" {
			return nil
		}
		sender, err := q.RemoteReplySender(ctx, c.SenderSessionID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		wakeID := store.RemoteReplyWakeID(c.TargetComputerID, cmp.Or(c.RemoteWatchID, c.ID), c.LastRevision+1)
		return g.insertCollectedWake(ctx, tx, sender, c.SenderSessionID, wakeID, entry, receipt)
	})
	return changed && err == nil, err
}

func (g *SessionRepo) CloseRemoteReplyCollector(ctx context.Context, c store.RemoteReplyCollector) error {
	return g.executeWriteQuery(
		ctx,
		"globaldb.CloseRemoteReplyCollector",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			_, err := q.CloseRemoteReplyCollector(
				ctx,
				sqlcgen.CloseRemoteReplyCollectorParams{
					ID:           c.ID,
					ExpiresAt:    store.FormatTimestamp(c.ExpiresAt),
					State:        c.State,
					LastRevision: c.LastRevision,
				},
			)
			return err
		},
	)
}

func resolveReplySource(
	ctx context.Context, q *sqlcgen.Queries, w *store.ReplyWatch, from remoteproto.ReplySource,
) (remoteproto.ReplySource, error) {
	if from.SessionID == "" {
		target, readErr := q.RemoteReplySource(ctx, w.TargetSessionID)
		if readErr == nil {
			from = remoteproto.ReplySource{
				SessionID:   w.TargetSessionID,
				WorkspaceID: target.WorkspaceID,
				ProfileID:   target.ProfileID,
				AgentName:   target.AgentName,
				Title:       target.Name.String,
			}
		} else if !errors.Is(readErr, sql.ErrNoRows) {
			return remoteproto.ReplySource{}, readErr
		}
	}
	if from.SessionID == "" {
		from = remoteproto.ReplySource{
			SessionID:   w.TargetSessionID,
			WorkspaceID: w.FromWorkspaceID,
			ProfileID:   w.FromProfileID,
			AgentName:   w.FromAgentName,
			Title:       w.FromTitle,
		}
	}
	if from.SessionID != w.TargetSessionID {
		return remoteproto.ReplySource{}, errors.New("store: the reply source differs from the watch target")
	}
	return from, nil
}

// DeliverRemoteInteraction keeps the watch armed for the rest of the turn.
// The conditional update checks that the request is still open under the write lock.
func (g *SessionRepo) DeliverRemoteInteraction(
	ctx context.Context, w *store.ReplyWatch, request *store.PendingInteraction, text string,
) (bool, error) {
	var added bool
	err := g.withImmediateTransaction(ctx, "deliver remote interaction", func(tx globalSQLExecutor) error {
		q := sqlcgen.New(tx)
		revision, err := q.RecordRemoteReplyInteraction(ctx, sqlcgen.RecordRemoteReplyInteractionParams{
			WatchID: w.ID, InteractionID: request.InteractionID, TurnID: request.TurnID,
		})
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		from, err := resolveReplySource(ctx, q, w, remoteproto.ReplySource{})
		if err != nil {
			return err
		}
		added = true
		return g.InsertRemoteReplyOutboxTx(ctx, tx, store.RemoteReplyOutbox{
			WatchID: w.ID, Revision: revision, Hop: w.Hop, Interim: true, Outcome: request.Kind,
			ReplyText: text, CreatedAt: g.now(),
			FromSessionID: from.SessionID, FromWorkspaceID: from.WorkspaceID, FromProfileID: from.ProfileID,
			FromAgentName: from.AgentName, FromTitle: from.Title,
		})
	})
	return added && err == nil, err
}
