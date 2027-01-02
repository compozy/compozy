package globaldb

import (
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/instancemove"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const moveMonitorPrefix = "monitor:"

type moveInput struct {
	ID, Message, Turn, Event, Text, Key string
	Priority                            int
	At                                  time.Time
	Prompt                              *store.SessionInputSyntheticPrompt
	Pick                                *sqlcgen.AgentInstanceProposalPick
}

type moveRun struct {
	ID, Job, Trigger, Metadata, Fire, Scheduled string
	Act                                         bool
}

type moveTimer struct{ ID, Description, Created, Deadline string }

type moveQueue struct {
	Inputs []moveInput
	Timers []moveTimer
	Runs   []moveRun
}

type MoveReceipt func(context.Context, string, string, string) (bool, error)

func checkMoveInput(ctx context.Context, tx globalSQLExecutor, id string) error {
	var moving bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM agent_instances i JOIN sessions s
 ON (i.id=s.instance_id OR i.id=s.spend_instance_id OR i.main_session_id=s.id)
 WHERE s.id=? AND (i.pause_reason IN ('moving','arriving') OR i.moved_to_computer_id<>''))`, id).Scan(&moving)
	if err == nil && moving {
		return agentinstance.ErrInstanceMoving
	}
	return err
}

func (r *InstanceRepo) readMoveQueue(
	ctx context.Context,
	state *moveCopyState,
	receipt MoveReceipt,
) (moveQueue, error) {
	var result moveQueue
	id := state.Agent.MainSessionID.String
	if id == "" {
		return result, nil
	}
	pending, err := r.sessions.ListPendingSessionInputs(ctx, id)
	if err != nil {
		return result, err
	}
	seen := map[string]bool{}
	for i := range pending {
		entry := &pending[i]
		if entry.OriginClass == store.SessionInputOriginClassAgent {
			continue
		}
		inputs, err := splitMoveInput(ctx, entry, receipt, seen)
		if err != nil {
			return result, err
		}
		for j := range inputs {
			in := &inputs[j]
			if strings.HasPrefix(in.Message, "job:") {
				continue
			}
			p, err := readMovePick(ctx, r.readDB, state.Agent.ID, entry.ID)
			if err != nil {
				return result, err
			}
			if p == nil && !strings.HasPrefix(in.Message, moveMonitorPrefix) {
				continue
			}
			in.Pick = p
			result.Inputs = append(result.Inputs, *in)
		}
	}
	if err := result.readTimers(ctx, r.readDB, id, seen); err != nil {
		return result, err
	}
	return result, nil
}

func splitMoveInput(
	ctx context.Context,
	e *store.SessionInputQueueEntry,
	receipt MoveReceipt,
	seen map[string]bool,
) ([]moveInput, error) {
	messages := []string{e.MessageID}
	if e.SyntheticPrompt != nil {
		messages = append(messages, e.SyntheticPrompt.CoalescedMessageIDs...)
	}
	texts := strings.SplitN(e.Text, coalesceWakeSeparator, len(messages))
	if len(messages) != len(texts) {
		return nil, errMoveScope
	}
	headStarted, err := receipt(ctx, e.SessionID, e.TurnID, e.MessageID)
	if err != nil {
		return nil, err
	}
	var out []moveInput
	for j, msg := range messages {
		if seen[msg] {
			continue
		}
		seen[msg] = true
		started := headStarted
		if j > 0 && !started {
			started, err = receipt(ctx, e.SessionID, e.TurnID, msg)
			if err != nil {
				return nil, err
			}
		}
		if started {
			continue
		}
		input := moveInput{
			ID:       e.ID,
			Message:  msg,
			Text:     texts[j],
			Turn:     e.TurnID,
			Event:    e.EventID,
			Key:      e.IdempotencyKey,
			At:       e.EnqueuedAt,
			Priority: e.Priority,
			Prompt:   e.SyntheticPrompt.Clone(),
		}
		if input.Prompt != nil {
			input.Prompt.CoalescedMessageIDs = nil
			input.Prompt.CoalesceKey = ""
			if j > 0 {
				var meta map[string]jsontext.Value
				if err := json.Unmarshal(input.Prompt.Metadata, &meta); err != nil {
					return nil, err
				}
				if meta == nil {
					return nil, errMoveScope
				}
				wake, _, _ := strings.Cut(strings.TrimPrefix(msg, moveMonitorPrefix), ":")
				meta["wake_event_id"], err = json.Marshal(wake)
				if err != nil {
					return nil, err
				}
				input.Prompt.Metadata, err = json.Marshal(meta)
				if err != nil {
					return nil, err
				}
				input.Prompt.RunID = "run-" + digestMove([]byte(msg))
			}
		}
		if j > 0 {
			input.ID = e.ID + "-" + msg
			input.Turn = "turn-" + input.ID
			input.Event = "event-" + input.ID
			input.Key = msg
		}
		out = append(out, input)
	}
	return out, nil
}

func readMovePick(
	ctx context.Context,
	db globalSQLExecutor,
	id, entry string,
) (*sqlcgen.AgentInstanceProposalPick, error) {
	var p sqlcgen.AgentInstanceProposalPick
	err := db.QueryRowContext(ctx, `SELECT report_id,proposal_index,actor,action_id,picked_at,event_id
 FROM agent_instance_proposal_picks WHERE instance_id=? AND queue_entry_id=?`, id, entry).
		Scan(&p.ReportID, &p.ProposalIndex, &p.Actor, &p.ActionID, &p.PickedAt, &p.EventID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &p, err
}

func (q *moveQueue) readTimers(ctx context.Context, tx globalSQLExecutor, main string, seen map[string]bool) error {
	rows, err := tx.QueryContext(ctx, `SELECT id,description,created_at,deadline_at FROM session_monitors
 WHERE session_id=? AND kind='timer' AND status IN ('active','delivering') ORDER BY deadline_at,id`, main)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var timer moveTimer
		if err := rows.Scan(&timer.ID, &timer.Description, &timer.Created, &timer.Deadline); err != nil {
			return err
		}
		if !seen[moveMonitorPrefix+timer.ID] {
			q.Timers = append(q.Timers, timer)
		}
	}
	return rows.Err()
}

func (q *moveQueue) readRuns(
	ctx context.Context,
	tx globalSQLExecutor,
	state *moveCopyState,
	receipt MoveReceipt,
) error {
	jobs, err := json.Marshal(state.Jobs)
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT e.run_id,e.job_id,e.trigger_id,json_object(
 'instance_event_instruction',coalesce(json_extract(r.metadata_json,'$.instance_event_instruction'),t.prompt,''),
 'instance_event_trigger_name',coalesce(json_extract(r.metadata_json,'$.instance_event_trigger_name'),t.name,''),
 'instance_event_event',coalesce(json_extract(r.metadata_json,'$.instance_event_event'),t.event,''),
 'instance_event_id',e.id,'instance_event_instance_id',e.instance_id),'','','','','',0
 FROM agent_instance_events e LEFT JOIN automation_runs r ON r.id=e.run_id
 LEFT JOIN automation_triggers t ON t.id=e.trigger_id WHERE e.instance_id=? AND e.consumed_at IS NULL
 UNION ALL SELECT r.id,r.job_id,'',json_object('act_revision',json_extract(r.metadata_json,'$.act_revision')),
 r.fire_id,r.scheduled_at,r.queue_session_id,coalesce(r.turn_id,''),r.queue_message_id,1
 FROM automation_runs r WHERE r.job_id IN (SELECT value FROM json_each(?))
 AND r.queue_session_id IS NOT NULL AND r.status IN ('running','scheduled') AND r.queue_message_id LIKE 'job:%'
 ORDER BY 1`, state.Agent.ID, string(jobs))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var run moveRun
		var owner, turn, msg string
		if err := rows.Scan(
			&run.ID,
			&run.Job,
			&run.Trigger,
			&run.Metadata,
			&run.Fire,
			&run.Scheduled,
			&owner,
			&turn,
			&msg,
			&run.Act,
		); err != nil {
			return err
		}
		if run.Act {
			started, err := receipt(ctx, owner, turn, msg)
			if err != nil {
				return err
			}
			if started {
				continue
			}
		}
		q.Runs = append(q.Runs, run)
	}
	return rows.Err()
}

