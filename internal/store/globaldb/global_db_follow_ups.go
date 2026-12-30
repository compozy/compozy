package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/followups"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

var _ followups.Store = (*InstanceRepo)(nil)

func followTime(t *time.Time) sql.NullInt64 {
	if t == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Valid: true, Int64: t.UnixMilli()}
}

func followItem(row sqlcgen.AgentFollowUp) followups.Item {
	date := func(v sql.NullInt64) *time.Time {
		if !v.Valid {
			return nil
		}
		return new(time.UnixMilli(v.Int64).UTC())
	}
	return followups.Item{
		ID:              row.ID,
		InstanceID:      row.InstanceID,
		Origin:          row.Origin,
		Kind:            row.Kind,
		Owner:           row.Owner,
		Title:           row.Title,
		Quote:           row.Quote.String,
		QuoteDigest:     row.QuoteDigest.String,
		DueAt:           date(row.DueAt),
		DueDateOnly:     row.DueDateOnly != 0,
		Timezone:        row.Timezone,
		Person:          row.Person,
		Subject:         row.Subject,
		SourceTool:      row.SourceTool,
		SourceAccount:   row.SourceAccount,
		SourceRef:       row.SourceRef,
		SourceSessionID: row.SourceSessionID.String,
		SourceTurnID:    row.SourceTurnID.String,
		SourceAnchor:    row.SourceAnchor,
		EvidenceAfter:   date(row.EvidenceAfter),
		State:           row.State,
		SnoozedUntil: date(
			row.SnoozedUntil,
		),
		DeadlineGeneration: row.DeadlineGeneration,
		NudgedGeneration:   row.NudgedGeneration,
		LastCheckAt: date(
			row.LastCheckAt,
		),
		LastCheckError: row.LastCheckError,
		ClosedAt:       date(row.ClosedAt),
		ClosedReason:   row.ClosedReason,
	}
}

func (r *InstanceRepo) ListFollowUps(ctx context.Context, f followups.Filter) ([]followups.Item, error) {
	rows, err := r.readQueries.ListFollowUps(
		ctx,
		sqlcgen.ListFollowUpsParams{InstanceID: f.InstanceID, FilterState: f.State},
	)
	if err != nil {
		return nil, err
	}
	items := make([]followups.Item, 0, len(rows))
	for _, row := range rows {
		items = append(items, followItem(row))
	}
	return items, nil
}
func (r *InstanceRepo) GetFollowUp(ctx context.Context, id string) (followups.Item, error) {
	row, err := r.readQueries.GetFollowUp(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return followups.Item{}, followups.ErrNotFound
	}
	return followItem(row), err
}

// CheckFollowUpSource accepts previous main sessions, but never a descendant or another instance.
func (r *InstanceRepo) CheckFollowUpSource(ctx context.Context, instanceID, sessionID string) error {
	return checkFollowUpSource(ctx, r.readQueries, instanceID, sessionID)
}

func checkFollowUpSource(ctx context.Context, q *sqlcgen.Queries, instanceID, sessionID string) error {
	owner, err := q.GetSessionInstanceID(ctx, sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return store.ErrSessionNotFound
	}
	if err != nil {
		return err
	}
	if !owner.Valid || owner.String != instanceID {
		return followups.ErrConflict
	}
	return nil
}

