package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"github.com/compozy/compozy/internal/operations"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// BeginAutomationEffect serializes the pending change lookup and the write reservation.
func (g *AutomationRepo) BeginAutomationEffect(ctx context.Context, session, turn, digest, tool, target string) (
	confirm func(context.Context, []byte) error, cached []byte, err error,
) {
	lookup := sqlcgen.ActiveAutomationChangeParams{
		SessionID: nullableAutomationString(session),
		TurnID:    nullableAutomationString(turn),
	}
	if _, err := g.readQueries.ActiveAutomationChange(ctx, lookup); errors.Is(err, sql.ErrNoRows) {
		return nil, nil, nil
	} else if err != nil {
		return nil, nil, err
	}
	err = g.withImmediateTransaction(ctx, "reserve automation effect", func(tx globalSQLExecutor) error {
		q := sqlcgen.New(tx)
		p, err := q.ActiveAutomationChange(ctx, lookup)
		if errors.Is(err, sql.ErrNoRows) {
			return operations.ErrTransition
		}
		if err != nil {
			return err
		}
		key := sqlcgen.GetAutomationEffectParams{JobID: p.OwnerID, ChangeKey: p.ChangeKey, EffectDigest: digest}
		// An uncertain equal write blocks reuse even when an earlier call has a receipt.
		var unused *sqlcgen.AutomationChangeEffect
		for n := 1; ; n++ {
			prior, err := q.GetAutomationEffect(ctx, key)
			if errors.Is(err, sql.ErrNoRows) {
				break
			}
			if err != nil {
				return err
			}
			if prior.State == string(operations.Sent) {
				return operations.ErrUncertain
			}
			if unused == nil && (prior.RunID != p.PendingRunID || prior.Attempt != p.Attempt) {
				unused = &prior
			}
			key.EffectDigest = digest + ":" + strconv.Itoa(n)
		}
		if unused != nil {
			claimed, err := q.ClaimAutomationReceipt(ctx, sqlcgen.ClaimAutomationReceiptParams{
				JobID: p.OwnerID, ChangeKey: p.ChangeKey, EffectDigest: unused.EffectDigest,
				RunID: p.PendingRunID, Attempt: p.Attempt,
			})
			if err != nil {
				return err
			}
			if claimed != 1 {
				return operations.ErrTransition
			}
			cached = []byte(unused.ResultJson)
			return nil
		}
		sent := sqlcgen.SendAutomationEffectParams{JobID: p.OwnerID, ChangeKey: p.ChangeKey, RunID: p.PendingRunID,
			Attempt: p.Attempt, EffectDigest: key.EffectDigest, ToolID: tool, Target: target,
			At: store.FormatTimestamp(g.now())}
		if err := q.SendAutomationEffect(ctx, sent); err != nil {
			return err
		}
		confirm = func(ctx context.Context, receipt []byte) error { return g.confirmAutomationEffect(ctx, sent, receipt) }
		return nil
	})
	return confirm, cached, err
}

func (g *AutomationRepo) confirmAutomationEffect(
	ctx context.Context,
	sent sqlcgen.SendAutomationEffectParams,
	receipt []byte,
) error {
	n, err := executeWriteQueryResult(
		ctx,
		g.repoBase,
		"confirm automation effect",
		func(ctx context.Context, q *sqlcgen.Queries) (int64, error) {
			return q.ConfirmAutomationEffect(ctx, sqlcgen.ConfirmAutomationEffectParams{
				JobID: sent.JobID, ChangeKey: sent.ChangeKey, RunID: sent.RunID, EffectDigest: sent.EffectDigest,
				Attempt: sent.Attempt, ResultJson: string(receipt), At: store.FormatTimestamp(g.now()),
			})
		},
	)
	if err != nil {
		return err
	}
	if n != 1 {
		return operations.ErrTransition
	}
	return nil
}
