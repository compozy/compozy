package globaldb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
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

func followItem(row *sqlcgen.AgentFollowUp) followups.Item {
	date := func(v sql.NullInt64) *time.Time {
		if !v.Valid {
			return nil
		}
		return new(time.UnixMilli(v.Int64).UTC())
	}
	return followups.Item{
		ID:                row.ID,
		Expects:           row.Expects,
		AnswerMessageID:   row.AnswerMessageID,
		AnswerText:        row.AnswerText,
		AnswerAt:          date(row.AnswerAt),
		AnswerVerdict:     row.AnswerVerdict,
		NameRequiredUntil: date(row.NameRequiredUntil),
		InstanceID:        row.InstanceID,
		Origin:            row.Origin,
		Kind:              row.Kind,
		Owner:             row.Owner,
		Title:             row.Title,
		Quote:             row.Quote.String,
		QuoteDigest:       row.QuoteDigest.String,
		DueAt:             date(row.DueAt),
		DueDateOnly:       row.DueDateOnly != 0,
		Timezone:          row.Timezone,
		Person:            row.Person,
		Subject:           row.Subject,
		SourceTool:        row.SourceTool,
		SourceAccount:     row.SourceAccount,
		SourceRef:         row.SourceRef,
		SourceSessionID:   row.SourceSessionID.String,
		SourceTurnID:      row.SourceTurnID.String,
		SourceAnchor:      row.SourceAnchor,
		EvidenceAfter:     date(row.EvidenceAfter),
		State:             row.State,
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
	for i := range rows {
		items = append(items, followItem(&rows[i]))
	}
	return items, nil
}
func (r *InstanceRepo) GetFollowUp(ctx context.Context, id string) (followups.Item, error) {
	row, err := r.readQueries.GetFollowUp(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return followups.Item{}, followups.ErrNotFound
	}
	return followItem(&row), err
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

// The prefix identifies the request. The suffix keeps its original content digest after an edit.
func followUpIdentity(item *followups.Item) (id, prefix string, err error) {
	if item.RequestID == "" {
		id, err = store.NewID("fup")
		return id, "", err
	}
	key := sha256.Sum256([]byte(item.InstanceID + "\x00" + item.RequestID))
	prefix = fmt.Sprintf("fup_%x_", key[:16])
	payload, err := json.Marshal(followups.CreateInput{
		Title: item.Title, Kind: item.Kind, Owner: item.Owner, Expects: item.Expects,
		DueAt: item.DueAt, DueDateOnly: item.DueDateOnly, Timezone: item.Timezone,
		Person: item.Person, Subject: item.Subject, SourceTool: item.SourceTool,
		SourceAccount: item.SourceAccount, SourceRef: item.SourceRef,
	})
	if err != nil {
		return "", "", err
	}
	digest := sha256.Sum256(payload)
	return fmt.Sprintf("%s%x", prefix, digest[:16]), prefix, nil
}

func newFollowUpRow(id string, item *followups.Item) sqlcgen.InsertFollowUpParams {
	text := func(s string) sql.NullString { return sql.NullString{Valid: s != "", String: s} }
	return sqlcgen.InsertFollowUpParams{
		ID:              id,
		Expects:         item.Expects,
		InstanceID:      item.InstanceID,
		Origin:          item.Origin,
		Kind:            item.Kind,
		Owner:           item.Owner,
		Title:           item.Title,
		Quote:           text(item.Quote),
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
}

func (r *InstanceRepo) InsertFollowUp(ctx context.Context, item followups.Item) (followups.Item, bool, error) {
	id, prefix, err := followUpIdentity(&item)
	if err != nil {
		return followups.Item{}, false, err
	}
	args := newFollowUpRow(id, &item)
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
		if prefix != "" {
			// Hexadecimal suffixes sort before "g" in the primary key index.
			saved, err = q.GetManualFollowUpByRequest(ctx, sqlcgen.GetManualFollowUpByRequestParams{
				InstanceID: item.InstanceID, FirstID: prefix, EndID: prefix + "g",
			})
			if err == nil && saved.ID != id {
				return followups.ErrConflict
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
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
	return followItem(&saved), created && err == nil, err
}

func (r *InstanceRepo) ChangeFollowUp(
	ctx context.Context, in followups.UpdateInput, now time.Time,
) (followups.Item, error) {
	return executeWriteQueryResult(
		ctx,
		r.repoBase,
		"change follow-up",
		func(ctx context.Context, q *sqlcgen.Queries) (followups.Item, error) {
			row, err := q.GetFollowUp(ctx, in.ID)
			if errors.Is(err, sql.ErrNoRows) || err == nil && row.InstanceID != in.InstanceID {
				return followups.Item{}, followups.ErrNotFound
			}
			if err != nil {
				return followups.Item{}, err
			}
			before := followItem(&row)
			item, err := before.Change(in, now)
			if err != nil {
				return followups.Item{}, err
			}
			return changeFollowUp(ctx, q, before, item, now)
		},
	)
}
func changeFollowUp(
	ctx context.Context, q *sqlcgen.Queries, before, item followups.Item, now time.Time,
) (followups.Item, error) {
	n, err := q.ChangeFollowUp(ctx, sqlcgen.ChangeFollowUpParams{
		InstanceID:         before.InstanceID,
		ID:                 before.ID,
		PreviousState:      before.State,
		PreviousExpects:    before.Expects,
		Expects:            item.Expects,
		AnswerMessageID:    item.AnswerMessageID,
		AnswerAt:           followTime(item.AnswerAt),
		AnswerText:         item.AnswerText,
		AnswerVerdict:      item.AnswerVerdict,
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
	if before.Expects == followups.Approval && (item.ClosedAt != nil || item.Expects != before.Expects ||
		item.Person != before.Person || item.SourceRef != before.SourceRef || item.SourceAccount != before.SourceAccount) {
		if err := protectApprovalPeers(ctx, q, before, now); err != nil {
			return followups.Item{}, err
		}
	}
	row, err := q.GetFollowUp(ctx, before.ID)
	return followItem(&row), err
}

// Match people with the same Unicode case folding as the answer rules. SQLite NOCASE only folds ASCII.
func protectApprovalPeers(ctx context.Context, q *sqlcgen.Queries, before followups.Item, now time.Time) error {
	rows, err := q.ListFollowUps(ctx, sqlcgen.ListFollowUpsParams{InstanceID: before.InstanceID})
	if err != nil {
		return err
	}
	for i := range rows {
		row := &rows[i]
		if !before.ApprovalPeer(followItem(row)) {
			continue
		}
		if err := q.RequireFollowUpName(ctx, sqlcgen.RequireFollowUpNameParams{
			ID:         row.ID,
			InstanceID: before.InstanceID,
			UntilMs:    followTime(&now),
		}); err != nil {
			return err
		}
	}
	return nil
}
