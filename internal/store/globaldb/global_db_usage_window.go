package globaldb

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// ListSessionUsageReceipts reads only receipts for the requested turns in the owning profile.
func (g *ObserveRepo) ListSessionUsageReceipts(
	ctx context.Context, sessionID, profileID string, turnIDs []string,
) ([]store.TokenUsageReceipt, error) {
	if len(turnIDs) == 0 {
		return nil, nil
	}
	ids, err := json.Marshal(turnIDs)
	if err != nil {
		return nil, fmt.Errorf("store: encode usage receipt turn IDs: %w", err)
	}
	rows, err := g.readQueries.ListSessionUsageReceiptsByTurn(ctx, sqlcgen.ListSessionUsageReceiptsByTurnParams{
		SessionID: sessionID, ProfileID: profileID, TurnIds: string(ids),
	})
	if err != nil {
		return nil, fmt.Errorf("store: read usage receipts for session %q: %w", sessionID, err)
	}
	receipts := make([]store.TokenUsageReceipt, 0, len(rows))
	for _, row := range rows {
		receipts = append(receipts, store.TokenUsageReceipt{
			TurnID: row.TurnID, TotalTokens: row.TotalTokens,
			HasTokenTelemetry: row.HasTokenTelemetry || row.TotalTokens > 0,
		})
	}
	return receipts, nil
}

// ConfirmZeroTokenUsageReceipts records token presence proven by a retained Done event.
// It updates existing zero receipts without altering counters or issuing additional credit.
func (g *ObserveRepo) ConfirmZeroTokenUsageReceipts(
	ctx context.Context, sessionID, profileID string, turnIDs []string,
) error {
	if len(turnIDs) == 0 {
		return nil
	}
	ids, err := json.Marshal(turnIDs)
	if err != nil {
		return fmt.Errorf("store: encode confirmed zero usage turn IDs: %w", err)
	}
	return g.writeBackground(
		ctx,
		"confirm zero token usage receipts",
		func(ctx context.Context, tx *store.WriteTx) error {
			if err := sqlcgen.New(tx).ConfirmZeroTokenUsageReceipts(ctx, sqlcgen.ConfirmZeroTokenUsageReceiptsParams{
				SessionID: sessionID, ProfileID: profileID, TurnIds: string(ids),
			}); err != nil {
				return fmt.Errorf("store: confirm zero token receipts for session %q: %w", sessionID, err)
			}
			return nil
		},
	)
}
