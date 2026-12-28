package swarm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/sdk/go/contracts"
)

const usageSampleTimeLayout = "2006-01-02T15:04:05.000000000Z"

func storedUsageIsNewer(ctx context.Context, db *swarmStore, id string, sample usageCheck) (bool, error) {
	var newer bool
	err := db.QueryRowContext(ctx, `SELECT COALESCE(usage_sample_started_at > ?, 0)
		FROM swarms WHERE id = ?`, sample.started.UTC().Format(usageSampleTimeLayout), id).Scan(&newer)
	return newer, err
}

func storeUsageSample(
	ctx context.Context,
	db *swarmStore,
	id string,
	summary usageCheck,
	sampleErr error,
	final bool,
) error {
	if summary.started.IsZero() {
		summary.started = time.Now()
	}
	started := summary.started.UTC().Format(usageSampleTimeLayout)
	if sampleErr != nil {
		_, err := db.ExecContext(ctx, `UPDATE swarms SET
			usage_snapshot = json_set(COALESCE(usage_snapshot, '{}'), '$.complete', json('false')),
			usage_sampled_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), usage_sample_started_at = ?
			WHERE id = ? AND usage_finalized = 0 AND (usage_sample_started_at IS NULL OR usage_sample_started_at <= ?)`,
			started, id, started)
		if err != nil {
			return fmt.Errorf("mark Swarm usage sample incomplete: %w", err)
		}
		return nil
	}
	snapshot := storedUsage{TotalTokens: summary.totalTokens, Complete: summary.complete,
		Cost: summary.cost, CostCurrency: summary.costCurrency, CostEstimate: summary.costEstimate,
		MemberUsage: summary.reported}
	for sessionID := range summary.reported {
		snapshot.Reported = append(snapshot.Reported, sessionID)
	}
	slices.Sort(snapshot.Reported)
	wire, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	// Historical token receipts do not establish cost for the same window.
	// Keep a separately labeled estimate from the live finish sample.
	_, err = db.ExecContext(ctx, `UPDATE swarms SET usage_snapshot = CASE
		WHEN ?2 AND COALESCE(json_extract(usage_snapshot, '$.cost_currency'), '') <> ''
		THEN json_set(?1, '$.cost', json_extract(usage_snapshot, '$.cost'),
			'$.cost_currency', json_extract(usage_snapshot, '$.cost_currency'), '$.cost_estimate', json('true'))
		ELSE ?1 END,
		usage_finalized = ?3, usage_sampled_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), usage_sample_started_at = ?4
		WHERE id = ?5 AND usage_finalized = 0 AND (usage_sample_started_at IS NULL OR usage_sample_started_at <= ?4)`,
		string(wire), final && summary.costCurrency == "", final && summary.complete, started, id)
	if err != nil {
		return fmt.Errorf("persist Swarm usage sample: %w", err)
	}
	return nil
}

// usageRetryCap bounds how long a late historical receipt can stay uncounted.
const usageRetryCap = time.Hour

type usageRetry struct {
	due  time.Time
	wait time.Duration
}

// usageRetries spaces out the samples of finished swarms whose receipts are still incomplete.
// A receipt that never arrives must not cost a history read on every reconciliation.
type usageRetries struct {
	mu      sync.Mutex
	bySwarm map[string]usageRetry
}

func (r *usageRetries) isDue(id string, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return !now.Before(r.bySwarm[id].due)
}

func (r *usageRetries) postpone(id string, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.bySwarm == nil {
		r.bySwarm = make(map[string]usageRetry)
	}
	wait := min(usageRetryCap, max(reconcileInterval, 2*r.bySwarm[id].wait))
	r.bySwarm[id] = usageRetry{due: now.Add(wait), wait: wait}
}

// retain drops the swarms that are final or removed.
func (r *usageRetries) retain(ids []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	maps.DeleteFunc(r.bySwarm, func(id string, _ usageRetry) bool { return !slices.Contains(ids, id) })
}

func dueFinishedUsage(ctx context.Context, db *swarmStore, now time.Time) ([]string, error) {
	ids, err := retentionStrings(ctx, db, `SELECT id FROM swarms WHERE state = 'finished' AND usage_finalized = 0
		ORDER BY usage_sampled_at, id`)
	if err != nil {
		return nil, err
	}
	db.usageRetries.retain(ids)
	return slices.DeleteFunc(ids, func(id string) bool { return !db.usageRetries.isDue(id, now) }), nil
}

