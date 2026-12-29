package swarm

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/sdk/go/contracts"
)

type restartRequest struct {
	restartInput
	Interrupted bool `json:"interrupted_turn,omitempty"`
}

type restartIntent struct {
	restartResult
	id, started                                         int64
	epoch, step                                         int
	swarmID, caller, key, child, state, cleanup, prompt string
	agent, worktreeID, path                             string
	input                                               restartRequest
	runtime                                             *contracts.PromptRuntimeSelectionPayload
	noChild, background, suppressed, deleted            bool
}

func loadRestart(ctx context.Context, q rowQuery, id, caller, key string) (restartIntent, error) {
	r := restartIntent{swarmID: id, caller: caller, key: key}
	var input, runtime, checkout, result string
	err := q.QueryRowContext(ctx, `SELECT r.id, r.member_name, r.state, r.step, r.epoch, r.started_ms, r.child_name,
		r.previous_session_id, COALESCE(r.session_id, ''), COALESCE(r.brief_seq, 0), COALESCE(r.prompt_text, ''),
		COALESCE(r.cleanup_reason, ''), r.request_json, r.runtime_json, COALESCE(r.checkout_json, 'null'),
		COALESCE(r.result_json, '{}'), m.restarts, COALESCE(m.worktree_id, ''), COALESCE(m.worktree_path, ''),
		COALESCE(json_extract(m.request_json, '$.agent'), 'swarm-member'), COALESCE(r.delivery='canceled', 0)
		FROM member_restarts r JOIN members m ON m.swarm_id = r.swarm_id AND m.name = r.member_name
		WHERE r.swarm_id = ? AND r.requested_by = ? AND r.request_id = ?`, id, caller, key).
		Scan(&r.id, &r.Name, &r.state, &r.step, &r.epoch, &r.started, &r.child,
			&r.PreviousSessionID, &r.SessionID, &r.BriefSeq,
			&r.prompt, &r.cleanup, &input, &runtime, &checkout, &result, &r.Restarts, &r.worktreeID, &r.path,
			&r.agent, &r.suppressed)
	if err != nil {
		return r, err
	}
	if r.state == restartDone {
		var saved restartResult
		err = json.Unmarshal([]byte(result), &saved)
		r.restartResult = saved
		return r, err
	}
	err = errors.Join(json.Unmarshal([]byte(input), &r.input), json.Unmarshal([]byte(runtime), &r.runtime),
		json.Unmarshal([]byte(checkout), &r.Worktree))
	return r, err
}

func reserveRestart(ctx context.Context, c call, a actor, in restartInput) (restartIntent, error) {
	r := restartIntent{
		Name:    in.Name,
		swarmID: a.swarmID,
		caller:  a.name,
		key:     a.addKey(in.RequestID),
		step:    restartReserved,
		state:   restartRunning,
		started: time.Now().UnixMilli(),
	}
	m, err := readLifecycleMember(ctx, c.db, r.swarmID, in.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return r, invalid(fieldName, "use a member name from the swarm roster")
	}
	if err != nil {
		return r, err
	}
	if m.addedBy != a.name || a.role == roleLead && m.kind != roleMember ||
		a.role == roleMember && m.kind != roleHelper {
		return r, forbidden(restartAuthority)
	}
	r.PreviousSessionID, r.worktreeID, r.path = m.sessionID, m.worktreeID, m.path
	var title string
	err = c.db.QueryRowContext(ctx, `SELECT s.epoch, m.assignment_title,
		COALESCE(json_extract(m.request_json, '$.agent'), 'swarm-member')
		FROM members m JOIN swarms s ON s.id = m.swarm_id WHERE m.swarm_id = ? AND m.name = ?`, r.swarmID, in.Name).
		Scan(&r.epoch, &title, &r.agent)
	if err != nil {
		return r, err
	}
	if err := r.checkFence(ctx, c.db); err != nil {
		return r, err
	}
	in.Assignment, _ = shortenAssignment(in.Assignment)
	in.Assignment = firstNonempty(in.Assignment, title)
	r.input.restartInput = in
	r.runtime = in.Runtime
	if err := r.checkCheckout(ctx, c, m); err != nil {
		return r, err
	}
	err = r.reserve(ctx, c.db, a)
	return r, err
}

