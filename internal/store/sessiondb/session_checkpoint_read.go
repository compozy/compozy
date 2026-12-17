package sessiondb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
	"github.com/compozy/compozy/internal/transcript"
)

func (s *SessionDB) ListCheckpoints(ctx context.Context, q string, before int64, limit int) ([]store.SessionCheckpoint, error) {
	return listCheckpoints(ctx, s.readDB, q, before, limit)
}

func listCheckpoints(ctx context.Context, db *sql.DB, q string, before int64, limit int) ([]store.SessionCheckpoint, error) {
	if before < 0 || limit <= 0 {
		return nil, errors.New("store: invalid checkpoint boundary or limit")
	}
	return queryCheckpoints(ctx, db, sqlcgen.ListSessionCheckpointsParams{
		SearchText:     store.LowerSessionCatalogSearchText(strings.TrimSpace(q)),
		BeforeSequence: before, RowLimit: int64(limit),
	})
}

func queryCheckpoints(
	ctx context.Context, db *sql.DB, params sqlcgen.ListSessionCheckpointsParams,
) ([]store.SessionCheckpoint, error) {
	if db == nil || ctx == nil {
		return nil, errors.New("store: checkpoint read requires a database and context")
	}
	rows, err := sqlcgen.New(db).ListSessionCheckpoints(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("store: list checkpoints: %w", err)
	}
	items := make([]store.SessionCheckpoint, 0, len(rows))
	for _, row := range rows {
		cp, err := projectedCheckpoint(row)
		if err != nil {
			return nil, err
		}
		items = append(items, cp)
	}
	return items, nil
}

func projectedCheckpoint(row sqlcgen.ListSessionCheckpointsRow) (store.SessionCheckpoint, error) {
	var message transcript.UIMessage
	if err := json.Unmarshal([]byte(row.MessageJson.String), &message); err != nil {
		return store.SessionCheckpoint{}, fmt.Errorf("store: decode checkpoint message: %w", err)
	}
	createdAt, err := store.ParseTimestamp(row.Timestamp)
	if err != nil {
		return store.SessionCheckpoint{}, err
	}
	cp := store.SessionCheckpoint{
		MessageID: row.MessageID.String, TurnID: row.TurnID, Sequence: row.StartSequence,
		CheckpointIndex: row.CheckpointIndex, DraftText: transcript.UIMessageText(message),
		FileState: "unavailable", CreatedAt: createdAt, UpdatedAt: createdAt,
	}
	for _, part := range message.Parts {
		if part.Type == transcript.UIMessagePartTypeFile {
			cp.AttachmentCount++
		}
	}
	if row.MidTurn != 0 {
		cp.UnavailableReason = "mid_turn_boundary"
	}
	return cp, nil
}
