package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/instancemove"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const (
	instanceStatePaused = "paused"
	movePauseMoving     = "moving"
	movePauseArriving   = "arriving"
)

type moveCopyState struct {
	Agent            sqlcgen.AgentInstance
	At               time.Time
	Jobs, Triggers   []string
	Enabled          map[string]bool
	Static, Webhooks []string
	Origin           string
}

type moveUndo struct {
	Exported []model.MoveResource
	Previous *sqlcgen.AgentInstance
	Held     []string
	Notices  []string
}

func readMoveSnapshot(
	ctx context.Context,
	tx globalSQLExecutor,
	x *instancemove.Transfer,
	role string,
) (instancemove.Snapshot, error) {
	row, err := sqlcgen.New(tx).ReadInstanceMoveSnapshot(ctx, sqlcgen.ReadInstanceMoveSnapshotParams{
		MoveID: x.MoveID, InstanceID: x.InstanceID, Role: role,
	})
	return instancemove.Snapshot{
		PreviousStateJSON: row.PreviousStateJson, HeldAutomationJSON: row.HeldAutomationJson,
	}, err
}

func saveMoveSnapshot(
	ctx context.Context,
	tx globalSQLExecutor,
	x *instancemove.Transfer,
	snap instancemove.Snapshot,
) error {
	n, err := sqlcgen.New(tx).SaveInstanceMoveSnapshot(ctx, sqlcgen.SaveInstanceMoveSnapshotParams{
		PreviousStateJson: snap.PreviousStateJSON, HeldAutomationJson: snap.HeldAutomationJSON,
		MoveID: x.MoveID, InstanceID: x.InstanceID,
	})
	if err == nil && n != 1 {
		return errMoveScope
	}
	return err
}

func requireMoveRow(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return errMoveScope
	}
	return err
}

func moveSnapshot(previous, held any) (instancemove.Snapshot, error) {
	a, err := json.Marshal(previous, json.Deterministic(true))
	if err != nil {
		return instancemove.Snapshot{}, err
	}
	b, err := json.Marshal(held, json.Deterministic(true))
	return instancemove.Snapshot{PreviousStateJSON: string(a), HeldAutomationJSON: string(b)}, err
}

func validMoveSource(row *sqlcgen.AgentInstance, x *instancemove.Transfer) bool {
	return moveIdentity(row, x, x.Source) && !row.ArchivedAt.Valid && row.OwnerGeneration == x.Generation &&
		row.PauseReason != movePauseMoving && row.PauseReason != movePauseArriving
}

func (r *InstanceRepo) FreezeMove(
	ctx context.Context,
	x *instancemove.Transfer,
	origin string,
) (instancemove.Snapshot, error) {
	var snap instancemove.Snapshot
	err := store.ExecuteWriteOperation(ctx, r.db, "freeze agent", func(ctx context.Context, tx *store.WriteTx) error {
		var err error
		snap, err = readMoveSnapshot(ctx, tx, x, instancemove.Source)
		if err != nil || snap.PreviousStateJSON != "{}" {
			return err
		}
		row, err := sqlcgen.New(tx).GetAgentInstance(ctx, x.InstanceID)
		if err != nil {
			return err
		}
		if !validMoveSource(&row, x) || row.State == "starting" {
			return errMoveScope
		}
		var res MoveResources
		if err := listMoveResources(ctx, tx, x, &res); err != nil {
			return err
		}
		state := moveCopyState{
			Agent:    row,
			At:       r.now(),
			Origin:   origin,
			Jobs:     res.Jobs,
			Enabled:  res.Enabled,
			Triggers: res.Triggers,
			Static:   res.Static,
			Webhooks: res.Webhooks,
		}
		scope, err := scopeForMove(x, x.Source, &state)
		if err != nil {
			return err
		}
		blockers, err := moveBlockers(ctx, tx, scope)
		if err != nil {
			return err
		}
		if len(blockers) > 0 {
			return errors.New("the agent has open work")
		}
		var undo moveUndo
		undo.Exported, err = scope.exportedResources(ctx, tx)
		if err != nil {
			return err
		}
		undo.Held, err = moveIDs(tx.QueryContext(ctx, moveSessions+`SELECT id FROM session_input_queue
 WHERE session_id IN (SELECT id FROM owned) AND status='queued' AND dispatchable=1`, x.InstanceID))
		if err != nil {
			return err
		}
		undo.Notices, err = moveIDs(tx.QueryContext(ctx, `SELECT notice_id FROM notice_pushes
 WHERE instance_id=? AND state='waiting'`, x.InstanceID))
		if err != nil {
			return err
		}
		snap, err = moveSnapshot(&state, &undo)
		if err != nil {
			return err
		}
		if err := saveMoveSnapshot(ctx, tx, x, snap); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE session_input_queue SET dispatchable=0
 WHERE id IN (SELECT value FROM json_each(?,'$.Held'))`, snap.HeldAutomationJSON); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE notice_pushes SET state='canceled',reason='instance_moving'
 WHERE instance_id=? AND state='waiting'`, x.InstanceID); err != nil {
			return err
		}
		return requireMoveRow(tx.ExecContext(ctx, `UPDATE agent_instances SET state='paused',pause_reason='moving'
 WHERE id=? AND owner_generation=? AND archived_at IS NULL`, row.ID, x.Generation))
	})
	return snap, err
}

