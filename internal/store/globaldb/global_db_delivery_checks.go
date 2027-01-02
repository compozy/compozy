package globaldb

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (g *SessionRepo) DeliveryMain(ctx context.Context, id string) (store.DeliveryMain, error) {
	row, err := g.readQueries.DeliveryMain(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.DeliveryMain{}, nil
	}
	return store.DeliveryMain{
		InstanceID:    row.ID,
		SessionID:     row.MainSessionID.String,
		WorkspaceID:   row.WorkspaceID,
		ProfileID:     row.ProfileID,
		Active:        row.State == instanceStateActive,
		ActChild:      !row.InstanceID.Valid,
		ChildArchived: !row.InstanceID.Valid && row.ArchivedAt.Valid,
	}, err
}

func deliveryRow(row sqlcgen.TurnCheck) store.DeliveryCheck {
	// Keep the zero value comparable with the SQL default for an empty list.
	if row.EvidenceJson == "[]" {
		row.EvidenceJson = ""
	}
	return store.DeliveryCheck{
		Gap:                 row.Gap,
		NextAction:          row.NextAction,
		EvidenceJSON:        row.EvidenceJson,
		OriginSessionID:     row.OriginSessionID,
		RequestID:           row.RequestID,
		CheckedTurnID:       row.CheckedTurnID,
		State:               row.State,
		CorrectionSessionID: row.CorrectionSessionID.String,
		CorrectionMessageID: row.CorrectionMessageID,
		UpdatedAt:           row.UpdatedAt,
		PublishedAt:         row.PublishedAt,
	}
}

func (g *SessionRepo) PendingDeliveryChecks(ctx context.Context, now time.Time) ([]store.DeliveryCheck, error) {
	if err := g.withImmediateTransaction(ctx, "expire delivery checks", func(exec globalSQLExecutor) error {
		return sqlcgen.New(exec).ExpireDeliveryChecks(ctx, now.AddDate(0, 0, -30).UnixMilli())
	}); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.PendingDeliveryChecks(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]store.DeliveryCheck, 0, len(rows))
	for _, row := range rows {
		out = append(out, deliveryRow(row))
	}
	return out, nil
}

func readDelivery(ctx context.Context, q *sqlcgen.Queries, origin, id string) (store.DeliveryCheck, error) {
	row, err := q.GetDeliveryCheck(ctx, sqlcgen.GetDeliveryCheckParams{OriginSessionID: origin, RequestID: id})
	if errors.Is(err, sql.ErrNoRows) {
		return store.DeliveryCheck{}, nil
	}
	return deliveryRow(row), err
}

func (g *SessionRepo) DeliveryCheck(ctx context.Context, origin, id string) (store.DeliveryCheck, error) {
	return readDelivery(ctx, g.readQueries, origin, id)
}

func (g *SessionRepo) DeliveryInput(ctx context.Context, c store.DeliveryCheck) (store.SessionInputQueueEntry, error) {
	return deliveryInput(ctx, g.readQueries, c)
}

func deliveryInput(
	ctx context.Context,
	q *sqlcgen.Queries,
	c store.DeliveryCheck,
) (store.SessionInputQueueEntry, error) {
	var empty store.SessionInputQueueEntry
	if c.CorrectionMessageID == "" {
		return empty, nil
	}
	row, err := q.GetSyntheticReceiptInput(
		ctx,
		sqlcgen.GetSyntheticReceiptInputParams{SessionID: c.CorrectionSessionID, MessageID: c.CorrectionMessageID},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return empty, nil
	}
	if err != nil {
		return empty, err
	}
	return sessionInputQueueFromGenerated(&row)
}

func enqueueCorrection(
	ctx context.Context,
	exec globalSQLExecutor,
	t store.DeliveryTransition,
) (store.SessionInputQueueEntry, error) {
	var empty store.SessionInputQueueEntry
	req := t.Input.Normalize()
	if err := req.Validate(); err != nil {
		return empty, err
	}
	if err := validateCallerOwnedQueueIdentity(req); err != nil {
		return empty, err
	}
	if req.OwnerKind != store.SessionInputOwnerSynthetic || req.HumanIngress ||
		req.OriginClass != store.SessionInputOriginClassSynthetic ||
		req.MessageID != t.After.CorrectionID() ||
		req.MessageID != t.After.CorrectionMessageID ||
		req.SessionID != t.After.CorrectionSessionID ||
		req.SyntheticPrompt.CoalescedWakes() != 0 ||
		t.After.State != inputStatusQueued {
		return empty, errors.New("store: invalid delivery correction")
	}
	current, err := deliveryInput(ctx, sqlcgen.New(exec), t.Before)
	if err != nil {
		return empty, err
	}
	old := t.Previous
	if old == nil || old.ID != current.ID || old.Status != current.Status || old.TurnID != current.TurnID ||
		current.Status == store.SessionInputQueueStatusDispatching || current.Status == store.SessionInputQueueStatusSent ||
		current.Status == store.SessionInputQueueStatusQueued && current.SessionID == req.SessionID {
		return empty, errors.New("store: delivery receipt changed")
	}
	return replaceSyntheticReceiptInput(ctx, exec, &current, req)
}

