package globaldb

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var _ store.CheckoutHistory = (*SessionRepo)(nil)
var _ store.CheckoutRecoveryRepository = (*SessionRepo)(nil)

func (g *SessionRepo) RecordCheckoutActivity(ctx context.Context, activity store.CheckoutActivity) error {
	if err := g.checkReady(ctx, "record checkout activity"); err != nil {
		return err
	}
	if strings.TrimSpace(activity.SessionID) == "" || strings.TrimSpace(activity.CheckoutRoot) == "" ||
		activity.LastTurnAt.IsZero() {
		return errors.New("store: checkout activity requires a session, root and timestamp")
	}
	at := store.FormatTimestamp(activity.LastTurnAt)
	// A later read cannot erase evidence of an earlier writer in the same interval.
	lastWrite := ""
	if !activity.ReadOnlyProven {
		lastWrite = at
	}
	return g.executeWriteQuery(ctx, "record checkout activity", func(ctx context.Context, q *sqlcgen.Queries) error {
		if activity.WriterID != "" {
			if err := q.OpenCheckoutWriter(ctx, sqlcgen.OpenCheckoutWriterParams{
				WriterID: activity.WriterID, SessionID: activity.SessionID, CheckoutRoot: activity.CheckoutRoot,
			}); err != nil {
				return err
			}
		}
		return q.RecordCheckoutActivity(ctx, sqlcgen.RecordCheckoutActivityParams{
			SessionID:      activity.SessionID,
			CheckoutRoot:   activity.CheckoutRoot,
			LastTurnAt:     at,
			LastWriteAt:    lastWrite,
			ReadOnlyProven: boolToInt64(activity.ReadOnlyProven),
		})
	})
}

