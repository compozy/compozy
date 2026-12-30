package globaldb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/contentscan"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var _ contentscan.Store = (*InstanceRepo)(nil)

func contentSnapshot(row sqlcgen.SuspiciousContent) contentscan.Item {
	item := contentscan.Item{
		ID:              row.ID,
		InstanceID:      row.InstanceID,
		SessionID:       row.SessionID.String,
		TurnID:          row.TurnID.String,
		Source:          row.Source,
		SourceRef:       row.SourceRef,
		Rule:            row.Rule,
		ContentRedacted: row.ContentRedacted,
		ContentDigest:   row.ContentDigest,
		State:           row.State,
		CreatedAt:       time.UnixMicro(row.CreatedAt).UTC(),
	}
	if row.ClearedAt.Valid {
		item.ClearedAt = new(time.UnixMicro(row.ClearedAt.Int64).UTC())
	}
	return item
}

// HoldContent deduplicates a snapshot across polls, including after a terminal decision.
func (r *InstanceRepo) HoldContent(ctx context.Context, item contentscan.Item) (contentscan.Item, bool, error) {
	if item.InstanceID == "" || item.Source == "" || item.SourceRef == "" || item.Rule == "" ||
		item.ContentRedacted == "" {
		return contentscan.Item{}, false, errors.New("incomplete content snapshot")
	}
	content := source.SanitizeText(contentscan.StripFiller(item.ContentRedacted), 8192)
	sum := sha256.Sum256([]byte(content))
	digest := hex.EncodeToString(sum[:])
	key := sqlcgen.FindContentSnapshotParams{
		InstanceID:    item.InstanceID,
		Source:        source.SanitizeText(item.Source, 200),
		SourceRef:     source.SanitizeText(item.SourceRef, 200),
		ContentDigest: digest,
	}
	var created bool
	saved, err := executeWriteQueryResult(
		ctx,
		r.repoBase,
		"hold suspicious content",
		func(ctx context.Context, q *sqlcgen.Queries) (contentscan.Item, error) {
			created = false
			row, err := q.FindContentSnapshot(ctx, key)
			if err == nil {
				return contentSnapshot(row), nil
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return contentscan.Item{}, err
			}
			id, err := store.NewID("held")
			if err != nil {
				return contentscan.Item{}, err
			}
			row, err = q.InsertHeldContent(ctx, sqlcgen.InsertHeldContentParams{
				ID: id, InstanceID: key.InstanceID, Source: key.Source, SourceRef: key.SourceRef, ContentDigest: digest,
				Rule: item.Rule, ContentRedacted: content, CreatedAt: r.now().UnixMicro(),
			})
			created = err == nil
			return contentSnapshot(row), err
		},
	)
	return saved, created && err == nil, err
}

func (r *InstanceRepo) ListSuspiciousContent(ctx context.Context, id string) ([]contentscan.Item, error) {
	rows, err := r.readQueries.ListHeldContent(ctx, id)
	if err != nil {
		return nil, err
	}
	items := make([]contentscan.Item, 0, len(rows))
	for _, row := range rows {
		items = append(items, contentSnapshot(row))
	}
	return items, nil
}

func (r *InstanceRepo) ResolveSuspiciousContent(
	ctx context.Context,
	id, itemID string,
	dismiss bool,
) (contentscan.Item, error) {
	return executeWriteQueryResult(
		ctx,
		r.repoBase,
		"resolve suspicious content",
		func(ctx context.Context, q *sqlcgen.Queries) (contentscan.Item, error) {
			now := r.now()
			params := sqlcgen.ResolveHeldContentParams{InstanceID: id, ID: itemID, State: "released"}
			if dismiss {
				params.State = globalDBStatusDismissed
				params.ClearedAt = sql.NullInt64{Valid: true, Int64: now.UnixMicro()}
			}
			row, err := q.ResolveHeldContent(ctx, params)
			if errors.Is(err, sql.ErrNoRows) {
				_, err = q.GetContentSnapshot(ctx, sqlcgen.GetContentSnapshotParams{InstanceID: id, ID: itemID})
				if errors.Is(err, sql.ErrNoRows) {
					return contentscan.Item{}, contentscan.ErrNotFound
				}
				if err == nil {
					return contentscan.Item{}, contentscan.ErrConflict
				}
			}
			if err != nil {
				return contentscan.Item{}, err
			}
			if !dismiss {
				err = q.ScheduleContentRelease(
					ctx,
					sqlcgen.ScheduleContentReleaseParams{InstanceID: id, Now: store.FormatTimestamp(now)},
				)
			}
			return contentSnapshot(row), err
		},
	)
}

func (r *InstanceRepo) NextReleasedContent(ctx context.Context, id string) (contentscan.Item, error) {
	row, err := r.readQueries.NextReleasedContent(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return contentscan.Item{}, nil
	}
	return contentSnapshot(row), err
}

// BindContentTriage claims only after session creation. A failed bind leaves the release pending.
func (r *InstanceRepo) BindContentTriage(ctx context.Context, id, occurrence, sessionID, itemID string) (bool, error) {
	if id == "" || occurrence == "" || sessionID == "" || itemID == "" {
		return false, contentscan.ErrNotFound
	}
	return executeWriteQueryResult(
		ctx,
		r.repoBase,
		"bind released content",
		func(ctx context.Context, q *sqlcgen.Queries) (bool, error) {
			n, err := q.BindInstanceTriage(
				ctx,
				sqlcgen.BindInstanceTriageParams{InstanceID: id, OccurrenceID: occurrence, SessionID: sessionID},
			)
			if err != nil || n != 1 {
				return false, err
			}
			n, err = q.ClaimContentRelease(ctx, sqlcgen.ClaimContentReleaseParams{
				InstanceID: id, ID: itemID, Now: sql.NullInt64{Valid: true, Int64: r.now().UnixMicro()},
			})
			if err != nil {
				return false, err
			}
			if n != 1 {
				return false, contentscan.ErrConflict
			}
			return true, nil
		},
	)
}
