package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// InsertSessionMessageReceiptTx returns zero on replay. Only a new sequence can emit an event.
func (g *SessionRepo) InsertSessionMessageReceiptTx(
	ctx context.Context,
	tx store.DBTX,
	r store.SessionMessageReceipt,
) (int64, error) {
	q := sqlcgen.New(tx)
	// Read the receiver in the same transaction. Queue entries have no workspace column.
	owner, err := q.GetAgentSkillEvidenceSession(ctx, r.ReceiverSessionID)
	if err != nil {
		return 0, err
	}
	if r.ReceiverWorkspaceID != "" && r.ReceiverWorkspaceID != owner.WorkspaceID {
		return 0, errors.New("store: message receiver workspace mismatch")
	}
	r.ReceiverWorkspaceID = owner.WorkspaceID
	seq, err := q.InsertSessionMessageReceipt(ctx, sqlcgen.InsertSessionMessageReceiptParams{
		ItemID:              r.ItemID,
		Kind:                r.Kind,
		CreatedAt:           store.FormatTimestamp(r.CreatedAt),
		ReceiverSessionID:   r.ReceiverSessionID,
		ReceiverWorkspaceID: r.ReceiverWorkspaceID,
		SenderKind:          r.SenderKind,
		SenderKey:           r.SenderKey,
		SenderComputerID:    r.SenderComputerID,
		SenderComputerName:  r.SenderComputerName,
		SenderSessionID:     r.SenderSessionID,
		SenderWorkspaceID:   r.SenderWorkspaceID,
		SenderProfileID:     r.SenderProfileID,
		SenderTitle:         r.SenderTitle,
		SenderAgentName:     r.SenderAgentName,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if commit, ok := tx.(*outboxSignalExecutor); ok && err == nil && seq > 0 {
		r.Seq = seq
		commit.messages = append(commit.messages, messageCommit{profile: owner.ProfileID, receipt: r})
	}
	return seq, err
}

func (g *SessionRepo) GetSessionMessageReceipt(
	ctx context.Context,
	itemID string,
) (store.SessionMessageReceipt, error) {
	row, err := g.readQueries.GetSessionMessageReceipt(ctx, itemID)
	if err != nil {
		return store.SessionMessageReceipt{}, err
	}
	return messageReceiptFromSQL(&row)
}

// ListSessionMessageReceipts restricts receivers before pagination. The viewer projection controls sender visibility.
func (g *SessionRepo) ListSessionMessageReceipts(
	ctx context.Context,
	filter store.SessionMessageReceiptQuery,
) ([]store.SessionMessageReceipt, error) {
	if err := filter.Scope.Validate(); err != nil {
		return nil, err
	}
	if filter.Limit < 1 || filter.AfterSeq < 0 || (filter.AllWorkspaces && len(filter.WorkspaceIDs) != 0) {
		return nil, errors.New("store: invalid message page or workspace selection")
	}
	ids, err := json.Marshal(filter.WorkspaceIDs)
	if err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListSessionMessageReceipts(ctx, sqlcgen.ListSessionMessageReceiptsParams{
		Since:         store.FormatTimestamp(filter.Since),
		AfterSeq:      filter.AfterSeq,
		PageSize:      int64(filter.Limit),
		AllProfiles:   filter.Scope.AllProfiles,
		ProfileID:     filter.Scope.ProfileID,
		AllWorkspaces: filter.AllWorkspaces,
		WorkspaceIds:  string(ids),
	})
	if err != nil {
		return nil, err
	}
	result := make([]store.SessionMessageReceipt, len(rows))
	for i := range rows {
		result[i], err = messageReceiptFromSQL(&rows[i])
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

func messageReceiptFromSQL(r *sqlcgen.SessionMessageReceipt) (store.SessionMessageReceipt, error) {
	created, err := store.ParseTimestamp(r.CreatedAt)
	if err != nil {
		return store.SessionMessageReceipt{}, err
	}
	return store.SessionMessageReceipt{
		Seq:                 r.Seq,
		ItemID:              r.ItemID,
		Kind:                r.Kind,
		CreatedAt:           created,
		ReceiverSessionID:   r.ReceiverSessionID,
		ReceiverWorkspaceID: r.ReceiverWorkspaceID,
		SenderKind:          r.SenderKind,
		SenderKey:           r.SenderKey,
		SenderComputerID:    r.SenderComputerID,
		SenderComputerName:  r.SenderComputerName,
		SenderSessionID:     r.SenderSessionID,
		SenderWorkspaceID:   r.SenderWorkspaceID,
		SenderProfileID:     r.SenderProfileID,
		SenderTitle:         r.SenderTitle,
		SenderAgentName:     r.SenderAgentName,
	}, nil
}

func (g *SessionRepo) DeleteOldSessionMessageReceipts(ctx context.Context, before time.Time) (int64, error) {
	return executeWriteQueryResult(
		ctx,
		g.repoBase,
		"globaldb.DeleteOldSessionMessageReceipts",
		func(ctx context.Context, q *sqlcgen.Queries) (int64, error) {
			return q.DeleteOldSessionMessageReceipts(ctx, store.FormatTimestamp(before))
		},
	)
}