func (r *InstanceRepo) InsertFollowUp(ctx context.Context, item followups.Item) (followups.Item, bool, error) {
	id, err := store.NewID("fup")
	if err != nil {
		return followups.Item{}, false, err
	}
	text := func(s string) sql.NullString { return sql.NullString{Valid: s != "", String: s} }
	args := sqlcgen.InsertFollowUpParams{
		ID:         id,
		InstanceID: item.InstanceID,
		Origin:     item.Origin,
		Kind:       item.Kind,
		Owner:      item.Owner,
		Title:      item.Title,
		Quote: text(
			item.Quote,
		),
		QuoteDigest:     text(item.QuoteDigest),
		DueAt:           followTime(item.DueAt),
		DueDateOnly:     boolInt64(item.DueDateOnly),
		Timezone:        item.Timezone,
		Person:          item.Person,
		Subject:         item.Subject,
		SourceTool:      item.SourceTool,
		SourceAccount:   item.SourceAccount,
		SourceRef:       item.SourceRef,
		SourceSessionID: text(item.SourceSessionID),
		SourceTurnID:    text(item.SourceTurnID),
		SourceAnchor:    item.SourceAnchor,
		EvidenceAfter:   followTime(item.EvidenceAfter),
	}
	var saved sqlcgen.AgentFollowUp
	var created bool
	err = r.executeWriteQuery(ctx, "record follow-up", func(ctx context.Context, q *sqlcgen.Queries) error {
		i, err := q.GetAgentInstance(ctx, item.InstanceID)
		if errors.Is(err, sql.ErrNoRows) {
			return followups.ErrNotFound
		}
		if err != nil {
			return err
		}
		if i.ArchivedAt.Valid || item.Origin == "conversation" && i.FollowUpsEnabled == 0 {
			return followups.ErrConflict
		}
		if item.Origin == "conversation" {
			if err := checkFollowUpSource(ctx, q, item.InstanceID, item.SourceSessionID); err != nil {
				return err
			}
		}
		if item.SourceAnchor != "" {
			saved, err = q.GetFollowUpByAnchor(ctx, sqlcgen.GetFollowUpByAnchorParams{
				InstanceID: item.InstanceID, SourceSessionID: args.SourceSessionID,
				SourceTurnID: args.SourceTurnID, SourceAnchor: item.SourceAnchor,
			})
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		count, err := q.InsertFollowUp(ctx, args)
		if err != nil {
			return err
		}
		created = count == 1
		if created {
			saved, err = q.GetFollowUp(ctx, id)
		} else {
			saved, err = q.GetFollowUpByQuote(
				ctx,
				sqlcgen.GetFollowUpByQuoteParams{
					InstanceID:      item.InstanceID,
					SourceSessionID: args.SourceSessionID,
					SourceTurnID:    args.SourceTurnID,
					QuoteDigest:     args.QuoteDigest,
				},
			)
		}
		return err
	})
	return followItem(saved), created && err == nil, err
}

func (r *InstanceRepo) ChangeFollowUp(ctx context.Context, before, item followups.Item) (followups.Item, error) {
	return executeWriteQueryResult(
		ctx,
		r.repoBase,
		"change follow-up",
		func(ctx context.Context, q *sqlcgen.Queries) (followups.Item, error) {
			return changeFollowUp(ctx, q, before, item)
		},
	)
}
func changeFollowUp(ctx context.Context, q *sqlcgen.Queries, before, item followups.Item) (followups.Item, error) {
	n, err := q.ChangeFollowUp(ctx, sqlcgen.ChangeFollowUpParams{
		InstanceID:         before.InstanceID,
		ID:                 before.ID,
		PreviousState:      before.State,
		PreviousGeneration: before.DeadlineGeneration,
		PreviousNudge:      before.NudgedGeneration,
		State:              item.State,
		DueAt:              followTime(item.DueAt),
		DueDateOnly:        boolInt64(item.DueDateOnly),
		Timezone:           item.Timezone,
		SnoozedUntil:       followTime(item.SnoozedUntil),
		DeadlineGeneration: item.DeadlineGeneration,
		NudgedGeneration:   item.NudgedGeneration,
		LastCheckAt:        followTime(item.LastCheckAt),
		LastCheckError:     item.LastCheckError,
		ClosedAt:           followTime(item.ClosedAt),
		ClosedReason:       item.ClosedReason,
	})
	if err != nil {
		return followups.Item{}, err
	}
	if n != 1 {
		return followups.Item{}, followups.ErrConflict
	}
	row, err := q.GetFollowUp(ctx, before.ID)
	return followItem(row), err
}
