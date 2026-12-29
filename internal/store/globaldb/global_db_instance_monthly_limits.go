package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// SetMonthlyBudget replaces both limits. Zero and unspecified amounts have the same storage representation.
func (r *InstanceRepo) SetMonthlyBudget(
	ctx context.Context,
	profileID, instanceID string,
	limits agentinstance.MonthlyBudgetLimits,
) error {
	if err := r.checkReady(ctx, "set monthly limits"); err != nil {
		return err
	}
	if err := limits.Validate(); err != nil {
		return err
	}
	return store.ExecuteWriteOperation(
		ctx,
		r.db,
		"set monthly limits",
		func(ctx context.Context, tx *store.WriteTx) error {
			q := sqlcgen.New(tx)
			at := r.now()
			previous, err := q.GetAgentInstance(ctx, instanceID)
			if errors.Is(err, sql.ErrNoRows) {
				return agentinstance.ErrNotFound
			}
			if err != nil {
				return fmt.Errorf("store: read monthly limits: %w", err)
			}
			row, err := q.SetInstanceMonthlyBudget(ctx, sqlcgen.SetInstanceMonthlyBudgetParams{
				ProfileID:          profileID,
				InstanceID:         instanceID,
				Now:                store.FormatTimestamp(at),
				MonthlyLimitTokens: sql.NullInt64{Int64: limits.Tokens, Valid: limits.Tokens > 0},
				MonthlyLimitUsd: sql.NullString{
					String: strconv.FormatFloat(limits.USD, 'f', -1, 64),
					Valid:  limits.USD > 0,
				},
			})
			if errors.Is(err, sql.ErrNoRows) {
				return agentinstance.ErrNotFound
			}
			if err != nil {
				return fmt.Errorf("store: set monthly limits: %w", err)
			}
			if previous.MonthlyLimitUsd != row.MonthlyLimitUsd ||
				previous.MonthlyLimitTokens != row.MonthlyLimitTokens {
				if limits.Enabled() {
					if err := checkMonthlyHistory(ctx, q, instanceID, at); err != nil {
						return err
					}
				}
				if err := clearMonthlyResume(ctx, q, profileID, instanceID, at); err != nil {
					return err
				}
			}
			_, err = assessMonthlyBudgets(ctx, q, row, at)
			return err
		},
	)
}
