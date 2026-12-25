package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	looppkg "github.com/compozy/compozy/internal/loop"
	storepkg "github.com/compozy/compozy/internal/store"
)

const blockedWaitAttentionReason = "the daemon cannot evaluate the schedule of this wait"

// loopDueRow identifies one row of a Loop due scan in diagnostics and node controls.
type loopDueRow struct {
	runID      looppkg.RunID
	generation int
	nodeID     looppkg.NodeID
	itemIndex  int
}

func (r loopDueRow) wrap(scan string, err error) error {
	return fmt.Errorf(
		"store: %s for Loop run %q node %q generation %d item %d: %w",
		scan, r.runID, r.nodeID, r.generation, r.itemIndex, err,
	)
}

// stopsLoopDuePage reports whether a row failure comes from the caller or from a busy database.
// Such a failure repeats for each later row, so the page stops and the next scan starts again at
// this row. Any other failure belongs to one run and must not hold the due work of other runs.
func stopsLoopDuePage(ctx context.Context, err error) bool {
	if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	if _, contended := errors.AsType[*storepkg.WriteContentionError](err); contended {
		return true
	}
	return storepkg.IsSQLiteBusy(err)
}

// reportBlockedLoopWait makes one wait visible whose schedule cannot be evaluated. The wait stays
// parked with its due time, so it still fires when a later version can read its definition. The
// failure returns to the caller until the attention flag shows it.
func (g *LoopRepo) reportBlockedLoopWait(
	ctx context.Context,
	row loopDueRow,
	cause error,
	now time.Time,
) error {
	if storepkg.IsStorageUnavailable(cause) {
		return cause
	}
	visible := false
	err := g.withImmediateTransaction(ctx, "flag blocked Loop wait", func(exec globalSQLExecutor) error {
		visible = false
		var workspaceID looppkg.WorkspaceID
		var flag, reason string
		err := exec.QueryRowContext(ctx, `SELECT run.workspace_id, COALESCE(control.attention_flag, ''),
			COALESCE(control.attention_reason, '') FROM loop_runs AS run
			LEFT JOIN loop_node_controls AS control ON control.loop_run_id = run.id AND control.node_id = ?
			WHERE run.id = ?`, row.nodeID, row.runID).Scan(&workspaceID, &flag, &reason)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("store: load blocked Loop wait attention: %w", err)
		}
		if flag == looppkg.AttentionWaitIntervention && reason == blockedWaitAttentionReason {
			visible = true
			return nil
		}
		if flag != "" {
			return nil
		}
		if _, err := exec.ExecContext(ctx, `INSERT INTO loop_node_controls (
			loop_run_id, node_id, attention_flag, attention_reason, revision, updated_at
		) VALUES (?, ?, ?, ?, 1, ?)
		ON CONFLICT(loop_run_id, node_id) DO UPDATE SET attention_flag = excluded.attention_flag,
			attention_reason = excluded.attention_reason, revision = revision + 1,
			updated_at = excluded.updated_at`, row.runID, row.nodeID,
			looppkg.AttentionWaitIntervention, blockedWaitAttentionReason, now.UTC()); err != nil {
			return fmt.Errorf("store: flag blocked Loop wait: %w", err)
		}
		return appendLoopRunEventWithExecutor(ctx, exec, row.runID, workspaceID,
			loopRunEventNodeAttentionFlagged, map[string]any{
				loopRunEventPayloadKeyGeneration:    row.generation,
				loopRunEventPayloadKeyNodeID:        row.nodeID,
				loopRunEventPayloadKeyItemIndex:     row.itemIndex,
				loopRunEventPayloadKeyAttentionFlag: looppkg.AttentionWaitIntervention,
				loopRunEventPayloadKeyReason:        blockedWaitAttentionReason,
			}, now)
	})
	if err != nil {
		return errors.Join(cause, err)
	}
	if visible {
		return nil
	}
	return cause
}

// clearBlockedLoopWait removes the attention of a blocked wait after its schedule works again.
func clearBlockedLoopWait(
	ctx context.Context,
	exec globalSQLExecutor,
	runID looppkg.RunID,
	nodeID looppkg.NodeID,
	now time.Time,
) error {
	if _, err := exec.ExecContext(ctx, `UPDATE loop_node_controls SET attention_flag = '',
		attention_reason = '', revision = revision + 1, updated_at = ?
		WHERE loop_run_id = ? AND node_id = ? AND attention_flag = ? AND attention_reason = ?`,
		now.UTC(), runID, nodeID, looppkg.AttentionWaitIntervention, blockedWaitAttentionReason); err != nil {
		return fmt.Errorf("store: clear blocked Loop wait attention: %w", err)
	}
	return nil
}