func backfillFinishedUsage(ctx context.Context, c call, now time.Time) error {
	ids, err := dueFinishedUsage(ctx, c.db, now)
	if err != nil {
		return err
	}
	var result error
	for _, id := range ids[:min(len(ids), c.db.limits().usageBackfillBatch)] {
		if ctx.Err() != nil {
			break
		}
		usage, sampleErr := readFinishedUsage(ctx, c, id)
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.db.limits().usageSaveTimeout)
		result = errors.Join(result, storeUsageSample(saveCtx, c.db, id, usage, sampleErr, true))
		cancel()
		c.db.usageRetries.postpone(id, now)
	}
	return result
}

func readFinishedUsage(ctx context.Context, c call, id string) (usageCheck, error) {
	started := time.Now()
	windows, rosterSize, err := finishedUsageWindows(ctx, c.db, id)
	if err != nil {
		return usageCheck{started: started}, err
	}
	if len(windows) == 0 {
		return usageCheck{started: started}, errors.New("finished swarm is missing membership timestamps")
	}
	// Check before listing turns. A concurrent repair can add turns to an otherwise complete sample.
	var pending bool
	if err := c.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM member_restarts
		WHERE swarm_id = ? AND step >= 4 AND events_read = 0)`, id).Scan(&pending); err != nil {
		return usageCheck{started: started}, err
	}
	turns, err := unreportedTurns(ctx, c.db, id)
	if err != nil {
		return usageCheck{started: started}, err
	}
	summary, err := requestUsage(ctx, c, id, windows, turns)
	if err != nil {
		return usageCheck{started: started}, err
	}
	if len(summary.Sessions) == 0 {
		return usageCheck{started: started}, errors.New("no historical usage receipts were available")
	}
	result := usageCheck{
		started:  started,
		complete: !pending && summary.Complete && len(windows) == rosterSize && len(summary.Sessions) == len(windows),
		reported: make(map[string]contracts.SessionUsage, len(windows)),
	}
	for _, row := range summary.Sessions {
		if row.Usage.TotalTokens == nil {
			result.complete = false
			continue
		}
		result.reported[row.SessionID] = row.Usage
		result.totalTokens += min(max(*row.Usage.TotalTokens, 0), math.MaxInt64-result.totalTokens)
	}
	// A complete total ends the checks of this swarm, so an error in an older page must keep it open.
	cycle := turnCycle{swarm: id, final: result.complete}
	if err := requestOlderTurns(ctx, c, cycle, windows, turns); err != nil {
		slog.WarnContext(ctx, "Could not read the tokens of all Swarm turns", "swarm_id", id, "error", err)
		result.complete = false
	}
	return result, nil
}

func finishedUsageWindows(
	ctx context.Context, db *swarmStore, id string,
) (windows []contracts.SessionUsageWindow, count int, err error) {
	rows, err := db.QueryContext(ctx, `SELECT m.session_id, m.joined_at, s.finished_at, m.left_at
		FROM member_sessions m JOIN swarms s ON s.id = m.swarm_id
		JOIN members roster ON roster.swarm_id = m.swarm_id AND roster.name = m.name
		WHERE m.swarm_id = ? ORDER BY roster.rowid, m.joined_at, m.session_id`, id)
	if err != nil {
		return nil, 0, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var sessionID string
		var joined, finished, retired *string
		if err := rows.Scan(&sessionID, &joined, &finished, &retired); err != nil {
			return nil, 0, err
		}
		count++
		if joined == nil || finished == nil {
			continue
		}
		from, fromErr := time.Parse(time.RFC3339Nano, *joined)
		to, toErr := time.Parse(time.RFC3339Nano, *finished)
		if retired != nil {
			at, err := time.Parse(time.RFC3339Nano, *retired)
			if err != nil {
				return nil, 0, fmt.Errorf("decode retirement time for swarm member session %s: %w", sessionID, err)
			}
			if at.Before(to) {
				to = at
			}
		}
		if err := errors.Join(fromErr, toErr); err != nil {
			return nil, 0, fmt.Errorf("decode finished swarm usage window: %w", err)
		}
		if from.Before(to) {
			windows = append(windows, contracts.SessionUsageWindow{
				SessionID: sessionID, From: from.Format(time.RFC3339Nano), To: to.Format(time.RFC3339Nano),
			})
		}
	}
	return windows, count, rows.Err()
}
