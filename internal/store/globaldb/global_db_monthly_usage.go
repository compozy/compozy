package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"math"
	"math/big"
	"strconv"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const monthlyConfigKey = "always_on.monthly_limits"

// SharedMonthlyLimitEnabled reports whether boot recovery already includes all owners.
func (r *InstanceRepo) SharedMonthlyLimitEnabled(ctx context.Context) (bool, error) {
	if err := r.checkReady(ctx, "read shared monthly limits"); err != nil {
		return false, err
	}
	limits, err := globalMonthlyLimits(ctx, r.readQueries)
	return limits.Enabled(), err
}

// Every dispatch transaction reads this projection. The daemon refreshes it after receipt recovery.
func (g *GlobalDB) SetGlobalMonthlyBudget(ctx context.Context, limits agentinstance.MonthlyBudgetLimits) error {
	if err := limits.Validate(); err != nil {
		return err
	}
	return store.ExecuteWriteOperation(
		ctx,
		g.db,
		"publish global monthly limits",
		func(ctx context.Context, tx *store.WriteTx) error {
			q := sqlcgen.New(tx)
			old, err := globalMonthlyLimits(ctx, q)
			if err != nil {
				return err
			}
			at := g.now()
			if old != limits {
				if err := resetMonthlyOverrides(ctx, q, at, old, limits); err != nil {
					return err
				}
			}
			if !limits.Enabled() {
				if !old.Enabled() {
					return nil
				}
				// A change to the limit cannot release an operator-owned pause.
				return q.DeleteAppMetadata(ctx, monthlyConfigKey)
			}
			if old != limits {
				data, err := json.Marshal(limits)
				if err != nil {
					return err
				}
				if err := q.UpsertAppMetadata(
					ctx,
					sqlcgen.UpsertAppMetadataParams{
						Key:       monthlyConfigKey,
						Value:     string(data),
						UpdatedAt: store.FormatTimestamp(at),
					},
				); err != nil {
					return err
				}
			}
			ids, err := q.MonthlyBudgetRecipients(ctx)
			if err != nil {
				return err
			}
			for _, id := range ids {
				row, err := q.GetAgentInstance(ctx, id)
				if err != nil {
					return err
				}
				if _, err := assessMonthlyBudgets(ctx, q, row, at); err != nil {
					return err
				}
			}
			return nil
		},
	)
}

func resetMonthlyOverrides(
	ctx context.Context, q *sqlcgen.Queries, at time.Time, old, limits agentinstance.MonthlyBudgetLimits,
) error {
	if limits.Enabled() {
		if err := checkMonthlyHistory(ctx, q, "", at); err != nil {
			return err
		}
	}
	month := agentinstance.BudgetMonth(at)
	if err := q.ClearGlobalMonthlyResumes(ctx, month); err != nil {
		return err
	}
	// A higher limit preserves individual exceptions to an outstanding global pause.
	// A new or lower cap in either dimension requires a new operator decision.
	tighterTokens := limits.Tokens > 0 && (old.Tokens == 0 || limits.Tokens < old.Tokens)
	tighterUSD := limits.USD > 0 && (old.USD == 0 || limits.USD < old.USD)
	if tighterTokens || tighterUSD {
		return q.ClearMonthlyAgentExceptions(ctx, month)
	}
	return nil
}

func globalMonthlyLimits(ctx context.Context, q *sqlcgen.Queries) (agentinstance.MonthlyBudgetLimits, error) {
	var limits agentinstance.MonthlyBudgetLimits
	data, err := q.GetAppMetadata(ctx, monthlyConfigKey)
	if errors.Is(err, sql.ErrNoRows) {
		return limits, nil
	}
	if err != nil {
		return limits, err
	}
	if err := json.Unmarshal([]byte(data), &limits); err != nil {
		return limits, err
	}
	return limits, limits.Validate()
}

func instanceMonthlyLimits(row sqlcgen.AgentInstance) (agentinstance.MonthlyBudgetLimits, error) {
	l := agentinstance.MonthlyBudgetLimits{Tokens: row.MonthlyLimitTokens.Int64}
	if row.MonthlyLimitUsd.Valid {
		amount, err := strconv.ParseFloat(row.MonthlyLimitUsd.String, 64)
		if err != nil {
			return l, err
		}
		l.USD = amount
	}
	return l, l.Validate()
}