func (r *InstanceRepo) ReleaseMove(ctx context.Context, x *instancemove.Transfer) error {
	return store.ExecuteWriteOperation(
		ctx,
		r.db,
		"release agent move",
		func(ctx context.Context, tx *store.WriteTx) error {
			snap, err := readMoveSnapshot(ctx, tx, x, instancemove.Source)
			if err != nil || snap.PreviousStateJSON == "{}" {
				return err
			}
			var prev moveCopyState
			if err := json.Unmarshal([]byte(snap.PreviousStateJSON), &prev); err != nil {
				return err
			}
			result, err := tx.ExecContext(
				ctx,
				`UPDATE agent_instances SET state=?,pause_reason=?
 WHERE id=? AND owner_generation=? AND pause_reason='moving' AND archived_at IS NULL
 AND NOT EXISTS (SELECT 1 FROM agent_instance_moves WHERE instance_id=? AND move_id<>?
 AND phase NOT IN ('completed','failed','canceled','superseded'))`,
				prev.Agent.State,
				prev.Agent.PauseReason,
				x.InstanceID,
				prev.Agent.OwnerGeneration,
				x.InstanceID,
				x.MoveID,
			)
			if err != nil {
				return err
			}
			if n, err := result.RowsAffected(); err != nil || n == 0 {
				return err
			}
			return releaseMoveHolds(ctx, tx, snap)
		},
	)
}

func releaseMoveHolds(ctx context.Context, tx globalSQLExecutor, snap instancemove.Snapshot) error {
	if _, err := tx.ExecContext(ctx, `UPDATE session_input_queue SET dispatchable=1
 WHERE status='queued' AND id IN (SELECT value FROM json_each(?,'$.Held'))`, snap.HeldAutomationJSON); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE notice_pushes SET state='waiting',reason=''
 WHERE state='canceled' AND reason='instance_moving' AND notice_id IN (SELECT value FROM json_each(?,'$.Notices'))`,
		snap.HeldAutomationJSON)
	return err
}

func moveIDs(rows *sql.Rows, err error) ([]string, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// A scheduler reload can replace every job row while this generation remains frozen.
func moveAutomationHeld(ctx context.Context, db globalSQLExecutor, id string) (bool, error) {
	var held bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS(
 SELECT 1 FROM agent_instances i JOIN agent_instance_moves m ON i.id=m.instance_id
 WHERE (i.pause_reason IN ('moving','arriving') OR i.moved_to_computer_id<>'')
 AND (m.generation=i.owner_generation OR m.phase NOT IN ('completed','failed','canceled','superseded'))
 AND m.phase NOT IN ('failed','canceled')
 AND (?1 IN (SELECT value FROM json_each(m.previous_state_json,'$.Jobs'))
 OR ?1 IN (SELECT value FROM json_each(m.previous_state_json,'$.Triggers'))
 OR ?1 IN (SELECT value FROM json_each(m.previous_state_json,'$.Static'))
 OR ?1 IN (SELECT value FROM json_each(m.previous_state_json,'$.Webhooks'))))`, id).Scan(&held)
	return held, err
}

