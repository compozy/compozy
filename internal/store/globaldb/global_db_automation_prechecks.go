package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const automationNoticeKind = "automation"

func automationPosition(ctx context.Context, q *sqlcgen.Queries, kind, id string) (model.Position, error) {
	p, err := q.GetAutomationPosition(ctx, sqlcgen.GetAutomationPositionParams{OwnerKind: kind, OwnerID: id})
	if errors.Is(err, sql.ErrNoRows) {
		return model.Position{OwnerKind: kind, OwnerID: id}, nil
	}
	if err != nil {
		return model.Position{}, err
	}
	return model.Position{
		OwnerKind:      p.OwnerKind,
		OwnerID:        p.OwnerID,
		ChangeKey:      p.ChangeKey,
		RefDigest:      p.RefDigest,
		Generation:     p.Generation,
		State:          p.State,
		PendingState:   p.PendingState,
		PendingItems:   p.PendingItemsJson,
		PendingRunID:   p.PendingRunID,
		PendingReceipt: p.PendingReceipt,
		LastCheckedAt:  p.LastCheckedAt,
		LastChangedAt:  p.LastChangedAt,
		FailureStreak:  p.FailureStreak,
		LastErrorCode:  p.LastErrorCode,
		NextCheckAt:    p.NextCheckAt,
	}, nil
}

func (g *AutomationRepo) AutomationPosition(ctx context.Context, kind, id string) (model.Position, error) {
	return automationPosition(ctx, g.readQueries, kind, id)
}

func (g *AutomationRepo) SaveAutomationPosition(ctx context.Context, u *model.PositionUpdate) error {
	return g.withImmediateTransaction(ctx, "save automation position", func(tx globalSQLExecutor) error {
		q := sqlcgen.New(tx)
		p := &u.After
		old, err := automationPosition(ctx, q, p.OwnerKind, p.OwnerID)
		if err != nil {
			return err
		}
		if old != u.Before {
			return model.ErrPositionChanged
		}
		if old.OwnerKind == "job" && old.ChangeKey != "" && old.ChangeKey != p.ChangeKey {
			if err := q.ClearAutomationEffects(
				ctx,
				sqlcgen.ClearAutomationEffectsParams{JobID: p.OwnerID, ChangeKey: old.ChangeKey},
			); err != nil {
				return err
			}
		}
		if u.NoticeID != "" {
			if err := q.InsertOperatorNotice(ctx, sqlcgen.InsertOperatorNoticeParams{
				ID: u.NoticeID, ProfileID: u.ProfileID, WorkspaceID: nullableAutomationString(u.WorkspaceID),
				Kind: automationNoticeKind, Action: "precheck_failed", Resource: p.OwnerID,
				Title: "Automation precheck failed", Body: p.LastErrorCode, CreatedAt: p.LastCheckedAt,
			}); err != nil {
				return err
			}
		}
		if err := saveDiscards(ctx, q, u.Discards, g.now()); err != nil {
			return err
		}
		return q.SaveAutomationPosition(ctx, sqlcgen.SaveAutomationPositionParams{
			OwnerKind:        p.OwnerKind,
			OwnerID:          p.OwnerID,
			ChangeKey:        p.ChangeKey,
			RefDigest:        p.RefDigest,
			Generation:       p.Generation,
			State:            p.State,
			PendingState:     p.PendingState,
			PendingItemsJson: p.PendingItems,
			PendingRunID:     p.PendingRunID,
			PendingReceipt:   p.PendingReceipt,
			LastCheckedAt:    p.LastCheckedAt,
			LastChangedAt:    p.LastChangedAt,
			FailureStreak:    p.FailureStreak,
			LastErrorCode:    p.LastErrorCode,
			NextCheckAt:      p.NextCheckAt,
		})
	})
}

func (g *AutomationRepo) RecoverAutomationHandover(ctx context.Context, id string, now time.Time) (bool, error) {
	n, err := executeWriteQueryResult(ctx, g.repoBase, "recover automation handover",
		func(ctx context.Context, q *sqlcgen.Queries) (int64, error) {
			return q.RecoverAutomationHandover(
				ctx,
				sqlcgen.RecoverAutomationHandoverParams{ID: id, Now: nullableAutomationTime(&now)},
			)
		})
	return n > 0, err
}

func (g *AutomationRepo) AutomationContinuation(ctx context.Context, id, key string) (string, error) {
	rows, err := g.readQueries.ListAutomationEffects(
		ctx,
		sqlcgen.ListAutomationEffectsParams{JobID: id, ChangeKey: key},
	)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, row := range rows {
		fmt.Fprintf(&b, "\n%s %s %s", row.At, row.ToolID, row.Target)
	}
	return b.String(), nil
}

func saveDiscards(ctx context.Context, q *sqlcgen.Queries, events []model.DiscardedEvent, now time.Time) error {
	if err := q.ExpireAutomationDiscards(ctx, store.FormatTimestamp(now.Add(-7*24*time.Hour))); err != nil {
		return err
	}
	if len(events) == 0 {
		return nil
	}
	for i := range events {
		e := &events[i]
		if err := q.SaveAutomationDiscard(ctx, sqlcgen.SaveAutomationDiscardParams{
			ID:            e.ID,
			TriggerID:     e.TriggerID,
			JobID:         e.JobID,
			DeliveryID:    e.DeliveryID,
			RuleIndex:     int64(e.RuleIndex),
			Title:         e.Title,
			Summary:       e.Summary,
			ContentDigest: e.ContentDigest,
			RoutingJson:   e.Routing,
			Payload:       e.Payload,
			At:            store.FormatTimestamp(e.At),
		}); err != nil {
			return err
		}
	}
	return q.TrimAutomationDiscards(
		ctx,
		sqlcgen.TrimAutomationDiscardsParams{JobID: events[0].JobID, TriggerID: events[0].TriggerID},
	)
}

func (g *AutomationRepo) FailingPrechecks(ctx context.Context) (int, error) {
	count, err := g.readQueries.CountFailingAutomationPrechecks(ctx)
	return int(count), err
}