func (q *moveQueue) install(
	ctx context.Context,
	tx globalSQLExecutor,
	x *instancemove.Transfer,
	main, binding string,
	state *moveCopyState,
) error {
	for i := range q.Runs {
		r := &q.Runs[i]
		if r.Act && !slices.Contains(state.Jobs, r.Job) {
			return errMoveScope
		}
		if err := r.install(ctx, tx, x); err != nil {
			return err
		}
	}
	if main == "" && len(q.Inputs)+len(q.Timers) > 0 {
		return errMoveScope
	}
	for i := range q.Inputs {
		if err := q.Inputs[i].install(ctx, tx, x.InstanceID, main); err != nil {
			return err
		}
	}
	for _, t := range q.Timers {
		if err := requireMoveRow(tx.ExecContext(
			ctx,
			`INSERT INTO session_monitors
 (id,session_id,workspace_id,profile_id,kind,description,status,created_at,deadline_at,owner_binding,version)
 VALUES (?,?,?,?,'timer',?,'active',?,?,?,1)
 ON CONFLICT(id) DO UPDATE SET session_id=excluded.session_id,owner_binding=excluded.owner_binding,
 status='active',reason='',fired_at='',version=session_monitors.version+1
 WHERE session_monitors.status='canceled' AND session_monitors.reason='instance_moved'
 AND session_monitors.profile_id=excluded.profile_id AND session_monitors.kind='timer'
 AND session_monitors.session_id IN (SELECT id FROM sessions WHERE instance_id=?)`,
			t.ID,
			main,
			x.Target.WorkspaceID,
			x.Target.ProfileID,
			t.Description,
			t.Created,
			t.Deadline,
			binding, x.InstanceID,
		)); err != nil {
			return err
		}
	}
	return nil
}

