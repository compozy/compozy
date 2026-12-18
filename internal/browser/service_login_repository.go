package browser

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/workspacedb/sqlcgen"
)

// Each database belongs to one workspace. Every query also binds the authenticated profile.
type loginRepository struct{ manager *Manager }

func (s loginRepository) queries(ctx context.Context, a Actor) (*sqlcgen.Queries, error) {
	if a.ProfileID == "" || a.WorkspaceID == "" {
		return nil, denied()
	}
	q, _, err := s.manager.storage(ctx, a)
	return q, err
}

func (s loginRepository) InsertPending(ctx context.Context, r LoginReceipt) (string, bool, error) {
	q, err := s.queries(ctx, r.Requester)
	if err != nil {
		return "", false, err
	}
	id := "blr_" + strings.ToLower(ulid.Make().String())
	err = q.InsertBrowserLoginRequest(ctx, sqlcgen.InsertBrowserLoginRequestParams{
		ID:                 id,
		TabID:              r.TabID,
		ProfileID:          r.Requester.ProfileID,
		RequesterActorKind: string(r.Requester.Kind),
		RequesterActorID:   r.Requester.ID,
		SessionID:          sql.NullString{String: r.SessionID, Valid: r.SessionID != ""},
		Reason:             r.Reason,
		ExpectedUrlPattern: r.ExpectedURLPattern,
		DeliveryMode:       r.DeliveryMode,
		CreatedAt: r.DeadlineAt.Add(-time.Duration(r.TimeoutSeconds) * time.Second).
			UnixMilli(),
		DeadlineAt: r.DeadlineAt.UnixMilli(),
	})
	if store.IsSQLiteIdentityConstraint(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return id, true, nil
}

func storedLogin(workspace string, row sqlcgen.BrowserLoginRequest) LoginReceipt {
	return LoginReceipt{
		Requester: Actor{
			ID:          row.RequesterActorID,
			Kind:        ActorKind(row.RequesterActorKind),
			ProfileID:   row.ProfileID,
			WorkspaceID: workspace,
		},
		LoginRequestRecord: LoginRequestRecord{
			ID:            row.ID,
			TabID:         row.TabID,
			SessionID:     row.SessionID.String,
			Status:        row.Status,
			DeliveryMode:  row.DeliveryMode,
			DeliveryState: row.DeliveryState,
			DeadlineAt:    time.UnixMilli(row.DeadlineAt).UTC(),
			LoginRequest: LoginRequest{
				Reason:             row.Reason,
				ExpectedURLPattern: row.ExpectedUrlPattern,
				TimeoutSeconds:     int((row.DeadlineAt - row.CreatedAt) / 1000),
			},
		},
	}
}

func (s loginRepository) LookupLogin(ctx context.Context, a Actor, id string) (LoginReceipt, error) {
	q, err := s.queries(ctx, a)
	if err != nil {
		return LoginReceipt{}, err
	}
	row, err := q.GetBrowserLoginRequest(ctx, sqlcgen.GetBrowserLoginRequestParams{ProfileID: a.ProfileID, ID: id})
	if errors.Is(err, sql.ErrNoRows) {
		return LoginReceipt{}, denied()
	}
	if err != nil {
		return LoginReceipt{}, err
	}
	return storedLogin(a.WorkspaceID, row), nil
}

func (s loginRepository) ResolvePending(ctx context.Context, a Actor, id, status, resolver string) (bool, error) {
	q, err := s.queries(ctx, a)
	if err != nil {
		return false, err
	}
	n, err := q.ResolveBrowserLoginRequest(ctx, sqlcgen.ResolveBrowserLoginRequestParams{
		ProfileID:         a.ProfileID,
		ID:                id,
		Status:            status,
		ResolvedAt:        sql.NullInt64{Int64: time.Now().UnixMilli(), Valid: true},
		ResolvedByActorID: sql.NullString{String: resolver, Valid: resolver != ""},
	})
	return n == 1, err
}

func (s loginRepository) AdvanceReceipt(ctx context.Context, a Actor, id, state string) error {
	q, err := s.queries(ctx, a)
	if err != nil {
		return err
	}
	switch state {
	case "acknowledged":
		_, err = q.AcknowledgeBrowserLoginRequest(
			ctx,
			sqlcgen.AcknowledgeBrowserLoginRequestParams{ProfileID: a.ProfileID, ID: id},
		)
	case "delivered":
		_, err = q.MarkBrowserLoginDelivered(
			ctx,
			sqlcgen.MarkBrowserLoginDeliveredParams{ProfileID: a.ProfileID, ID: id},
		)
	default:
		return invalidAction()
	}
	return err
}

func (s loginRepository) Outstanding(ctx context.Context, a Actor) ([]LoginReceipt, error) {
	q, err := s.queries(ctx, a)
	if err != nil {
		return nil, err
	}
	rows, err := q.ListUnacknowledgedBrowserLoginRequests(ctx, a.ProfileID)
	if err != nil {
		return nil, err
	}
	out := make([]LoginReceipt, 0, len(rows))
	for _, row := range rows {
		out = append(out, storedLogin(a.WorkspaceID, row))
	}
	return out, nil
}
