package observe

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
)

// The session ledger is written before the usage projection. Its completed
// turns establish which receipts must exist before a historic sample can freeze.
func (o *Observer) usageWindowCoversCompletedTurns(
	ctx context.Context, q store.TokenStatsQuery, receiptIDs []string,
) (complete bool, err error) {
	if !validObservedSessionID(q.SessionID) || q.WorkspaceID == "" {
		return false, nil
	}
	path := store.SessionDBFile(filepath.Join(o.homePaths.SessionsDir, q.SessionID))
	owner := store.SessionDBOwner{SessionID: q.SessionID, WorkspaceID: q.WorkspaceID}
	ledger, err := sessiondb.OpenSessionDBReadOnly(ctx, owner, path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("open completed-turn ledger for %q: %w", q.SessionID, err)
	}
	defer func() {
		if closeErr := ledger.Close(context.WithoutCancel(ctx)); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close completed-turn ledger for %q: %w", q.SessionID, closeErr))
		}
	}()
	covered := make(map[string]bool, len(receiptIDs))
	for _, id := range receiptIDs {
		covered[id] = true
	}
	query := store.EventQuery{Type: acp.EventTypeDone, Since: q.From, Forward: true, Limit: 128}
	for {
		rows, err := ledger.QueryEventMetadata(ctx, query)
		if err != nil {
			return false, fmt.Errorf("read completed turns for %q: %w", q.SessionID, err)
		}
		for _, row := range rows {
			if row.Timestamp.Before(q.To) && (row.TurnID == "" || !covered[row.TurnID]) {
				return false, nil
			}
			query.AfterSequence = row.Sequence
		}
		if len(rows) < query.Limit {
			return true, nil
		}
	}
}
