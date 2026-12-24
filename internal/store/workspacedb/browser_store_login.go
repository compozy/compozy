package workspacedb

import (
	"context"
	"database/sql"
	"time"

	"github.com/compozy/compozy/internal/store/workspacedb/sqlcgen"
)

type BrowserLoginRequest struct {
	CloseReason                                                           string
	ID, ProfileID, TabID, SessionID, RequesterActorKind, RequesterActorID string
	Reason, ExpectedURLPattern, Status, DeliveryMode, DeliveryState       string
	// ResolvedByActorID is empty for a request that no caller resolved.
	ResolvedByActorID     string
	CreatedAt, DeadlineAt int64
}

func browserLogin(row sqlcgen.BrowserLoginRequest) BrowserLoginRequest {
	return BrowserLoginRequest{
		CloseReason:        row.CloseReason,
		ID:                 row.ID,
		ProfileID:          row.ProfileID,
		TabID:              row.TabID,
		SessionID:          row.SessionID.String,
		RequesterActorKind: row.RequesterActorKind,
		RequesterActorID:   row.RequesterActorID,
		Reason:             row.Reason,
		ExpectedURLPattern: row.ExpectedUrlPattern,
		Status:             row.Status,
		DeliveryMode:       row.DeliveryMode,
		DeliveryState:      row.DeliveryState,
		ResolvedByActorID:  row.ResolvedByActorID.String,
		CreatedAt:          row.CreatedAt,
		DeadlineAt:         row.DeadlineAt,
	}
}

func (d *DB) InsertBrowserLoginRequest(ctx context.Context, r BrowserLoginRequest) error {
	return sqlcgen.New(d.db).InsertBrowserLoginRequest(ctx, sqlcgen.InsertBrowserLoginRequestParams{
		ID:                 r.ID,
		ProfileID:          r.ProfileID,
		TabID:              r.TabID,
		SessionID:          browserOptionalString(r.SessionID),
		RequesterActorKind: r.RequesterActorKind,
		RequesterActorID:   r.RequesterActorID,
		Reason:             r.Reason,
		ExpectedUrlPattern: r.ExpectedURLPattern,
		DeliveryMode:       r.DeliveryMode,
		CreatedAt:          r.CreatedAt,
		DeadlineAt:         r.DeadlineAt,
	})
}

func (d *DB) GetBrowserLoginRequest(ctx context.Context, profile, id string) (BrowserLoginRequest, error) {
	r, err := sqlcgen.New(d.db).
		GetBrowserLoginRequest(ctx, sqlcgen.GetBrowserLoginRequestParams{ProfileID: profile, ID: id})
	return browserLogin(r), err
}

func (d *DB) ResolveBrowserLoginRequest(ctx context.Context, profile, id, status, resolver string) (bool, error) {
	n, err := sqlcgen.New(d.db).ResolveBrowserLoginRequest(ctx, sqlcgen.ResolveBrowserLoginRequestParams{
		ProfileID:         profile,
		ID:                id,
		Status:            status,
		ResolvedAt:        sql.NullInt64{Int64: time.Now().UnixMilli(), Valid: true},
		ResolvedByActorID: browserOptionalString(resolver),
	})
	return n == 1, err
}

func (d *DB) AcknowledgeBrowserLoginRequest(ctx context.Context, profile, id string) error {
	_, err := sqlcgen.New(d.db).
		AcknowledgeBrowserLoginRequest(ctx, sqlcgen.AcknowledgeBrowserLoginRequestParams{ProfileID: profile, ID: id})
	return err
}

func (d *DB) MarkBrowserLoginDelivered(ctx context.Context, profile, id string) error {
	_, err := sqlcgen.New(d.db).
		MarkBrowserLoginDelivered(ctx, sqlcgen.MarkBrowserLoginDeliveredParams{ProfileID: profile, ID: id})
	return err
}

func (d *DB) ListUnacknowledgedBrowserLoginRequests(
	ctx context.Context,
	profile string,
) ([]BrowserLoginRequest, error) {
	rows, err := sqlcgen.New(d.db).ListUnacknowledgedBrowserLoginRequests(ctx, profile)
	if err != nil {
		return nil, err
	}
	out := make([]BrowserLoginRequest, len(rows))
	for i, row := range rows {
		out[i] = browserLogin(row)
	}
	return out, nil
}
