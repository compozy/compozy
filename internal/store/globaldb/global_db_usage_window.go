package globaldb

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/compozy/compozy/internal/store"
)

// Read receipt coverage and the historical slice from the same SQLite snapshot.
func (g *ObserveRepo) listTokenReceiptStats(
	ctx context.Context,
	q store.TokenStatsQuery,
) (_ []store.TokenStats, err error) {
	rows, err := g.readDB.QueryContext(ctx, `SELECT created_at >= ?3 AND created_at < ?4, total_tokens,
		(SELECT COALESCE(SUM(turn_count), 0) FROM token_stats WHERE session_id = ?1)
		FROM token_usage_receipts WHERE session_id = ?1 AND profile_id = ?2`,
		q.SessionID, q.ProfileID, store.FormatTimestamp(q.From), store.FormatTimestamp(q.To))
	if err != nil {
		return nil, fmt.Errorf("store: query session usage receipts: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	var known, lifetime, included, tokens int64
	for rows.Next() {
		var inWindow bool
		var count int64
		if err := rows.Scan(&inWindow, &count, &lifetime); err != nil {
			return nil, err
		}
		known++
		if inWindow {
			included++
			tokens += min(count, math.MaxInt64-tokens)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if known == 0 {
		return nil, nil
	}
	stat := store.TokenStats{SessionID: q.SessionID, TotalTokens: &tokens, TurnCount: included,
		ReceiptCoverageComplete: known == lifetime}
	return []store.TokenStats{stat}, nil
}
