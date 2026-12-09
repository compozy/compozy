package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	looppkg "github.com/compozy/compozy/internal/loop"
)

// ListParkedMonitorWaits returns every monitor-backed wait the daemon must re-arm.
// A wait is park-eligible only while its run, control, output status, and epoch all
// still agree, so a stale watcher is never started for a cell that moved on.
func (g *LoopRepo) ListParkedMonitorWaits(
	ctx context.Context,
) (returnWaits []looppkg.ParkedMonitorWait, returnErr error) {
	if err := g.checkReady(ctx, "list parked Loop monitor waits"); err != nil {
		return nil, err
	}
	rows, err := g.readDB.QueryContext(ctx, `SELECT run.workspace_id, run.profile_id, run.id,
		run.loop_name, wait.generation, wait.node_id, wait.item_index, wait.issued_epoch,
		wait.monitor_spec_json, wait.next_escalation_at, wait.created_at
		FROM loop_node_waits AS wait
		JOIN loop_runs AS run ON run.id = wait.loop_run_id
		JOIN loop_generation_outputs AS output ON output.loop_run_id = wait.loop_run_id
		 AND output.generation = wait.generation AND output.node_id = wait.node_id
		 AND output.item_index = wait.item_index
		LEFT JOIN loop_node_controls AS control ON control.loop_run_id = wait.loop_run_id
		 AND control.node_id = wait.node_id
		WHERE wait.kind = 'monitor' AND wait.claim_state = 'waiting'
		 AND output.status = 'waiting' AND output.epoch = wait.issued_epoch
		 AND wait.monitor_spec_json IS NOT NULL
		 AND run.status NOT IN ('paused','done','no-op','blocked','failed','exhausted','stalled','canceled')
		 AND COALESCE(control.paused, 0) = 0 AND COALESCE(control.quarantined, 0) = 0
		 AND COALESCE(control.cancel_state, '') = ''
		ORDER BY run.workspace_id, run.id, wait.generation, wait.node_id, wait.item_index`)
	if err != nil {
		return nil, fmt.Errorf("store: query parked Loop monitor waits: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("store: close parked Loop monitor waits: %w", closeErr))
		}
	}()
	waits := make([]looppkg.ParkedMonitorWait, 0)
	for rows.Next() {
		wait, scanErr := scanParkedMonitorWait(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		waits = append(waits, wait)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate parked Loop monitor waits: %w", err)
	}
	return waits, nil
}

func scanParkedMonitorWait(row rowScanner) (looppkg.ParkedMonitorWait, error) {
	var wait looppkg.ParkedMonitorWait
	var generation, itemIndex int
	var issuedEpoch int64
	var spec sql.NullString
	var nextEscalationAt sql.NullTime
	if err := row.Scan(&wait.WorkspaceID, &wait.ProfileID, &wait.LoopRunID, &wait.LoopName,
		&generation, &wait.NodeID, &itemIndex, &issuedEpoch, &spec, &nextEscalationAt,
		&wait.CreatedAt); err != nil {
		return looppkg.ParkedMonitorWait{}, fmt.Errorf("store: scan parked Loop monitor wait: %w", err)
	}
	if !spec.Valid || !json.Valid([]byte(spec.String)) {
		return looppkg.ParkedMonitorWait{}, fmt.Errorf(
			"%w: parked Loop monitor wait %q has no valid spec", looppkg.ErrValidation, wait.NodeID,
		)
	}
	wait.Generation = generation
	wait.ItemIndex = itemIndex
	wait.IssuedEpoch = issuedEpoch
	wait.Spec = json.RawMessage(spec.String)
	wait.NextEscalationAt = loopTimePointer(nextEscalationAt)
	wait.CreatedAt = wait.CreatedAt.UTC()
	return wait, nil
}