func readMonthlyUsage(
	ctx context.Context,
	q *sqlcgen.Queries,
	profile, scope string,
	at time.Time,
) (agentinstance.DailyBudgetUsage, error) {
	used, err := localMonthlyUsage(ctx, q, profile, scope, at)
	if err != nil || scope == agentinstance.GlobalBudgetScope {
		return used, err
	}
	return withCarriedUsage(ctx, q, scope, "month", agentinstance.BudgetMonth(at), used)
}

func localMonthlyUsage(
	ctx context.Context,
	q *sqlcgen.Queries,
	profile, scope string,
	at time.Time,
) (agentinstance.DailyBudgetUsage, error) {
	var used agentinstance.DailyBudgetUsage
	target := scope
	if scope == agentinstance.GlobalBudgetScope {
		target = ""
	}
	local := at.In(time.Local)
	first := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, time.Local)
	bounds := sqlcgen.ListMonthlyBudgetUsageParams{
		ProfileID: profile,
		Target:    target,
		StartDay:  first.Format(time.DateOnly),
		EndDay:    first.AddDate(0, 1, 0).Format(time.DateOnly),
	}
	days, err := q.ListMonthlyBudgetUsage(ctx, bounds)
	if err != nil {
		return used, err
	}
	for _, row := range days {
		day, err := decodeDailyUsage(row.TotalTokens, row.UsdTotal, row.HasUnpricedUsage, row.Invalid)
		if err != nil {
			return used, err
		}
		if err := addMonthlyUsage(&used, day); err != nil {
			return used, err
		}
	}
	// Days from before daily projections can still have canonical receipts.
	missing, err := q.MissingMonthlyBudgetDays(ctx, sqlcgen.MissingMonthlyBudgetDaysParams(bounds))
	if err != nil {
		return used, err
	}
	for _, row := range missing {
		day, err := scanDailyBudgetReceipts(ctx, q, profile, row.InstanceID, row.Day)
		if err != nil {
			return used, err
		}
		if err := addMonthlyUsage(&used, day); err != nil {
			return used, err
		}
	}
	return used, nil
}

func addMonthlyUsage(total *agentinstance.DailyBudgetUsage, day agentinstance.DailyBudgetUsage) error {
	if day.Tokens > math.MaxInt64-total.Tokens {
		return errDailyBudgetTotalsInvalid
	}
	total.Tokens += day.Tokens
	total.HasUnpricedUsage = total.HasUnpricedUsage || day.HasUnpricedUsage
	if day.USD != nil {
		if total.USD == nil {
			total.USD = new(big.Rat)
		}
		total.USD.Add(total.USD, day.USD)
	}
	return nil
}

func checkMonthlyHistory(ctx context.Context, q *sqlcgen.Queries, id string, at time.Time) error {
	local := at.In(time.Local)
	first := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, time.Local)
	n, err := q.CountUncertainMonthlyHistory(ctx, sqlcgen.CountUncertainMonthlyHistoryParams{
		StartDay: first.Format(time.DateOnly), EndDay: first.AddDate(0, 1, 0).Format(time.DateOnly), Target: id,
	})
	if err != nil {
		return err
	}
	if n != 0 {
		return agentinstance.ErrBudgetHistoryUncertain
	}
	return nil
}

// Missing ownership affects every agent that shares the total. Missing prices do not.
func uncertainMonthlySpend(ctx context.Context, q *sqlcgen.Queries, profile, scope string, at time.Time) (bool, error) {
	local := at.In(time.Local)
	first := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, time.Local)
	uncertain, err := q.HasUncertainMonthlySpend(ctx, sqlcgen.HasUncertainMonthlySpendParams{
		ProfileID: profile,
		Target:    scope,
		StartDay:  first.Format(time.DateOnly),
		EndDay:    first.AddDate(0, 1, 0).Format(time.DateOnly),
	})
	return uncertain != 0, err
}
