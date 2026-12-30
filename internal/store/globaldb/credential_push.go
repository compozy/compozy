package globaldb

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (g *SessionRepo) CredentialPushes(
	ctx context.Context,
	from time.Time,
) ([]store.CredentialPush, error) {
	if err := g.checkReady(ctx, "read credential notifications"); err != nil {
		return nil, err
	}
	since := credentialTimestamp(from)
	rows, err := g.readQueries.ListCredentialPushes(ctx, since)
	if err != nil {
		return nil, err
	}
	events := make([]store.CredentialPush, 0, len(rows))
	for _, r := range rows {
		event := store.CredentialPush{
			Withdrawal: r.Withdrawal != 0,
			RequestID:  r.RequestID, ProfileID: r.ProfileID, WorkspaceID: r.WorkspaceID, SessionID: r.SessionID,
		}
		if r.DecidedAt.Valid {
			event.DecidedAt = time.Unix(r.DecidedAt.Int64, 0).UTC()
		}
		events = append(events, event)
	}
	return events, nil
}

func (g *SessionRepo) CredentialPushPhones(
	ctx context.Context,
	id string,
	now time.Time,
	resolved bool,
) ([]string, error) {
	if err := g.checkReady(ctx, "read credential phones"); err != nil {
		return nil, err
	}
	return g.readQueries.CredentialPushPhones(ctx, sqlcgen.CredentialPushPhonesParams{
		RequestID: id, Now: now.Unix(), Resolved: boolInt64(resolved),
	})
}

func (g *SessionRepo) CompleteCredentialWithdrawal(ctx context.Context, id string) error {
	if err := g.checkReady(ctx, "complete credential withdrawal"); err != nil {
		return err
	}
	return g.executeWriteQuery(
		ctx,
		"complete credential withdrawal",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			return q.CompleteCredentialWithdrawal(ctx, id)
		},
	)
}