func (r *restartIntent) reserve(ctx context.Context, db *swarmStore, a actor) error {
	input, err := json.Marshal(r.input)
	if err != nil {
		return err
	}
	runtime, err := json.Marshal(r.runtime)
	if err != nil {
		return err
	}
	checkout, err := json.Marshal(r.Worktree)
	if err != nil {
		return err
	}
	return db.write(ctx, func(tx *sql.Tx) error {
		if err := a.checkSession(ctx, tx); err != nil {
			return err
		}
		if err := r.checkFence(ctx, tx); err != nil {
			return err
		}
		return tx.QueryRowContext(
			ctx,
			`INSERT INTO member_restarts
		(swarm_id, member_name, requested_by, request_id, request_json, runtime_json, state, step, epoch,
		started_ms, child_name, previous_session_id, checkout_json)
		SELECT ?1, ?2, ?3, ?4, ?5, ?6, 'running', 1, ?7, ?8, ?2 || '#' || (COUNT(*)+1), ?9, ?10
		FROM member_restarts WHERE swarm_id = ?1 AND member_name = ?2 RETURNING id, child_name`,
			r.swarmID,
			r.Name,
			a.name,
			r.key,
			string(input),
			string(runtime),
			r.epoch,
			r.started,
			r.PreviousSessionID,
			string(checkout),
		).
			Scan(&r.id, &r.child)
	})
}

func (r *restartIntent) checkFence(ctx context.Context, q rowQuery) error {
	var state, member, session, helpers string
	var epoch, count int
	err := q.QueryRowContext(ctx, `SELECT s.state, s.epoch, m.state, COALESCE(m.session_id, ''), m.restarts,
		COALESCE((SELECT group_concat(h.name, ', ' ORDER BY h.name) FROM members h
		WHERE h.swarm_id = m.swarm_id AND h.added_by = m.name AND h.kind = 'helper'
		AND h.state IN ('adding', 'live', 'retiring')), '')
		FROM members m JOIN swarms s ON s.id = m.swarm_id WHERE m.swarm_id = ? AND m.name = ?`, r.swarmID, r.Name).
		Scan(&state, &epoch, &member, &session, &count, &helpers)
	switch {
	case err != nil:
		return err
	case state != stateOpen:
		return invalidState(state)
	case r.epoch != epoch || session != r.PreviousSessionID:
		return r.interrupted()
	case member != stateLive:
		return invalidState(member)
	case count >= 20:
		return failure(
			"limit_restarts",
			r.Name+" restarted 20 times, which is the limit. Add a new member.",
			details{fieldLimit: 20},
		)
	case helpers != "":
		return failure(
			"member_has_helpers",
			fmt.Sprintf("Retire the helpers of %s before you restart it: %s.", r.Name, helpers),
			details{fieldHelpers: strings.Split(helpers, ", ")},
		)
	}
	return nil
}

