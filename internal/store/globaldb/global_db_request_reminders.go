package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (g *SessionRepo) ReminderCandidates(
	ctx context.Context,
	window store.ReminderWindow,
) ([]store.RequestReminder, error) {
	if err := g.checkReady(ctx, "read reminder candidates"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListReminderCandidates(ctx, sqlcgen.ListReminderCandidatesParams{
		DefaultProfileID: store.DefaultProfileID,
		NowSeconds:       window.Now.Unix(),
		FirstLimit:       window.FirstLimit,
		SecondLimit:      window.SecondLimit,
		NowMs:            window.Now.UnixMilli(),
		NowText:          nullableSessionTime(window.Now),
	})
	if err != nil {
		return nil, err
	}
	result := make([]store.RequestReminder, 0, len(rows))
	for _, r := range rows {
		member := store.ReminderMember{
			Kind: r.RequestKind, RequestID: r.RequestID, SessionID: r.SessionID,
			ProfileID: r.ProfileID, WorkspaceID: r.WorkspaceID,
		}
		var claimedAt time.Time
		if r.ClaimedAt.Valid {
			claimedAt = time.Unix(r.ClaimedAt.Int64, 0)
		}
		result = append(result, store.RequestReminder{
			ClaimedAt:      claimedAt,
			ReminderMember: member,
			Silent:         r.Silent != 0,
			Step:           int(r.Step),
			DueAt:          time.Unix(r.DueAt, 0),
			EventID:        r.EventID,
			SessionName:    r.SessionName,
			AgentName:      r.AgentName,
			RequestTitle:   r.RequestTitle, DeliveryRequestID: r.DeliveryRequestID,
		})
	}
	return result, nil
}

func (g *SessionRepo) PruneReminderHistory(ctx context.Context, now time.Time) error {
	if err := g.checkReady(ctx, "prune reminder history"); err != nil {
		return err
	}
	cutoff := sql.NullInt64{Int64: now.Add(-7 * 24 * time.Hour).Unix(), Valid: true}
	expired, err := g.readQueries.HasExpiredReminderHistory(ctx, cutoff)
	if err != nil || !expired {
		return err
	}
	return g.executeWriteQuery(
		ctx,
		"remove expired reminder history",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			return q.DeleteExpiredReminderHistory(ctx, cutoff)
		},
	)
}

var errReminderChanged = errors.New("store: reminder changed before delivery")

// ClaimReminders records the whole group before the network call. If an answer
// wins the race, roll back the whole group and let the next sweep select it again.
func (g *SessionRepo) ClaimReminders(
	ctx context.Context,
	eventID string,
	rows []store.RequestReminder,
	at time.Time,
) (bool, error) {
	if len(rows) == 0 || eventID == "" {
		return false, errors.New("store: reminder event and requests are required")
	}
	var deliveryID string
	if len(rows) > 1 && rows[0].Step > 0 {
		deliveryID = rows[0].RequestID
	}
	err := g.withImmediateTransaction(ctx, "claim request reminders", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		claimedAt := sql.NullInt64{Int64: at.Unix(), Valid: true}
		for _, r := range rows {
			count, err := q.ClaimReminderStep(ctx, sqlcgen.ClaimReminderStepParams{
				ClaimedAt:   claimedAt,
				RequestKind: r.Kind,
				RequestID:   r.RequestID,
				Step:        int64(r.Step),
				ProfileID:   r.ProfileID,
				EventID:     eventID, DeliveryRequestID: deliveryID, Silent: boolInt64(r.Silent),
			})
			if err != nil {
				return err
			}
			if count != 1 {
				return errReminderChanged
			}
		}
		return nil
	})
	if errors.Is(err, errReminderChanged) {
		return false, nil
	}
	return err == nil, err
}

func (g *SessionRepo) SkipReminders(ctx context.Context, rows []store.RequestReminder) error {
	if len(rows) == 0 {
		return nil
	}
	return g.executeWriteQuery(
		ctx,
		"skip superseded reminder steps",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			for _, r := range rows {
				if err := q.SkipReminderStep(ctx, sqlcgen.SkipReminderStepParams{
					EventID:     r.EventID,
					RequestKind: r.Kind, RequestID: r.RequestID, Step: int64(r.Step), ProfileID: r.ProfileID,
				}); err != nil {
					return err
				}
			}
			return nil
		},
	)
}

func (g *SessionRepo) ConfirmReminder(ctx context.Context, eventID string) error {
	return g.executeWriteQuery(ctx, "confirm request reminder", func(ctx context.Context, q *sqlcgen.Queries) error {
		return q.ConfirmReminderEvent(ctx, eventID)
	})
}