// TransitionDelivery fences a model response or ledger read against the durable owner and newer human inputs.
func (g *SessionRepo) TransitionDelivery(ctx context.Context, t store.DeliveryTransition) (bool, error) {
	var entry store.SessionInputQueueEntry
	saved := false
	next := t.After
	err := g.withImmediateTransaction(ctx, "record delivery check", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		old, err := readDelivery(ctx, q, next.OriginSessionID, next.RequestID)
		if err != nil || old != t.Before {
			return err
		}
		main, err := q.DeliveryMain(ctx, next.OriginSessionID)
		if err != nil {
			return err
		}
		if !t.Since.IsZero() {
			stale, err := q.DeliverySuperseded(
				ctx,
				sqlcgen.DeliverySupersededParams{
					OriginSessionID: next.OriginSessionID,
					Since:           store.FormatTimestamp(t.Since),
					TurnID:          next.CheckedTurnID,
				},
			)
			if err != nil {
				return err
			}
			if stale {
				next.State = globalDBStatusSuperseded
				next.CorrectionSessionID = old.CorrectionSessionID
				next.CorrectionMessageID = old.CorrectionMessageID
			}
		}
		if next.State != globalDBStatusSuperseded && t.Input != nil {
			if main.MainSessionID.String != t.Input.SessionID || main.State != instanceStateActive ||
				(!main.InstanceID.Valid && main.ArchivedAt.Valid) {
				return errors.New("store: delivery destination changed")
			}
			entry, err = enqueueCorrection(ctx, exec, t)
			if err != nil {
				return err
			}
		}
		if err := saveDeliveryCheck(ctx, q, next); err != nil {
			return err
		}
		saved = next.State != globalDBStatusSuperseded
		if saved {
			return recordActDelivery(ctx, q, next)
		}
		return nil
	})
	if err == nil && entry.ID != "" {
		g.observeHeldInstanceInput(ctx, &entry)
	}
	return saved && err == nil, err
}

func saveDeliveryCheck(ctx context.Context, q *sqlcgen.Queries, next store.DeliveryCheck) error {
	return q.SaveDeliveryCheck(ctx, sqlcgen.SaveDeliveryCheckParams{
		Gap:             next.Gap,
		NextAction:      next.NextAction,
		EvidenceJson:    cmp.Or(next.EvidenceJSON, "[]"),
		OriginSessionID: next.OriginSessionID,
		RequestID:       next.RequestID,
		State:           next.State,
		CheckedTurnID:   next.CheckedTurnID,
		CorrectionSessionID: nullableSessionString(
			next.CorrectionSessionID,
		),
		CorrectionMessageID: next.CorrectionMessageID,
		UpdatedAt:           next.UpdatedAt,
	})
}

func recordActDelivery(ctx context.Context, q *sqlcgen.Queries, next store.DeliveryCheck) error {
	if strings.HasPrefix(next.RequestID, "job:") && next.State != "checking" && next.State != inputStatusQueued {
		state := next.State
		if state == "due" {
			state = "continue"
		}
		return q.RecordActDelivery(
			ctx,
			sqlcgen.RecordActDeliveryParams{
				SessionID:     nullableSessionString(next.OriginSessionID),
				MessageID:     nullableSessionString(next.RequestID),
				DeliveryState: state,
			},
		)
	}
	return nil
}

func (g *SessionRepo) MarkDeliveryPublished(ctx context.Context, row store.DeliveryCheck, at time.Time) error {
	return g.withImmediateTransaction(ctx, "mark delivery published", func(exec globalSQLExecutor) error {
		return sqlcgen.New(exec).MarkDeliveryPublished(ctx, sqlcgen.MarkDeliveryPublishedParams{
			OriginSessionID: row.OriginSessionID, RequestID: row.RequestID, CheckedTurnID: row.CheckedTurnID,
			State: row.State, UpdatedAt: row.UpdatedAt, PublishedAt: at.UnixMilli(),
		})
	})
}
