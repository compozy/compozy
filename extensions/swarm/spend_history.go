package swarm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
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

func backfillFinishedUsage(ctx context.Context, c call) error {
	ids, err := retentionStrings(ctx, c.db, `SELECT id FROM swarms WHERE state = 'finished' AND usage_finalized = 0
		ORDER BY usage_sampled_at, id LIMIT ?`, c.db.limits().usageBackfillBatch)
	if err != nil {
		return err
	}
	var result error
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		usage, sampleErr := readFinishedUsage(ctx, c, id)
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.db.limits().usageSaveTimeout)
		result = errors.Join(result, storeUsageSample(saveCtx, c.db, id, usage, sampleErr, true))
		cancel()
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
	var summary contracts.SessionsUsageSummaryResult
	err = c.host.Request(ctx, sdk.HostAPIMethodSessionsUsageSummary, contracts.SessionsUsageSummaryParams{
		WorkspaceID: c.workspace,
		Annotation:  contracts.SessionAnnotationFilter{Namespace: Name, Key: id},
		Windows:     windows,
	}, &summary)
	if err != nil {
		return usageCheck{started: started}, err
	}
	if len(summary.Sessions) == 0 {
		return usageCheck{started: started}, errors.New("no historical usage receipts were available")
	}
	result := usageCheck{
		started:  started,
		complete: summary.Complete && len(windows) == rosterSize && len(summary.Sessions) == len(windows),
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
	return result, nil
}

func finishedUsageWindows(
	ctx context.Context, db *swarmStore, id string,
) (windows []contracts.SessionUsageWindow, count int, err error) {
	rows, err := db.QueryContext(ctx, `SELECT m.session_id,
		CASE m.kind WHEN 'lead' THEN s.created_at ELSE f.time END,
		s.finished_at, m.retired_at
		FROM members m JOIN swarms s ON s.id = m.swarm_id
		LEFT JOIN messages f ON f.swarm_id = m.swarm_id AND f.seq = m.brief_seq
		WHERE m.swarm_id = ? AND m.session_id IS NOT NULL ORDER BY m.rowid`, id)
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
