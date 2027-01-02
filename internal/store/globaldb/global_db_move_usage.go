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
	if u.Daily.Validate() != nil || u.Monthly.Validate() != nil {
		return errDailyBudgetTotalsInvalid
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
		previous, err := decodeDailyUsage(old.TotalTokens, old.UsdTotal, old.HasUnpricedUsage, 0)
		if err != nil {
			return err
		}
		// A restored source can predate this computer's receipts and its last import.
		row := sqlcgen.SaveCarriedUsageParams{
			InstanceID: id, Period: p.period, PeriodKey: p.key, Generation: generation,
			TotalTokens: max(p.total.Tokens-p.local.Tokens, previous.Tokens, 0),
			UsdTotal:    moveCarriedUSD(p.total.USD, p.local.USD, previous.USD),
		}
		if p.total.HasUnpricedUsage || previous.HasUnpricedUsage {
			row.HasUnpricedUsage = 1
		}
		if err := q.SaveCarriedUsage(ctx, row); err != nil {
			return err
		}
	}
	return nil
}

func moveCarriedUSD(source, local, previous *big.Rat) sql.NullString {
	if source == nil && local == nil && previous == nil {
		return sql.NullString{}
	}
	carried := new(big.Rat)
	if source != nil {
		carried.Set(source)
	}
	if local != nil {
		carried.Sub(carried, local)
	}
	if carried.Sign() < 0 {
		carried.SetInt64(0)
	}
	if previous != nil && carried.Cmp(previous) < 0 {
		carried.Set(previous)
	}
	return sql.NullString{String: carried.RatString(), Valid: true}
}
