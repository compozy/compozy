package globaldb

import (
	"context"
	"database/sql"
	"time"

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
	var events []store.CredentialPush
	err := g.withImmediateTransaction(ctx, "schedule credential reminders", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		if err := q.ScheduleCredentialReminders(ctx, sqlcgen.ScheduleCredentialRemindersParams{
			Now: sql.NullInt64{Int64: w.Now.Unix(), Valid: true}, FirstCutoff: w.FirstCutoff.Unix(),
			RetryCutoff: sql.NullInt64{Int64: w.RetryCutoff.Unix(), Valid: true},
		}); err != nil {
			return err
		}
		rows, err := q.ListCredentialPushes(
			ctx,
			sqlcgen.ListCredentialPushesParams{Now: w.Now.Unix(), Since: w.Since.Unix()},
		)
		if err != nil {
			return err
		}
		events = make([]store.CredentialPush, 0, len(rows))
		for _, r := range rows {
			event := store.CredentialPush{
				RequestID: r.RequestID, ProfileID: r.ProfileID, WorkspaceID: r.WorkspaceID, SessionID: r.SessionID,
				CreatedAt: time.Unix(r.CreatedAt, 0).UTC(), ReminderState: r.ReminderState,
			}
			if r.ReminderAt.Valid {
				event.ReminderAt = time.Unix(r.ReminderAt.Int64, 0).UTC()
			}
			if r.DecidedAt.Valid {
				event.DecidedAt = time.Unix(r.DecidedAt.Int64, 0).UTC()
			}
			events = append(events, event)
		}
		return nil
	})
	return events, err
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
