package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"strings"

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
		(!strings.HasPrefix(prefix, "cmp:") && !strings.HasPrefix(prefix, "dev:")) {
		return store.ReplyWatch{}, sql.ErrNoRows
	}
	row, err := g.readQueries.GetRemoteReplyWatchByRequest(
		ctx,
		sqlcgen.GetRemoteReplyWatchByRequestParams{OwnerPrefix: ownerPrefix, RequestID: requestID},
	)
	if err != nil {
		return store.ReplyWatch{}, err
	}
	return replyWatchFromSQL(row)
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
		w, err := replyWatchFromSQL(row)
		if err != nil {
			return err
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
			return errors.New("store: the reply source differs from the watch target")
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
// A missing sender keeps the collector in closing until the target confirms the acknowledgement.
func (g *SessionRepo) CollectRemoteReply(ctx context.Context, id, watch string, revision int64, final bool,
	entry store.SessionInputQueueInsert, receipt store.SessionMessageReceipt) (bool, error) {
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
		if c.State != store.RemoteReplyWaiting || c.RemoteWatchID != watch || c.LastRevision+1 != revision {
			return nil
		}
		generation, err := q.GetSessionInputGeneration(ctx, c.SenderSessionID)
		gone := errors.Is(err, sql.ErrNoRows)
		if err != nil && !gone {
			return err
		}
		state := store.RemoteReplyWaiting
		if final || gone {
			state = store.RemoteReplyClosing
		}
		n, err := q.AdvanceRemoteReplyCollector(
			ctx,
			sqlcgen.AdvanceRemoteReplyCollectorParams{ID: id, WatchID: watch, Revision: revision, NextState: state},
		)
		if err != nil || n == 0 {
			return err
		}
		changed = true
		if gone {
			return nil
		}
		entry = entry.Normalize()
		if entry.SessionID != c.SenderSessionID || receipt.ReceiverSessionID != c.SenderSessionID {
			return errors.New("store: the reply receiver differs from the collector sender")
		}
		if err := validateReplyWakeInput(watch, entry); err != nil {
			return err
		}
		entry.SessionGeneration = generation
		if err := checkSessionInputQueueCap(ctx, tx, entry); err != nil {
			return err
		}
		if _, err := insertSessionInputQueueEntry(ctx, tx, entry); err != nil {
			return err
		}
		_, err = g.InsertSessionMessageReceiptTx(ctx, tx, receipt)
		return err
	})
	return changed && err == nil, err
}