func (r *moveRun) install(ctx context.Context, tx globalSQLExecutor, x *instancemove.Transfer) error {
	status := "completed"
	if r.Act {
		status = "scheduled"
	}
	err := requireMoveRow(tx.ExecContext(
		ctx,
		`INSERT INTO automation_runs
 (id,profile_id,workspace_id,job_id,trigger_id,status,metadata_json,fire_id,scheduled_at)
 VALUES (?,?,?,nullif(?,''),nullif(?,''),?,?,nullif(?,''),nullif(?,''))
 ON CONFLICT(id) DO UPDATE SET status=excluded.status,metadata_json=excluded.metadata_json,
 queue_session_id=NULL,queue_message_id=NULL,turn_id=NULL,session_id=NULL,ended_at=NULL
 WHERE automation_runs.profile_id=excluded.profile_id AND automation_runs.job_id IS excluded.job_id
 AND automation_runs.trigger_id IS excluded.trigger_id AND (automation_runs.status='scheduled'
 OR json_extract(automation_runs.metadata_json,'$.instance_event_instance_id')=?
 OR automation_runs.error='instance_moved')`,
		r.ID,
		x.Target.ProfileID,
		x.Target.WorkspaceID,
		r.Job,
		r.Trigger,
		status,
		r.Metadata,
		r.Fire,
		r.Scheduled,
		x.InstanceID,
	))
	if err != nil || !r.Act {
		return err
	}
	return requireMoveRow(
		tx.ExecContext(ctx, `UPDATE automation_scheduler_state SET deferred_until=?,last_scheduled_at=?,
 last_fire_id=? WHERE job_id=?`, r.Scheduled, r.Scheduled, r.Fire, r.Job),
	)
}

func (i *moveInput) install(ctx context.Context, tx globalSQLExecutor, id, main string) error {
	if i.Pick == nil && !strings.HasPrefix(i.Message, moveMonitorPrefix) {
		return errMoveScope
	}
	generation, err := sqlcgen.New(tx).GetSessionInputGeneration(ctx, main)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM session_input_queue WHERE id=? AND message_id=?
 AND session_id IN (SELECT id FROM sessions WHERE instance_id=? AND id<>?)
 AND ((status='queued' AND dispatchable=0) OR status='canceled')`, i.ID, i.Message, id, main); err != nil {
		return err
	}
	req := store.SessionInputQueueInsert{
		ID: i.ID, SessionID: main, MessageID: i.Message, TurnID: i.Turn, EventID: i.Event, IdempotencyKey: i.Key,
		Priority: i.Priority, Now: i.At, SessionGeneration: generation, Text: i.Text, SyntheticPrompt: i.Prompt,
		Mode: store.SessionInputQueueModeQueue, Delivery: store.SessionInputDeliveryAfterTurn}
	if i.Pick != nil && i.Pick.Actor == pickActorOperator {
		if i.Prompt != nil {
			return errMoveScope
		}
		req.HumanIngress = true
	} else {
		if i.Prompt == nil {
			return errMoveScope
		}
		req.OwnerKind = store.SessionInputOwnerSynthetic
	}
	req = req.Normalize()
	entry, err := writeSessionInputQueueEntry(ctx, tx, &req)
	if err != nil {
		return err
	}
	p := i.Pick
	if p == nil {
		return nil
	}
	return requireMoveRow(tx.ExecContext(ctx, `INSERT INTO agent_instance_proposal_picks
 (report_id,proposal_index,instance_id,actor,action_id,picked_at,event_id,target_session_id,queue_entry_id)
 SELECT id,?,?,?,?,?,?,?,? FROM agent_instance_reports WHERE id=? AND instance_id=?`,
		p.ProposalIndex, id, p.Actor, p.ActionID, p.PickedAt, p.EventID, main, entry.ID, p.ReportID, id))
}