func (g *AutomationRepo) CheckMoveDispatch(ctx context.Context, id string) error {
	held, err := moveAutomationHeld(ctx, g.readDB, id)
	if err != nil {
		return err
	}
	if held {
		return agentinstance.ErrInstanceMoving
	}
	return nil
}

func (r *InstanceRepo) ArchiveMove(ctx context.Context, x *instancemove.Transfer) error {
	return store.ExecuteWriteOperation(
		ctx,
		r.db,
		"archive agent after move",
		func(ctx context.Context, tx *store.WriteTx) error {
			row, err := sqlcgen.New(tx).GetAgentInstance(ctx, x.InstanceID)
			if err != nil {
				return err
			}
			if row.OwnerGeneration > x.Generation {
				return errMoveScope
			}
			if row.OwnerGeneration == x.Generation && row.MovedToComputerID == x.Target.ComputerID &&
				row.ArchivedAt.Valid {
				return nil
			}
			if !moveIdentity(&row, x, x.Source) {
				return errMoveScope
			}
			if _, err := tx.ExecContext(ctx, `UPDATE session_monitors SET status='canceled',reason='instance_moved'
 WHERE session_id=? AND status IN ('active','delivering')`, row.MainSessionID); err != nil {
				return err
			}
			if _, err := tx.ExecContext(
				ctx,
				`UPDATE session_input_queue SET status='failed',failure_summary='instance_moving',
 failed_at=? WHERE session_id=? AND status='queued' AND origin_class='agent'`,
				store.FormatTimestamp(r.now()),
				row.MainSessionID,
			); err != nil {
				return err
			}
			return requireMoveRow(tx.ExecContext(
				ctx,
				`UPDATE agent_instances SET state='paused',pause_reason='moving',
 archived_at=?,moved_to_computer_id=?,moved_to_computer_name=?,owner_generation=? WHERE id=? AND owner_generation<=?`,
				store.FormatTimestamp(
					r.now(),
				),
				x.Target.ComputerID,
				x.Target.ComputerName,
				x.Generation,
				row.ID,
				x.Generation,
			))
		},
	)
}

// FrozenMoveResources uses the switches recorded by the same write that stopped dispatch.
func FrozenMoveResources(snap instancemove.Snapshot) (MoveResources, error) {
	var state moveCopyState
	if err := json.Unmarshal([]byte(snap.PreviousStateJSON), &state); err != nil {
		return MoveResources{}, err
	}
	return MoveResources{
		Jobs:     state.Jobs,
		Triggers: state.Triggers,
		Enabled:  state.Enabled,
		Main:     state.Agent.MainSessionID.String,
	}, nil
}

// Keep local versions in the source journal only. A peer cannot nominate resources for deletion.
func (s moveScope) exportedResources(ctx context.Context, tx globalSQLExecutor) ([]model.MoveResource, error) {
	rows, err := tx.QueryContext(ctx, `SELECT kind,id,created_at,version FROM resource_records
 WHERE (kind='automation.job' AND id IN (SELECT value FROM json_each(?)))
 OR (kind='automation.trigger' AND id IN (SELECT value FROM json_each(?))) ORDER BY kind,id`, s.args[6], s.args[7])
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.MoveResource
	for rows.Next() {
		var item model.MoveResource
		if err := rows.Scan(&item.Kind, &item.ID, &item.CreatedAt, &item.Version); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// PreviousMoveResources reads the departure that archived this copy. Preparation preserves the old generation.
func (r *InstanceRepo) PreviousMoveResources(
	ctx context.Context, x *instancemove.Transfer,
) ([]model.MoveResource, error) {
	var raw string
	err := r.readDB.QueryRowContext(ctx, `SELECT m.held_automation_json FROM agent_instance_moves m
 JOIN agent_instances i ON i.id=m.instance_id AND i.owner_generation=m.generation
 WHERE m.role='source' AND m.phase NOT IN ('failed','canceled') AND i.id=? AND i.profile_id=?
 AND i.workspace_id=? AND i.agent_name=? AND (i.archived_at IS NOT NULL OR i.pause_reason='arriving')
 ORDER BY m.updated_at DESC,m.move_id DESC LIMIT 1`,
		x.InstanceID, x.Target.ProfileID, x.Target.WorkspaceID, x.AgentName).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var undo moveUndo
	if err := json.Unmarshal([]byte(raw), &undo); err != nil {
		return nil, err
	}
	return undo.Exported, nil
}