func switchRestart(ctx context.Context, db *swarmStore, r *restartIntent, baseline usageBaseline) error {
	return db.write(ctx, func(tx *sql.Tx) error {
		role := roleMember
		if r.caller == roleLead {
			role = roleLead
		}
		seq, err := appendMessage(ctx, tx, r.swarmID, messageDraft{
			author:    r.caller,
			role:      role,
			kind:      kindBrief,
			body:      r.input.Brief,
			mention:   r.Name,
			requestID: "restart:" + r.key,
		})
		if err != nil {
			return err
		}
		r.BriefSeq = seq
		cursor, err := r.renderPrompt(ctx, tx)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE outbox SET queue_entry_id = NULL WHERE swarm_id = ? AND target_name = ? AND state = 'consumed'`,
			r.swarmID,
			r.Name,
		); err != nil {
			return err
		}
		if err := cancelMemberWakes(ctx, tx, r.swarmID, r.Name); err != nil {
			return err
		}
		var switched int64
		err = tx.QueryRowContext(ctx, `UPDATE member_restarts AS r SET
		step = 4, brief_seq = ?1, delivery = COALESCE(r.delivery, 'pending'), prompt_text = ?2,
		left_at = next.time, joined_at = prior.time,
		usage_baseline_tokens = m.usage_baseline_tokens, usage_baseline_cost = m.usage_baseline_cost,
		usage_baseline_currency = m.usage_baseline_currency, events_cursor = m.events_cursor
		FROM members m JOIN messages next ON next.swarm_id = m.swarm_id AND next.seq = ?1
		LEFT JOIN messages prior ON prior.swarm_id = m.swarm_id AND prior.seq = m.brief_seq
		WHERE r.id = ?3 AND r.step = 3 AND r.state = 'running' AND m.swarm_id = r.swarm_id
		AND m.name = r.member_name AND m.session_id = r.previous_session_id
		RETURNING id`, seq, r.prompt, r.id).Scan(&switched)
		if err != nil {
			return err
		}
		// A finish can mark the member for retirement while the durable stop decision still needs a switch.
		err = tx.QueryRowContext(ctx, `UPDATE members SET session_id = ?, restarts = restarts+1,
		brief_seq = ?, assignment_title = ?, runtime_json = (SELECT runtime_json FROM member_restarts WHERE id = ?),
		assignment_state = 'open', done_summary_seq = NULL, read_seq = ?, events_cursor = 0, latest_turn_id = NULL,
		last_stop_seq = 0, operator_stopped = 0, stopped_by = NULL, pending_stop_role = NULL, pending_stop_after = NULL,
		last_provider_error = NULL, activity = 'standing_by',
		pending_questions = 0, pending_approvals = 0, pending_credentials = 0, attention_seen = 0, attention_acknowledged = 0,
		usage_baseline_tokens = ?, usage_baseline_cost = ?, usage_baseline_currency = ?
		WHERE swarm_id = ? AND name = ? AND session_id = ?
		AND (state = 'live' OR (state = 'retiring' AND finish_member = 1)) RETURNING restarts`,
			r.SessionID, seq, r.input.Assignment, r.id, cursor, baseline.tokens, baseline.cost, baseline.currency,
			r.swarmID, r.Name, r.PreviousSessionID).Scan(&r.Restarts)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO outbox
		(swarm_id, target_name, first_unread_seq, reason, origin, state, idempotency_key, refuse_human_stop)
		VALUES (?, ?, ?, 'first_prompt', 'invocation', 'pending', ?, 1)`, r.swarmID, r.Name, seq, r.promptKey())
		return err
	})
}

// The checkout belongs to the member across sessions, including a replacement that arrived after cancellation.
func keepRestartCheckout(ctx context.Context, tx *sql.Tx, r *restartIntent, reason string) error {
	if reason == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, `UPDATE members SET worktree_kept_reason = ?
		WHERE swarm_id = ? AND name = ?`, reason, r.swarmID, r.Name)
	return err
}

// recordRestartArchive ends the membership of the earlier session at its archive. The session can end a turn after
// the switch, and the usage of that turn belongs to the member. A deleted session has no archive time.
func recordRestartArchive(
	ctx context.Context, db *swarmStore, r *restartIntent, reason string, archivedAt *time.Time,
) error {
	var left any
	if archivedAt != nil {
		left = archivedAt.UTC().Format(time.RFC3339Nano)
	}
	return db.write(ctx, func(tx *sql.Tx) error {
		if err := keepRestartCheckout(ctx, tx, r, reason); err != nil {
			return err
		}
		_, err := tx.ExecContext(
			ctx,
			`UPDATE member_restarts SET step = 5, cleanup_reason = NULLIF(?, ''),
			left_at = COALESCE(?, strftime('%Y-%m-%dT%H:%M:%fZ', 'now')) WHERE id = ? AND step = 4`,
			reason,
			left,
			r.id,
		)
		return err
	})
}
