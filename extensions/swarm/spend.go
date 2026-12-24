package swarm

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	spendLimitCause        = "spend_limit"
	spendLimitMessage      = "Swarm paused because it reached its spend limit. Raise or remove the limit to resume."
	incompleteSpendMessage = "Swarm usage is incomplete. The spend limit applies to the usage reported by providers."
	usageHostTimeout       = 10 * time.Second
)

type usageBaseline struct {
	tokens   int64
	cost     *float64
	currency string
}

func readUsageBaseline(ctx context.Context, c call, sessionID string) (usageBaseline, error) {
	ctx, cancel := context.WithTimeout(ctx, usageHostTimeout)
	defer cancel()
	var usage contracts.SessionUsage
	if err := c.host.Request(ctx, sdk.HostAPIMethodSessionsUsage, target(c, sessionID), &usage); err != nil {
		return usageBaseline{}, fmt.Errorf("read session %s usage baseline: %w", sessionID, err)
	}
	baseline := usageBaseline{cost: usage.TotalCost, currency: usage.CostCurrency}
	if usage.TotalTokens != nil {
		baseline.tokens = max(0, *usage.TotalTokens)
	}
	return baseline, nil
}

func readUsageBaselines(
	ctx context.Context,
	db *swarmStore,
	id string,
) (baselines map[string]usageBaseline, err error) {
	rows, err := db.QueryContext(
		ctx,
		`SELECT session_id, usage_baseline_tokens, usage_baseline_cost, usage_baseline_currency
		FROM members WHERE swarm_id = ? AND session_id IS NOT NULL`,
		id,
	)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	baselines = make(map[string]usageBaseline)
	for rows.Next() {
		var sessionID string
		var baseline usageBaseline
		if err := rows.Scan(&sessionID, &baseline.tokens, &baseline.cost, &baseline.currency); err != nil {
			return nil, err
		}
		baselines[sessionID] = baseline
	}
	return baselines, rows.Err()
}

type usageCheck struct {
	started      time.Time
	totalTokens  int64
	complete     bool
	reported     map[string]contracts.SessionUsage
	cost         float64
	costCurrency string
	costEstimate bool
}

type storedUsage struct {
	TotalTokens  int64                             `json:"total_tokens"`
	Complete     bool                              `json:"complete"`
	Reported     []string                          `json:"reported"`
	Cost         float64                           `json:"cost"`
	CostCurrency string                            `json:"cost_currency"`
	CostEstimate bool                              `json:"cost_estimate,omitempty"`
	MemberUsage  map[string]contracts.SessionUsage `json:"member_usage,omitempty"`
}

func readStoredUsage(ctx context.Context, q rowQuery, id string) (storedUsage, error) {
	var wire *string
	if err := q.QueryRowContext(ctx, `SELECT usage_snapshot FROM swarms WHERE id = ?`, id).Scan(&wire); err != nil {
		return storedUsage{}, fmt.Errorf("read Swarm usage snapshot: %w", err)
	}
	var snapshot storedUsage
	if wire != nil {
		if err := json.Unmarshal([]byte(*wire), &snapshot); err != nil {
			return storedUsage{}, fmt.Errorf("decode Swarm usage snapshot: %w", err)
		}
	}
	return snapshot, nil
}

func loadStoredUsage(ctx context.Context, q rowQuery, r *statusResult, readOnly bool) error {
	var summary usageCheck
	if !readOnly {
		snapshot, err := readStoredUsage(ctx, q, r.SwarmID)
		if err != nil {
			return err
		}
		summary = usageCheck{totalTokens: snapshot.TotalTokens, complete: snapshot.Complete,
			cost: snapshot.Cost, costCurrency: snapshot.CostCurrency, costEstimate: snapshot.CostEstimate,
			reported: make(map[string]contracts.SessionUsage)}
		for _, id := range snapshot.Reported {
			summary.reported[id] = contracts.SessionUsage{}
		}
		r.memberUsage = snapshot.MemberUsage
	}
	r.Usage = usageForStatus(summary, r.Members)
	return nil
}

