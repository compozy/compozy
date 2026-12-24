package browser

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/workspacedb"
)

// Each database belongs to one workspace. Every query also binds the authenticated profile.
type loginRepository struct{ manager *Manager }

func (s loginRepository) queries(ctx context.Context, a Actor) (*workspacedb.DB, error) {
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
	err = q.InsertBrowserLoginRequest(ctx, workspacedb.BrowserLoginRequest{
		ID:                 id,
		TabID:              r.TabID,
		ProfileID:          r.Requester.ProfileID,
		RequesterActorKind: string(r.Requester.Kind),
		RequesterActorID:   r.Requester.ID,
		SessionID:          r.SessionID,
		Reason:             r.Reason,
		ExpectedURLPattern: r.ExpectedURLPattern,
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

func storedLogin(workspace string, row workspacedb.BrowserLoginRequest) LoginReceipt {
	return LoginReceipt{
		Requester: Actor{
			ID:          row.RequesterActorID,
			Kind:        ActorKind(row.RequesterActorKind),
			ProfileID:   row.ProfileID,
			WorkspaceID: workspace,
		},
		ID:                 row.ID,
		TabID:              row.TabID,
		SessionID:          row.SessionID,
		Status:             row.Status,
		CloseReason:        CloseReason(row.CloseReason),
		CompletedBy:        loginCompletedBy(row.Status, row.ResolvedByActorID),
		DeliveryMode:       row.DeliveryMode,
		DeliveryState:      row.DeliveryState,
		DeadlineAt:         time.UnixMilli(row.DeadlineAt).UTC(),
		Reason:             row.Reason,
		ExpectedURLPattern: row.ExpectedURLPattern,
		TimeoutSeconds:     int((row.DeadlineAt - row.CreatedAt) / 1000),
	}
}

func (s loginRepository) LookupLogin(ctx context.Context, a Actor, id string) (LoginReceipt, error) {
	q, err := s.queries(ctx, a)
	if err != nil {
		return LoginReceipt{}, err
	}
	row, err := q.GetBrowserLoginRequest(ctx, a.ProfileID, id)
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
	return q.ResolveBrowserLoginRequest(ctx, a.ProfileID, id, status, resolver)
}

func (s loginRepository) AdvanceReceipt(ctx context.Context, a Actor, id, state string) error {
	q, err := s.queries(ctx, a)
	if err != nil {
		return err
	}
	switch state {
	case loginAcknowledged:
		err = q.AcknowledgeBrowserLoginRequest(ctx, a.ProfileID, id)
	case loginDelivered:
		err = q.MarkBrowserLoginDelivered(ctx, a.ProfileID, id)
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
