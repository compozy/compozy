package globaldb

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (g *SessionRepo) CredentialPushes(
	ctx context.Context,
	w store.CredentialPushWindow,
) ([]store.CredentialPush, error) {
	if err := g.checkReady(ctx, "read credential notifications"); err != nil {
		return nil, err
	}
	since := credentialTimestamp(w.Since)
	rows, err := g.readQueries.ListCredentialPushes(ctx, since)
	if err != nil {
		return nil, err
	}
	first, retry := w.FirstCutoff.Unix(), w.RetryCutoff.Unix()
	drop := w.FirstCutoff.Add(-store.CredentialReminderRetryWindow).Unix()
	if slices.ContainsFunc(rows, func(r sqlcgen.ListCredentialPushesRow) bool {
		retryDue := r.ReminderAt.Valid && r.ReminderAt.Int64 <= retry
		return !r.DecidedAt.Valid && r.ExpiresAt > w.Now.Unix() &&
			((r.ReminderState == credential.ReminderNone && r.CreatedAt <= first) ||
				(r.ReminderState == credential.ReminderDue && (r.CreatedAt < drop || retryDue)))
	}) {
		err = g.withImmediateTransaction(ctx, "schedule credential reminders", func(exec globalSQLExecutor) error {
			q := sqlcgen.New(exec)
			if err := q.ScheduleCredentialReminders(ctx, sqlcgen.ScheduleCredentialRemindersParams{
				Now: credentialTimestamp(w.Now), FirstCutoff: first, DropCutoff: drop,
				RetryCutoff: sql.NullInt64{Int64: retry, Valid: true},
			}); err != nil {
				return err
			}
			// A decision can commit between the read and the conditional update.
			var readErr error
			rows, readErr = q.ListCredentialPushes(ctx, since)
			return readErr
		})
		if err != nil {
			return nil, err
		}
	}
	events := make([]store.CredentialPush, 0, len(rows))
	for _, r := range rows {
		event := store.CredentialPush{
			Withdrawal: r.Withdrawal != 0,
			RequestID:  r.RequestID, ProfileID: r.ProfileID, WorkspaceID: r.WorkspaceID, SessionID: r.SessionID,
			SessionName: r.SessionName.String, AgentName: r.AgentName,
			CreatedAt: time.Unix(r.CreatedAt, 0).UTC(), ExpiresAt: time.Unix(r.ExpiresAt, 0).UTC(),
			AwaitingReminder: r.ReminderState == credential.ReminderNone && !r.DecidedAt.Valid,
		}
		if r.ReminderState == credential.ReminderDue && r.ReminderAt.Valid {
			event.ReminderAt = time.Unix(r.ReminderAt.Int64, 0).UTC()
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
	reminder, resolved bool,
) ([]string, error) {
	if err := g.checkReady(ctx, "read credential phones"); err != nil {
		return nil, err
	}
	return g.readQueries.CredentialPushPhones(ctx, sqlcgen.CredentialPushPhonesParams{
		RequestID: id, Now: now.Unix(), Reminder: boolInt64(reminder), Resolved: boolInt64(resolved),
	})
}

func (g *SessionRepo) CompleteCredentialReminder(ctx context.Context, id string, now time.Time) error {
	if err := g.checkReady(ctx, "complete credential reminder"); err != nil {
		return err
	}
	return g.executeWriteQuery(
		ctx,
		"complete credential reminder",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			return q.CompleteCredentialReminder(
				ctx,
				sqlcgen.CompleteCredentialReminderParams{RequestID: id, Now: now.Unix()},
			)
		},
	)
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
