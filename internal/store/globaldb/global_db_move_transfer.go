package globaldb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"slices"

	"github.com/compozy/compozy/internal/instancemove"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

type movePayload struct {
	MoveID string
	State  moveCopyState
	Usage  moveUsage
	Rows   moveData
	Queue  moveQueue
	Assets jsontext.Value
}

type moveArrival struct {
	Data movePayload
	Undo moveUndo
}

func digestMove(raw []byte) string {
	sum := sha256.Sum256(raw)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (r *InstanceRepo) ExportMove(ctx context.Context, x *instancemove.Transfer, snap instancemove.Snapshot,
	assets jsontext.Value, receipt MoveReceipt) (instancemove.Payload, error) {
	data := movePayload{MoveID: x.MoveID, Assets: assets}
	var empty instancemove.Payload
	if err := json.Unmarshal([]byte(snap.PreviousStateJSON), &data.State); err != nil {
		return empty, err
	}
	if !moveIdentity(&data.State.Agent, x, x.Source) {
		return empty, errMoveScope
	}
	scope, err := scopeForMove(x, x.Source, &data.State)
	if err != nil {
		return empty, err
	}
	if err := r.settleMoveChecks(ctx, scope); err != nil {
		return empty, err
	}
	data.Queue, err = r.readMoveQueue(ctx, &data.State, receipt)
	if err != nil {
		return empty, err
	}
	if err := data.Queue.readRuns(ctx, r.readDB, &data.State, receipt); err != nil {
		return empty, err
	}
	err = store.ExecuteWriteOperation(
		ctx,
		r.db,
		"export frozen agent",
		func(ctx context.Context, tx *store.WriteTx) error {
			q := sqlcgen.New(tx)
			row, err := q.GetAgentInstance(ctx, x.InstanceID)
			if err != nil {
				return err
			}
			if row.PauseReason != movePauseMoving || row.OwnerGeneration != data.State.Agent.OwnerGeneration ||
				row.ArchivedAt.Valid || !moveIdentity(&row, x, x.Source) {
				return errMoveScope
			}
			if blockers, err := moveBlockers(ctx, tx, scope); err != nil {
				return err
			} else if len(blockers) > 0 {
				return errMoveScope
			}
			data.Usage, err = readMoveUsage(ctx, q, row.ProfileID, row.ID, r.now())
			if err != nil {
				return err
			}
			data.Rows, err = scope.exportRows(ctx, tx, x.MaxPayloadBytes-int64(len(assets)), &data.Queue)
			return err
		},
	)
	if err != nil {
		return empty, err
	}
	return data.encode(x.MaxPayloadBytes)
}

func (data *movePayload) encode(maxBytes int64) (instancemove.Payload, error) {
	var empty instancemove.Payload
	data.State.Agent.MainSessionID = sql.NullString{}
	data.State.Agent.SkillAutoApprove = 0
	// These switches and endpoint identifiers belong only to the source hold.
	data.State.Static = nil
	data.State.Webhooks = nil
	secrets := redact.RegisteredSecretSnapshot()
	for _, row := range data.Rows[moveDiscards] {
		var event struct {
			Payload string `json:"payload"`
		}
		if err := json.Unmarshal(row, &event); err != nil {
			return empty, errMoveScope
		}
		body, err := hex.DecodeString(event.Payload)
		if err != nil {
			return empty, errMoveScope
		}
		if redact.ExactString(string(body)) != string(body) || secrets.NeedsPayloadRedaction(string(body)) {
			return empty, &instancemove.Refusal{Code: "move_discarded_event_secret"}
		}
	}
	raw, err := json.Marshal(data, json.Deterministic(true))
	if err != nil {
		return empty, err
	}
	if int64(len(raw)) > maxBytes {
		return empty, errMoveSize
	}
	unsafe, err := secrets.NeedsNestedJSONRedaction(raw)
	if err != nil {
		return empty, err
	}
	if unsafe {
		return empty, &instancemove.Refusal{Code: instancemove.Blocked}
	}
	return instancemove.Payload{Data: raw, Digest: digestMove(raw)}, nil
}

func (r *InstanceRepo) settleMoveChecks(ctx context.Context, s moveScope) error {
	return store.ExecuteWriteOperation(
		ctx,
		r.db,
		"settle check handovers",
		func(ctx context.Context, tx *store.WriteTx) error {
			// Updating the canonical run lets the receipt trigger advance the exact pending position.
			if _, err := tx.ExecContext(
				ctx,
				`UPDATE automation_runs SET status='completed',ended_at=coalesce(ended_at,?)
 WHERE job_id IN (SELECT value FROM json_each(?)) AND id IN
 (SELECT pending_run_id FROM automation_prechecks WHERE owner_kind='job')
 AND (status='completed' OR json_extract(metadata_json,'$.instance_event_id')<>''
 OR EXISTS(SELECT 1 FROM agent_instance_events e WHERE e.run_id=automation_runs.id))`,
				store.FormatTimestamp(r.now()),
				s.args[6],
			); err != nil {
				return err
			}
			// A poll without a delivery receipt must compare with the earlier committed position on the target.
			_, err := tx.ExecContext(ctx, `UPDATE automation_prechecks SET state=pending_state,
 pending_state='',pending_items_json='',pending_receipt='',pending_run_id='',change_key=''
 WHERE owner_kind='trigger' AND owner_id IN (SELECT value FROM json_each(?)) AND pending_run_id<>''
 AND (pending_receipt=pending_run_id OR pending_items_json='[]')`, s.args[7])
			return err
		},
	)
}

func (r *InstanceRepo) ImportMove(ctx context.Context, x *instancemove.Transfer, payload instancemove.Payload,
	validate func(jsontext.Value, []string, []string) error) (instancemove.Snapshot, error) {
	var snap instancemove.Snapshot
	var arrival moveArrival
	data := &arrival.Data
	if int64(len(payload.Data)) > x.MaxPayloadBytes || payload.Digest != digestMove(payload.Data) {
		return snap, errMoveScope
	}
	if err := json.Unmarshal(payload.Data, data, json.RejectUnknownMembers(true)); err != nil {
		return snap, err
	}
	a := &data.State.Agent
	if data.MoveID != x.MoveID || !validMoveSource(a, x) ||
		(a.State != instanceStateActive && a.State != instanceStatePaused) {
		return snap, errMoveScope
	}
	if err := validate(data.Assets, data.State.Jobs, data.State.Triggers); err != nil {
		return snap, err
	}
	err := store.ExecuteWriteOperation(
		ctx,
		r.db,
		"prepare arriving agent",
		func(ctx context.Context, tx *store.WriteTx) error {
			var err error
			snap, err = readMoveSnapshot(ctx, tx, x, instancemove.Target)
			if err != nil || snap.PreviousStateJSON != "{}" {
				return err
			}
			old, err := sqlcgen.New(tx).GetAgentInstance(ctx, x.InstanceID)
			if err == nil {
				if !old.ArchivedAt.Valid || old.MovedToComputerID == "" || !moveIdentity(&old, x, x.Target) ||
					old.OwnerGeneration > x.Generation {
					return errMoveScope
				}
				arrival.Undo.Previous = &old
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if err := stageArrival(ctx, tx, x, a); err != nil {
				return err
			}
			snap, err = moveSnapshot(&data.State, &arrival)
			if err != nil {
				return err
			}
			return saveMoveSnapshot(ctx, tx, x, snap)
		},
	)
	return snap, err
}

func stageArrival(ctx context.Context, tx globalSQLExecutor, x *instancemove.Transfer, a *sqlcgen.AgentInstance) error {
	return requireMoveRow(tx.ExecContext(
		ctx,
		`INSERT INTO agent_instances
 (id,profile_id,workspace_id,agent_name,state,pause_reason,created_by_kind,created_by_id,created_at,updated_at,
 grant_ceiling,permission_ceiling,checks_enabled,depth,creator_limits,monthly_limit_tokens,monthly_limit_usd,
 follow_ups_enabled,auto_memory_enabled,ignore_after,owner_generation)
 VALUES (?,?,?,?,'paused','arriving',?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(id) DO UPDATE SET state='paused',pause_reason='arriving',archived_at=NULL,main_session_id=NULL,
 moved_to_computer_id='',moved_to_computer_name='' WHERE agent_instances.archived_at IS NOT NULL`,
		x.InstanceID,
		x.Target.ProfileID,
		x.Target.WorkspaceID,
		x.AgentName,
		a.CreatedByKind,
		a.CreatedByID,
		a.CreatedAt,
		a.UpdatedAt,
		a.GrantCeiling,
		a.PermissionCeiling,
		a.ChecksEnabled,
		a.Depth,
		a.CreatorLimits,
		a.MonthlyLimitTokens,
		a.MonthlyLimitUsd,
		a.FollowUpsEnabled,
		a.AutoMemoryEnabled,
		a.IgnoreAfter,
		a.OwnerGeneration,
	))
}

func (r *InstanceRepo) RemoveMoveImport(ctx context.Context, x *instancemove.Transfer) error {
	return store.ExecuteWriteOperation(
		ctx,
		r.db,
		"discard arriving agent",
		func(ctx context.Context, tx *store.WriteTx) error {
			snap, err := readMoveSnapshot(ctx, tx, x, instancemove.Target)
			if err != nil || snap.PreviousStateJSON == "{}" {
				return err
			}
			var arrival moveArrival
			if err := json.Unmarshal([]byte(snap.HeldAutomationJSON), &arrival); err != nil {
				return err
			}
			old := arrival.Undo.Previous
			if old == nil {
				_, err = tx.ExecContext(ctx, `DELETE FROM agent_instances WHERE id=? AND pause_reason='arriving'
 AND NOT EXISTS(SELECT 1 FROM agent_instance_moves WHERE instance_id=? AND move_id<>? AND role='target'
 AND phase NOT IN ('completed','failed','canceled','superseded'))`, x.InstanceID, x.InstanceID, x.MoveID)
			} else {
				_, err = tx.ExecContext(
					ctx,
					`UPDATE agent_instances SET state=?,pause_reason=?,archived_at=?,main_session_id=?,
 moved_to_computer_id=?,moved_to_computer_name=? WHERE id=? AND pause_reason='arriving'
 AND NOT EXISTS (SELECT 1 FROM agent_instance_moves m WHERE m.instance_id=agent_instances.id
 AND m.role='target' AND m.move_id<>? AND m.phase NOT IN ('completed','failed','canceled','superseded'))`,
					old.State,
					old.PauseReason,
					old.ArchivedAt,
					old.MainSessionID,
					old.MovedToComputerID,
					old.MovedToComputerName,
					x.InstanceID, x.MoveID,
				)
			}
			if err != nil {
				return err
			}
			return saveMoveSnapshot(
				ctx,
				tx,
				x,
				instancemove.Snapshot{PreviousStateJSON: "{}", HeldAutomationJSON: "{}"},
			)
		},
	)
}

type MoveStart struct {
	Assets        jsontext.Value
	Main          string
	PreviousMain  string
	Start         bool
	Restore       bool
	AlreadyActive bool
}

func (r *InstanceRepo) MoveStart(
	ctx context.Context,
	x *instancemove.Transfer,
	snap instancemove.Snapshot,
) (MoveStart, error) {
	var start MoveStart
	row, err := r.readQueries.GetAgentInstance(ctx, x.InstanceID)
	if err != nil {
		return start, err
	}
	if !moveIdentity(&row, x, x.Target) || row.OwnerGeneration > x.Generation {
		return start, errMoveScope
	}
	if row.OwnerGeneration == x.Generation && !row.ArchivedAt.Valid && row.PauseReason != movePauseArriving {
		start.Main = row.MainSessionID.String
		start.AlreadyActive = true
		var arrival moveArrival
		if err := json.Unmarshal([]byte(snap.HeldAutomationJSON), &arrival); err != nil {
			return start, err
		}
		start.Assets = arrival.Data.Assets
		return start, nil
	}
	var state moveCopyState
	if err := json.Unmarshal([]byte(snap.PreviousStateJSON), &state); err != nil {
		return start, err
	}
	if state.Agent.ID != x.InstanceID {
		return start, errMoveScope
	}
	start.Start = state.Agent.State == instanceStateActive
	if row.ArchivedAt.Valid {
		start.Restore = true
		start.PreviousMain = state.Agent.MainSessionID.String
		start.Start = start.Start || start.PreviousMain != ""
		return start, nil
	}
	if row.PauseReason != movePauseArriving {
		return start, errMoveScope
	}
	var arrival moveArrival
	if err := json.Unmarshal([]byte(snap.HeldAutomationJSON), &arrival); err != nil {
		return start, err
	}
	start.Assets = arrival.Data.Assets
	q := &arrival.Data.Queue
	start.Start = start.Start || len(q.Inputs)+len(q.Timers) > 0
	return start, nil
}

func (r *InstanceRepo) ActivateMove(ctx context.Context, x *instancemove.Transfer, snap instancemove.Snapshot,
	main, binding, origin string, revisions map[string]string) error {
	var state moveCopyState
	if err := json.Unmarshal([]byte(snap.PreviousStateJSON), &state); err != nil {
		return err
	}
	return store.ExecuteWriteOperation(
		ctx,
		r.db,
		"activate moved agent",
		func(ctx context.Context, tx *store.WriteTx) error {
			row, err := sqlcgen.New(tx).GetAgentInstance(ctx, x.InstanceID)
			if err != nil {
				return err
			}
			if !moveIdentity(&row, x, x.Target) || row.OwnerGeneration > x.Generation || state.Agent.ID != row.ID {
				return errMoveScope
			}
			if row.OwnerGeneration == x.Generation && !row.ArchivedAt.Valid && row.PauseReason != movePauseArriving {
				return nil
			}
			if row.ArchivedAt.Valid {
				if err := releaseMoveHolds(ctx, tx, snap); err != nil {
					return err
				}
				if err := restoreMoveMain(ctx, tx, state.Agent.MainSessionID.String, main, binding); err != nil {
					return err
				}
			} else {
				if row.PauseReason != movePauseArriving {
					return errMoveScope
				}
				var arrival moveArrival
				if err := json.Unmarshal([]byte(snap.HeldAutomationJSON), &arrival); err != nil {
					return err
				}
				if err := arrival.Data.activate(ctx, tx, x, main, binding, origin, revisions); err != nil {
					return err
				}
			}
			a := &state.Agent
			return requireMoveRow(
				tx.ExecContext(
					ctx,
					`UPDATE agent_instances SET state=?,pause_reason=?,main_session_id=nullif(?,''),
 grant_ceiling=?,permission_ceiling=?,checks_enabled=?,depth=?,creator_limits=?,
 monthly_limit_tokens=?,monthly_limit_usd=?,
 follow_ups_enabled=?,auto_memory_enabled=?,ignore_after=?,owner_generation=?,moved_to_computer_id='',
 moved_to_computer_name='',archived_at=NULL,updated_at=? WHERE id=?`,
					a.State,
					a.PauseReason,
					main,
					a.GrantCeiling,
					a.PermissionCeiling,
					a.ChecksEnabled,
					a.Depth,
					a.CreatorLimits,
					a.MonthlyLimitTokens,
					a.MonthlyLimitUsd,
					a.FollowUpsEnabled,
					a.AutoMemoryEnabled,
					a.IgnoreAfter,
					x.Generation,
					store.FormatTimestamp(r.now()),
					x.InstanceID,
				),
			)
		},
	)
}

func (data *movePayload) activate(ctx context.Context, tx globalSQLExecutor, x *instancemove.Transfer,
	main, binding, origin string, revisions map[string]string) error {
	if data.State.Agent.ID != x.InstanceID {
		return errMoveScope
	}
	for i := range data.Queue.Runs {
		run := &data.Queue.Runs[i]
		if !run.Act {
			continue
		}
		if !slices.Contains(data.State.Jobs, run.Job) || revisions[run.Job] == "" {
			return errMoveScope
		}
		raw, err := json.Marshal(map[string]string{"act_revision": revisions[run.Job]})
		if err != nil {
			return err
		}
		run.Metadata = string(raw)
	}
	data.State.Origin = origin
	scope, err := scopeForMove(x, x.Target, &data.State)
	if err != nil {
		return err
	}
	if err := scope.importRows(ctx, tx, data.Rows); err != nil {
		return err
	}
	if err := data.Queue.install(ctx, tx, x, main, binding, &data.State); err != nil {
		return err
	}
	return applyMoveUsage(ctx, sqlcgen.New(tx), x.Target.ProfileID, x.InstanceID, x.Generation, &data.Usage)
}

func restoreMoveMain(ctx context.Context, tx globalSQLExecutor, old, main, binding string) error {
	if old == "" || old == main {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE session_input_queue SET session_id=?1,
 session_generation=(SELECT input_generation FROM sessions WHERE id=?1)
 WHERE session_id=?2 AND status='queued'`, main, old); err != nil {
		return err
	}
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE agent_instance_proposal_picks SET target_session_id=? WHERE target_session_id=?
 AND queue_entry_id IN (SELECT id FROM session_input_queue WHERE session_id=? AND status='queued')`,
		main,
		old,
		main,
	); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE session_monitors SET session_id=?,owner_binding=?,status='active',
 reason='',version=version+1 WHERE session_id=? AND reason='instance_moved'`, main, binding, old)
	return err
}
