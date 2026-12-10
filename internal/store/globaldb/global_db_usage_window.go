package globaldb

import (
	"context"
	"fmt"
	"math"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// Read receipt coverage and the historical slice from the same SQLite snapshot.
func (g *ObserveRepo) listTokenReceiptStats(
	ctx context.Context,
	q store.TokenStatsQuery,
) ([]store.TokenStats, error) {
	receipts, err := g.readQueries.ListSessionUsageWindowReceipts(ctx, sqlcgen.ListSessionUsageWindowReceiptsParams{
		SessionID: q.SessionID, ProfileID: q.ProfileID,
		WindowStart: store.FormatTimestamp(q.From), WindowEnd: store.FormatTimestamp(q.To),
	})
	if err != nil {
		return nil, fmt.Errorf("store: query session usage receipts: %w", err)
	}
	if len(receipts) == 0 {
		return nil, nil
	}
	stat := store.TokenStats{SessionID: q.SessionID,
		ReceiptCoverageComplete: int64(len(receipts)) == receipts[0].LifetimeTurns}
	var tokens int64
	for _, receipt := range receipts {
		if !receipt.InWindow {
			continue
		}
		stat.TurnCount++
		// Historic positive totals prove presence. Historic zero values are ambiguous.
		if !receipt.HasTokenTelemetry && receipt.TotalTokens == 0 {
			stat.ReceiptCoverageComplete = false
			continue
		}
		stat.ReceiptTurnIDs = append(stat.ReceiptTurnIDs, receipt.TurnID)
		tokens += min(receipt.TotalTokens, math.MaxInt64-tokens)
	}
	if len(stat.ReceiptTurnIDs) > 0 || stat.ReceiptCoverageComplete {
		stat.TotalTokens = &tokens
	}
	return []store.TokenStats{stat}, nil
}
