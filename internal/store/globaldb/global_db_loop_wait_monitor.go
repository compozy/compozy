package globaldb

import (
	"context"
	"encoding/json"
	"fmt"

	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// ListParkedMonitorWaits returns every monitor-backed wait the daemon must re-arm.
// A wait is park-eligible only while its run, control, output status, and epoch all
// still agree, so a stale watcher is never started for a cell that moved on.
func (g *LoopRepo) ListParkedMonitorWaits(
	ctx context.Context,
) ([]looppkg.ParkedMonitorWait, error) {
	if err := g.checkReady(ctx, "list parked Loop monitor waits"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListParkedMonitorWaits(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: query parked Loop monitor waits: %w", err)
	}
	waits := make([]looppkg.ParkedMonitorWait, 0, len(rows))
	for _, row := range rows {
		wait, mapErr := parkedMonitorWaitFromGenerated(row)
		if mapErr != nil {
			return nil, mapErr
		}
		waits = append(waits, wait)
	}
	return waits, nil
}

func parkedMonitorWaitFromGenerated(row sqlcgen.ListParkedMonitorWaitsRow) (looppkg.ParkedMonitorWait, error) {
	if !row.MonitorSpecJson.Valid || !json.Valid([]byte(row.MonitorSpecJson.String)) {
		return looppkg.ParkedMonitorWait{}, fmt.Errorf(
			"%w: parked Loop monitor wait %q has no valid spec", looppkg.ErrValidation, row.NodeID,
		)
	}
	return looppkg.ParkedMonitorWait{
		WorkspaceID:      row.WorkspaceID,
		ProfileID:        row.ProfileID,
		LoopRunID:        row.ID,
		LoopName:         row.LoopName,
		Generation:       int(row.Generation),
		NodeID:           row.NodeID,
		ItemIndex:        int(row.ItemIndex),
		IssuedEpoch:      row.IssuedEpoch,
		Spec:             json.RawMessage(row.MonitorSpecJson.String),
		NextEscalationAt: loopTimePointer(row.NextEscalationAt),
		CreatedAt:        row.CreatedAt.UTC(),
	}, nil
}