func readSwarmUsage(ctx context.Context, c call, id string) (usageCheck, error) {
	started := time.Now()
	ctx, cancel := context.WithTimeout(ctx, usageHostTimeout)
	defer cancel()
	turns, err := unreportedTurns(ctx, c.db, id)
	if err != nil {
		return usageCheck{started: started}, err
	}
	var summary contracts.SessionsUsageSummaryResult
	err = c.host.Request(ctx, sdk.HostAPIMethodSessionsUsageSummary, contracts.SessionsUsageSummaryParams{
		WorkspaceID: c.workspace, Annotation: contracts.SessionAnnotationFilter{Namespace: Name, Key: id},
		Turns: turns,
	}, &summary)
	if err != nil {
		return usageCheck{started: started}, err
	}
	if err := storeTurnUsage(ctx, c.db, id, summary.Turns); err != nil {
		return usageCheck{started: started}, err
	}
	baselines, err := readUsageBaselines(ctx, c.db, id)
	if err != nil {
		return usageCheck{started: started}, err
	}
	result := usageCheck{
		started:  started,
		complete: true,
		reported: make(map[string]contracts.SessionUsage, len(baselines)),
	}
	costComplete := true
	for _, row := range summary.Sessions {
		baseline, rostered := baselines[row.SessionID]
		if !rostered || row.Usage.TotalTokens == nil {
			continue
		}
		reported := row.Usage
		tokens := max(max(*reported.TotalTokens, 0)-baseline.tokens, 0)
		reported.TotalTokens = &tokens
		result.totalTokens += min(tokens, math.MaxInt64-result.totalTokens)
		currency := reported.CostCurrency
		if reported.TotalCost == nil || currency == "" ||
			(baseline.cost == nil && baseline.tokens > 0) ||
			(baseline.cost != nil && baseline.currency != currency) ||
			(result.costCurrency != "" && result.costCurrency != currency) {
			costComplete = false
			reported.TotalCost = nil
		} else {
			cost := *reported.TotalCost
			if baseline.cost != nil {
				cost = max(cost-*baseline.cost, 0)
			}
			reported.TotalCost = &cost
			result.cost += cost
			result.costCurrency = currency
		}
		result.reported[row.SessionID] = reported
	}
	result.complete = len(result.reported) == len(baselines)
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
	if result.Complete || summary.costEstimate {
		result.cost, result.costCurrency = summary.cost, summary.costCurrency
		result.costEstimate = summary.costEstimate
	}
	return result
}

// checkSpendLimit runs with the lifecycle gate held so a pause fences wake admission.
func checkSpendLimit(ctx context.Context, c call, id string, known *usageCheck) error {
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
	if known == nil {
		summary, err := readSwarmUsage(ctx, c, id)
		if err != nil {
			return errors.Join(
				err,
				storeUsageSample(ctx, c.db, id, summary, err, false),
				noteIncompleteSpend(ctx, c.db, id),
			)
		}
		known = &summary
	}
	saveErr := storeUsageSample(ctx, c.db, id, *known, nil, false)
	paused, err := evaluateSpendLimit(ctx, c.db, id, *limit, *known)
	if paused {
		err = errors.Join(err, takeBackQueuedWakes(ctx, c, id))
	}
	return errors.Join(saveErr, err)
}

// evaluateSpendLimit changes only durable state. Its caller fences wake admissions
// while recording the pause and withdraws older queued wakes after it is committed.
func evaluateSpendLimit(ctx context.Context, db *swarmStore, id string, limit int64, usage usageCheck) (bool, error) {
	var noticeErr error
	if !usage.complete {
		noticeErr = noteIncompleteSpend(ctx, db, id)
	}
	if usage.totalTokens >= limit {
		err := recordSwarmPause(ctx, db, id, spendLimitCause, nil)
		return err == nil, errors.Join(noticeErr, err)
	}
	return false, noticeErr
}

func noteIncompleteSpend(ctx context.Context, db *swarmStore, id string) error {
	return db.write(ctx, func(tx *sql.Tx) error {
		var exists bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM messages
			WHERE swarm_id = ? AND kind = 'system' AND text = ?)`, id, incompleteSpendMessage).Scan(&exists)
		if err != nil || exists {
			return err
		}
		return appendSystemMessage(ctx, tx, id, incompleteSpendMessage)
	})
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
		if err := pauseSwarm(ctx, c, id, spendLimitCause); err != nil {
			return err
		}
	}
	return failure(codeSwarmState, "Raise or remove the spend limit before resuming.", details{
		"state": statePaused, "total_tokens": summary.totalTokens, fieldSpendTokens: *limit,
	})
}
