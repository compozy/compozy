package swarm

import (
	"context"
	"math"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	spendLimitCause   = "spend_limit"
	spendLimitMessage = "Swarm paused because it reached its spend limit. Raise or remove the limit to resume."
	usageHostTimeout  = 10 * time.Second
)

type usageCheck struct {
	totalTokens  int64
	complete     bool
	reported     map[string]contracts.SessionUsage
	cost         float64
	costCurrency string
}

func readSwarmUsage(ctx context.Context, c call, id string) (usageCheck, error) {
	ctx, cancel := context.WithTimeout(ctx, usageHostTimeout)
	defer cancel()
	var summary contracts.SessionsUsageSummaryResult
	err := c.host.Request(ctx, sdk.HostAPIMethodSessionsUsageSummary, contracts.SessionsUsageSummaryParams{
		WorkspaceID: c.workspace, Annotation: contracts.SessionAnnotationFilter{Namespace: Name, Key: id},
	}, &summary)
	if err != nil {
		return usageCheck{}, err
	}
	result := usageCheck{
		complete: summary.Complete,
		reported: make(map[string]contracts.SessionUsage, len(summary.Sessions)),
	}
	costComplete := true
	for _, row := range summary.Sessions {
		if tokens := row.Usage.TotalTokens; tokens != nil {
			result.reported[row.SessionID] = row.Usage
			result.totalTokens += min(max(*tokens, 0), math.MaxInt64-result.totalTokens)
		}
		currency := row.Usage.CostCurrency
		if row.Usage.TotalCost == nil || currency == "" ||
			(result.costCurrency != "" && result.costCurrency != currency) {
			costComplete = false
			continue
		}
		result.cost += *row.Usage.TotalCost
		result.costCurrency = currency
	}
	if !costComplete {
		result.costCurrency = ""
	}
	return result, nil
}

func usageForStatus(summary usageCheck, members []memberSummary) usage {
	result := usage{TotalTokens: summary.totalTokens, Complete: summary.complete}
	for i := range members {
		member := &members[i]
		if _, ok := summary.reported[member.SessionID]; !ok && member.SessionID != "" {
			result.Complete = false
			result.MissingMembers = append(result.MissingMembers, member.Name)
		}
	}
	if result.Complete {
		result.cost, result.costCurrency = summary.cost, summary.costCurrency
	}
	return result
}

// checkSpendLimit runs with the lifecycle gate held so a pause fences wake admission.
func checkSpendLimit(ctx context.Context, c call, id string, knownTokens *int64) error {
	if c.db.readOnly {
		return nil
	}
	var state, cause string
	var limit *int64
	err := c.db.QueryRowContext(ctx, `SELECT state, COALESCE(pause_cause, ''), limit_spend_tokens
		FROM swarms WHERE id = ?`, id).Scan(&state, &cause, &limit)
	if err != nil {
		return err
	}
	if state == statePaused && cause == spendLimitCause {
		return takeBackQueuedWakes(ctx, c, id)
	}
	if state != stateOpen || limit == nil {
		return nil
	}
	if knownTokens == nil {
		summary, err := readSwarmUsage(ctx, c, id)
		if err != nil {
			return err
		}
		knownTokens = &summary.totalTokens
	}
	if *knownTokens >= *limit {
		return pauseSwarm(ctx, c, id, spendLimitCause, nil)
	}
	return nil
}

func allowSpendResume(ctx context.Context, c call, id, state string, limit *int64) error {
	if limit == nil {
		return nil
	}
	summary, err := readSwarmUsage(ctx, c, id)
	if err != nil || summary.totalTokens < *limit {
		return err
	}
	if state == stateOpen {
		if err := pauseSwarm(ctx, c, id, spendLimitCause, nil); err != nil {
			return err
		}
	}
	return failure(codeSwarmState, "Raise or remove the spend limit before resuming.", details{
		"state": statePaused, "total_tokens": summary.totalTokens, fieldSpendTokens: *limit,
	})
}
