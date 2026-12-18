package sessiondb

import (
	"cmp"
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

func (s *SessionDB) ListCheckpoints(
	ctx context.Context,
	q string,
	before int64,
	limit int,
) ([]store.SessionCheckpoint, error) {
	if s == nil {
		return nil, errors.New("store: session database is required")
	}
	return listCheckpoints(ctx, s.readDB, q, before, limit)
}

func listCheckpoints(
	ctx context.Context,
	db *sql.DB,
	q string,
	before int64,
	limit int,
) ([]store.SessionCheckpoint, error) {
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
	cp, err := storedCheckpoint(sqlcgen.SessionCheckpoint{
		MessageID: row.MessageID.String, TurnID: row.TurnID, Sequence: row.StartSequence,
		CheckoutIdentityJson: row.CheckoutIdentityJson,
		CheckoutRoot:         row.CheckoutRoot, HeadSha: row.HeadSha, BaselineTreeOid: row.BaselineTreeOid,
		BaselineRef: row.BaselineRef, AfterTreeOid: row.AfterTreeOid, AfterRef: row.AfterRef,
		FileState: row.FileState, UnavailableReason: row.UnavailableReason,
		SkippedPathsJson: row.SkippedPathsJson, BaselineIgnoreRulesJson: row.BaselineIgnoreRulesJson,
		FilesChanged: row.FilesChanged, Insertions: row.Insertions, Deletions: row.Deletions,
		ChangedFilesJson: row.ChangedFilesJson, CreatedAt: cmp.Or(row.CreatedAt, row.Timestamp),
		UpdatedAt: cmp.Or(row.UpdatedAt, row.Timestamp),
	})
	if err != nil {
		return store.SessionCheckpoint{}, err
	}
	cp.CheckpointIndex = row.CheckpointIndex
	cp.DraftText = transcript.UIMessageText(message)
	for _, part := range message.Parts {
		if part.Type == transcript.UIMessagePartTypeFile {
			cp.AttachmentCount++
		}
	}
	if row.MidTurn != 0 {
		cp.FileState = "unavailable"
		cp.UnavailableReason = "mid_turn_boundary"
	}
	return cp, nil
}

func (s *SessionDB) Checkpoint(ctx context.Context, messageID string) (store.SessionCheckpoint, bool, error) {
	if s == nil {
		return store.SessionCheckpoint{}, false, errors.New("store: session database is required")
	}
	return lookupCheckpoint(ctx, s.readDB, messageID, "")
}

func (s *SessionDB) CheckpointForTurn(ctx context.Context, turnID string) (store.SessionCheckpoint, bool, error) {
	if s == nil {
		return store.SessionCheckpoint{}, false, errors.New("store: session database is required")
	}
	return lookupCheckpoint(ctx, s.readDB, "", turnID)
}

func (s *SessionDB) CheckpointRefs(ctx context.Context) ([]store.SessionCheckpoint, error) {
	if s == nil {
		return nil, errors.New("store: session database is required")
	}
	return checkpointRefs(ctx, s.readDB)
}

func lookupCheckpoint(
	ctx context.Context, db *sql.DB, messageID, turnID string,
) (store.SessionCheckpoint, bool, error) {
	if strings.TrimSpace(messageID) == "" && strings.TrimSpace(turnID) == "" {
		return store.SessionCheckpoint{}, false, store.ErrConversationRewindTargetInvalid
	}
	rows, err := queryCheckpoints(ctx, db, sqlcgen.ListSessionCheckpointsParams{
		MessageFilter: messageID, TurnFilter: turnID, RowLimit: 1,
	})
	if err != nil || len(rows) == 0 {
		return store.SessionCheckpoint{}, false, err
	}
	return rows[0], true, nil
}

func checkpointRefs(ctx context.Context, db *sql.DB) ([]store.SessionCheckpoint, error) {
	if db == nil || ctx == nil {
		return nil, errors.New("store: checkpoint refs require a database and context")
	}
	rows, err := sqlcgen.New(db).ListCheckpointRefs(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: read checkpoint refs: %w", err)
	}
	refs := make([]store.SessionCheckpoint, 0, len(rows))
	for _, row := range rows {
		cp, err := storedCheckpoint(row)
		if err != nil {
			return nil, err
		}
		refs = append(refs, cp)
	}
	return refs, nil
}

func storedCheckpoint(row sqlcgen.SessionCheckpoint) (store.SessionCheckpoint, error) {
	created, err := store.ParseTimestamp(row.CreatedAt)
	if err != nil {
		return store.SessionCheckpoint{}, err
	}
	updated, err := store.ParseTimestamp(row.UpdatedAt)
	if err != nil {
		return store.SessionCheckpoint{}, err
	}
	return store.SessionCheckpoint{
		MessageID: row.MessageID, TurnID: row.TurnID, Sequence: row.Sequence,
		CheckoutIdentityJSON: row.CheckoutIdentityJson,
		CheckoutRoot:         row.CheckoutRoot, HeadSHA: row.HeadSha, BaselineTreeOID: row.BaselineTreeOid,
		BaselineRef: row.BaselineRef, AfterTreeOID: row.AfterTreeOid, AfterRef: row.AfterRef,
		FileState: row.FileState, UnavailableReason: row.UnavailableReason,
		SkippedPathsJSON: row.SkippedPathsJson, BaselineIgnoreRulesJSON: row.BaselineIgnoreRulesJson,
		FilesChanged: row.FilesChanged, Insertions: row.Insertions, Deletions: row.Deletions,
		ChangedFilesJSON: row.ChangedFilesJson, Rewound: row.Rewound != 0, CreatedAt: created, UpdatedAt: updated,
	}, nil
}
