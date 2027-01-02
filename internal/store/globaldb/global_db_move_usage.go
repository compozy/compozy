package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"math/big"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type moveUsage struct {
	Day     string
	Daily   agentinstance.DailyBudgetUsage
	Monthly agentinstance.DailyBudgetUsage
}

func withCarriedUsage(
	ctx context.Context,
	q *sqlcgen.Queries,
	id, period, key string,
	local agentinstance.DailyBudgetUsage,
) (agentinstance.DailyBudgetUsage, error) {
	row, err := q.ReadCarriedUsage(ctx, sqlcgen.ReadCarriedUsageParams{InstanceID: id, Period: period, PeriodKey: key})
	if errors.Is(err, sql.ErrNoRows) {
		return local, nil
	}
	if err != nil {
		return local, err
	}
	carried, err := decodeDailyUsage(row.TotalTokens, row.UsdTotal, row.HasUnpricedUsage, 0)
	if err != nil {
		return local, err
	}
	err = addMonthlyUsage(&local, carried)
	return local, err
}

func readMoveUsage(ctx context.Context, q *sqlcgen.Queries, profile, id string, at time.Time) (moveUsage, error) {
	u := moveUsage{Day: store.LocalDay(at)}
	var err error
	u.Daily, err = readDailyBudgetUsage(ctx, q, profile, id, u.Day)
	if err != nil {
		return u, err
	}
	u.Monthly, err = readMonthlyUsage(ctx, q, profile, id, at)
	return u, err
}

func applyMoveUsage(ctx context.Context, q *sqlcgen.Queries, profile, id string, generation int64, u *moveUsage) error {
	at, err := time.ParseInLocation(time.DateOnly, u.Day, time.Local)
	if err != nil {
		return err
	}
	daily, err := localDailyUsage(ctx, q, profile, id, u.Day)
	if err != nil {
		return err
	}
	monthly, err := localMonthlyUsage(ctx, q, profile, id, at)
	if err != nil {
		return err
	}
	for _, p := range []struct {
		period, key  string
		total, local agentinstance.DailyBudgetUsage
	}{{"day", u.Day, u.Daily, daily}, {"month", agentinstance.BudgetMonth(at), u.Monthly, monthly}} {
		old, err := q.ReadCarriedUsage(
			ctx,
			sqlcgen.ReadCarriedUsageParams{InstanceID: id, Period: p.period, PeriodKey: p.key},
		)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if old.Generation >= generation {
			continue
		}
		// The source total already includes all earlier trips. Subtract only this computer's receipts.
		row := sqlcgen.SaveCarriedUsageParams{
			InstanceID:  id,
			Period:      p.period,
			PeriodKey:   p.key,
			Generation:  generation,
			TotalTokens: p.total.Tokens - p.local.Tokens,
		}
		if err := p.total.Validate(); err != nil || row.TotalTokens < 0 {
			return errDailyBudgetTotalsInvalid
		}
		if p.total.USD != nil || p.local.USD != nil {
			n := new(big.Rat)
			if p.total.USD != nil {
				n.Set(p.total.USD)
			}
			if p.local.USD != nil {
				n.Sub(n, p.local.USD)
			}
			if n.Sign() < 0 {
				return errDailyBudgetTotalsInvalid
			}
			row.UsdTotal = sql.NullString{String: n.RatString(), Valid: true}
		}
		if p.total.HasUnpricedUsage {
			row.HasUnpricedUsage = 1
		}
		if err := q.SaveCarriedUsage(ctx, row); err != nil {
			return err
		}
	}
	return nil
}