func (g *SessionRepo) OpenCheckoutWriters(ctx context.Context) ([]store.CheckoutWriter, error) {
	if err := g.checkReady(ctx, "list open checkout writers"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListOpenCheckoutWriters(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: list open checkout writers: %w", err)
	}
	writers := make([]store.CheckoutWriter, 0, len(rows))
	for _, row := range rows {
		writers = append(writers, store.CheckoutWriter{
			ID: row.WriterID, SessionID: row.SessionID, CheckoutRoot: row.CheckoutRoot,
		})
	}
	return writers, nil
}

func (g *SessionRepo) CloseCheckoutWriter(
	ctx context.Context,
	writer store.CheckoutWriter,
	finishedAt time.Time,
) error {
	if err := g.checkReady(ctx, "close checkout writer"); err != nil {
		return err
	}
	if finishedAt.IsZero() {
		return errors.New("store: checkout writer requires a finish timestamp")
	}
	return g.executeWriteQuery(ctx, "close checkout writer", func(ctx context.Context, q *sqlcgen.Queries) error {
		n, err := q.CloseCheckoutWriter(ctx, sqlcgen.CloseCheckoutWriterParams{
			WriterID: writer.ID, SessionID: writer.SessionID, CheckoutRoot: writer.CheckoutRoot,
		})
		if err != nil || n == 0 {
			return err
		}
		at := store.FormatTimestamp(finishedAt)
		return q.RecordCheckoutActivity(ctx, sqlcgen.RecordCheckoutActivityParams{
			SessionID: writer.SessionID, CheckoutRoot: writer.CheckoutRoot, LastTurnAt: at, LastWriteAt: at,
		})
	})
}

func (g *SessionRepo) ListCheckoutActivity(ctx context.Context, since time.Time) ([]store.CheckoutActivity, error) {
	if err := g.checkReady(ctx, "list checkout activity"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListCheckoutActivity(ctx, store.FormatTimestamp(since))
	if err != nil {
		return nil, fmt.Errorf("store: read checkout activity: %w", err)
	}
	items := make([]store.CheckoutActivity, 0, len(rows))
	for _, row := range rows {
		at, err := store.ParseTimestamp(row.LastTurnAt)
		if err != nil {
			return nil, err
		}
		items = append(items, store.CheckoutActivity{
			SessionID: row.SessionID, CheckoutRoot: row.CheckoutRoot,
			LastTurnAt: at, ReadOnlyProven: row.IntervalReadOnly != 0, WriterOpen: row.WriterOpen != 0,
		})
	}
	return items, nil
}

func (g *SessionRepo) SaveCheckoutRecovery(ctx context.Context, r store.CheckoutRecovery) error {
	if err := g.checkReady(ctx, "save checkout recovery"); err != nil {
		return err
	}
	if strings.TrimSpace(r.IdempotencyKey) == "" || strings.TrimSpace(r.RequestHash) == "" ||
		strings.TrimSpace(r.SessionID) == "" || strings.TrimSpace(r.CheckoutRoot) == "" ||
		strings.TrimSpace(r.PreRestoreTreeOID) == "" || strings.TrimSpace(r.SafetyRef) == "" {
		return errors.New("store: missing checkout recovery identity or safety snapshot")
	}
	if r.UpdatedAt.IsZero() {
		r.UpdatedAt = g.now()
	}
	if r.CreatedAt.IsZero() {
		r.CreatedAt = r.UpdatedAt
	}
	params := sqlcgen.SaveCheckoutRecoveryParams{
		IdempotencyKey:         r.IdempotencyKey,
		SessionID:              r.SessionID,
		WorkspaceID:            r.WorkspaceID,
		Profile:                r.Profile,
		RequestHash:            r.RequestHash,
		CheckoutRoot:           r.CheckoutRoot,
		CheckoutIdentity:       r.CheckoutIdentity,
		SourceMessageID:        r.SourceMessageID,
		CreatedDirectoriesJson: cmp.Or(r.CreatedDirectoriesJSON, "[]"),
		BaselineTreeOid:        r.BaselineTreeOID,
		PreRestoreTreeOid:      r.PreRestoreTreeOID,
		SafetyRef:              r.SafetyRef,
		PlannedPathsJson:       cmp.Or(r.PlannedPathsJSON, "[]"),
		AppliedPathsJson:       cmp.Or(r.AppliedPathsJSON, "[]"),
		PendingPath:            r.PendingPath,
		Phase:                  r.Phase,
		LastError:              r.LastError,
		ReleasePending:         boolToInt64(r.ReleasePending),
		CreatedAt:              store.FormatTimestamp(r.CreatedAt),
		UpdatedAt:              store.FormatTimestamp(r.UpdatedAt),
	}
	return g.executeWriteQuery(ctx, "save checkout recovery", func(ctx context.Context, q *sqlcgen.Queries) error {
		n, err := q.SaveCheckoutRecovery(ctx, params)
		if err != nil {
			return fmt.Errorf("store: save checkout recovery: %w", err)
		}
		if n != 1 {
			return store.ErrConversationRewindIdempotencyConflict
		}
		return nil
	})
}

func (g *SessionRepo) CheckoutRecovery(
	ctx context.Context,
	sessionID, key string,
) (store.CheckoutRecovery, bool, error) {
	if err := g.checkReady(ctx, "get checkout recovery"); err != nil {
		return store.CheckoutRecovery{}, false, err
	}
	row, err := g.readQueries.GetCheckoutRecovery(ctx, sqlcgen.GetCheckoutRecoveryParams{
		SessionID: sessionID, IdempotencyKey: key,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.CheckoutRecovery{}, false, nil
	}
	if err != nil {
		return store.CheckoutRecovery{}, false, fmt.Errorf("store: get checkout recovery: %w", err)
	}
	r, err := checkoutRecoveryFromRow(row)
	return r, err == nil, err
}

func (g *SessionRepo) PendingCheckoutRecoveries(ctx context.Context) ([]store.CheckoutRecovery, error) {
	if err := g.checkReady(ctx, "list pending checkout recoveries"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListPendingCheckoutRecoveries(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: list pending checkout recoveries: %w", err)
	}
	return checkoutRecoveriesFromRows(rows)
}

func (g *SessionRepo) PendingCheckoutRefReleases(ctx context.Context) ([]store.CheckoutRecovery, error) {
	if err := g.checkReady(ctx, "list checkout ref releases"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListPendingCheckoutRefReleases(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: list checkout ref releases: %w", err)
	}
	return checkoutRecoveriesFromRows(rows)
}

func checkoutRecoveriesFromRows(rows []sqlcgen.CheckoutRewindRecovery) ([]store.CheckoutRecovery, error) {
	result := make([]store.CheckoutRecovery, 0, len(rows))
	var roots []string
	var failures []error
	for _, row := range rows {
		r, err := checkoutRecoveryFromRow(row)
		if err != nil {
			roots = append(roots, row.CheckoutRoot)
			failures = append(failures, err)
			continue
		}
		result = append(result, r)
	}
	if len(failures) > 0 {
		return result, &store.CheckoutRecoveryDecodeError{Roots: roots, Err: errors.Join(failures...)}
	}
	return result, nil
}

func checkoutRecoveryFromRow(row sqlcgen.CheckoutRewindRecovery) (store.CheckoutRecovery, error) {
	createdAt, err := store.ParseTimestamp(row.CreatedAt)
	if err != nil {
		return store.CheckoutRecovery{}, err
	}
	updatedAt, err := store.ParseTimestamp(row.UpdatedAt)
	if err != nil {
		return store.CheckoutRecovery{}, err
	}
	return store.CheckoutRecovery{
		IdempotencyKey:         row.IdempotencyKey,
		SessionID:              row.SessionID,
		WorkspaceID:            row.WorkspaceID,
		Profile:                row.Profile,
		RequestHash:            row.RequestHash,
		CheckoutRoot:           row.CheckoutRoot,
		CheckoutIdentity:       row.CheckoutIdentity,
		SourceMessageID:        row.SourceMessageID,
		CreatedDirectoriesJSON: row.CreatedDirectoriesJson,
		BaselineTreeOID:        row.BaselineTreeOid,
		PreRestoreTreeOID:      row.PreRestoreTreeOid,
		SafetyRef:              row.SafetyRef,
		PlannedPathsJSON:       row.PlannedPathsJson,
		AppliedPathsJSON:       row.AppliedPathsJson,
		PendingPath:            row.PendingPath,
		Phase:                  row.Phase,
		LastError:              row.LastError,
		ReleasePending:         row.ReleasePending != 0,
		CreatedAt:              createdAt,
		UpdatedAt:              updatedAt,
	}, nil
}
