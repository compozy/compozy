package swarm

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"math"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	spendLimitCause    = "spend_limit"
	spendCheckInterval = 30 * time.Second
	usageHostTimeout   = 10 * time.Second
)

type usageCheck struct {
	totalTokens int64
	complete    bool
	reported    map[string]struct{}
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
	result := usageCheck{complete: summary.Complete, reported: make(map[string]struct{}, len(summary.Sessions))}
	for _, row := range summary.Sessions {
		tokens := row.Usage.TotalTokens
		if tokens == nil {
			continue
		}
		result.reported[row.SessionID] = struct{}{}
		result.totalTokens += min(max(*tokens, 0), math.MaxInt64-result.totalTokens)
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

func recordSpendPause(ctx context.Context, tx *sql.Tx, id string, update sql.Result) error {
	changed, err := update.RowsAffected()
	if err != nil || changed == 0 {
		return err
	}
	return appendSystemMessage(
		ctx,
		tx,
		id,
		"Swarm paused because it reached its spend limit. Raise or remove the limit to resume.",
	)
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
		"state": statePaused, "total_tokens": summary.totalTokens, "spend_tokens": *limit,
	})
}

func (p *provider) checkWorkspaceSpend(ctx context.Context, workspace string, host sessionHost) error {
	db, err := p.stores.open(ctx, workspace)
	if err != nil || db.readOnly {
		return err
	}
	ids, err := spendCheckIDs(ctx, db)
	if err != nil {
		return err
	}
	c := call{db: db, host: host, workspace: workspace}
	for _, id := range ids {
		unlock, err := db.lockLifecycle(ctx, id)
		if err != nil {
			return err
		}
		err = checkSpendLimit(ctx, c, id, nil)
		unlock()
		if err != nil && ctx.Err() == nil {
			slog.WarnContext(
				ctx,
				"Could not check swarm spend",
				"workspace_id",
				workspace,
				"swarm_id",
				id,
				"error",
				err,
			)
		}
	}
	return nil
}

func spendCheckIDs(ctx context.Context, db *swarmStore) (ids []string, err error) {
	rows, err := db.QueryContext(ctx, `SELECT id FROM swarms WHERE
		(state = 'open' AND limit_spend_tokens IS NOT NULL) OR (state = 'paused' AND pause_cause = ?)`, spendLimitCause)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
