package swarm

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
)

func storeUsageSample(
	ctx context.Context,
	db *swarmStore,
	id string,
	summary usageCheck,
	sampleErr error,
	final bool,
) error {
	if sampleErr != nil {
		_, err := db.ExecContext(ctx, `UPDATE swarms SET
			usage_snapshot = json_set(COALESCE(usage_snapshot, '{}'), '$.complete', json('false')),
			usage_sampled_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
			WHERE id = ? AND usage_finalized = 0`, id)
		return err
	}
	snapshot := storedUsage{TotalTokens: summary.totalTokens, Complete: summary.complete,
		Cost: summary.cost, CostCurrency: summary.costCurrency}
	for sessionID := range summary.reported {
		snapshot.Reported = append(snapshot.Reported, sessionID)
	}
	slices.Sort(snapshot.Reported)
	wire, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `UPDATE swarms SET usage_snapshot = ?, usage_finalized = ?,
		usage_sampled_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE id = ? AND usage_finalized = 0`, string(wire), final, id)
	return err
}

func backfillFinishedUsage(ctx context.Context, c call) error {
	ids, err := retentionStrings(ctx, c.db, `SELECT id FROM swarms WHERE state = 'finished' AND usage_finalized = 0
		ORDER BY usage_sampled_at, id LIMIT 8`)
	if err != nil {
		return err
	}
	var result error
	for _, id := range ids {
		usage, sampleErr := readSwarmUsage(ctx, c, id)
		result = errors.Join(result, storeUsageSample(ctx, c.db, id, usage, sampleErr, true))
	}
	return result
}
