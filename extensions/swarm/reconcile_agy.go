package swarm

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	agyPlanNoticePrefix = "agy:interrupted-plan:"
	agyDiscardedPrefix  = agyPlanNoticePrefix + "discarded:"
	agyPlanFeed         = "Antigravity reported a setup error. Swarm scheduled a status check."
	// A frozen batch can reach the lead after a newer operator request.
	// Ask for a state check, never for a plan write or member admission.
	agyPlanNotice = "An earlier Antigravity turn reported a setup error. " +
		"Check ext__swarm__status and the latest operator instructions. " +
		"Ignore this notice if another turn superseded the error or a member joined. " +
		"If setup is still pending, preserve the swarm, worktree, saved plan and request IDs. " +
		"For a missing plan, ext__swarm__plan is a separate call. " + planFields
)

// agy 1.6.1 returns an ordinary end_turn after a failed generation. It sends
// the gateway warning as a final text chunk, even when no plan reached MCP.
// Use the first stall reminder for recovery. Never replay the operator prompt.
func recoverAgyPlan(
	ctx context.Context, c call, s swarmCheck, lead contracts.AnnotatedSessionSummary, now time.Time,
) error {
	if s.state != stateOpen || len(s.members) != 1 || lead.Later || activity(lead) != activityStandingBy ||
		lead.Runtime.Effective == nil || lead.Runtime.Effective.Provider != "agy" ||
		lead.Turn == nil || lead.Turn.State != "completed" || lead.Turn.ID == "" {
		return nil
	}
	// Check on entry to idle and once more when the ordinary reminder is due.
	// A failed host read must neither consume recovery nor block the stall timer.
	eligible := func(q rowQuery) (bool, error) {
		var ok bool
		err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM swarms s
			JOIN members m ON m.swarm_id = s.id AND m.kind = 'lead'
			WHERE s.id = ? AND s.epoch = ? AND s.state = 'open' AND s.final_summary IS NULL
				AND s.last_stall_notice_at IS NULL
				AND (s.quiet_since_ms IS NULL OR ? - s.quiet_since_ms >= s.stall_minutes * ?)
				AND m.latest_turn_id = ? AND m.activity = 'standing_by' AND m.state = 'live'
				AND NOT EXISTS (SELECT 1 FROM members WHERE swarm_id = s.id AND kind <> 'lead')
				AND NOT EXISTS (SELECT 1 FROM provider_notice_events WHERE swarm_id = s.id AND event_key GLOB ?))`,
			s.id, s.epoch, now.UnixMilli(), time.Minute.Milliseconds(), lead.Turn.ID, agyPlanNoticePrefix+"*").Scan(&ok)
		if err != nil {
			return false, fmt.Errorf("swarm %s: check Antigravity recovery eligibility: %w", s.id, err)
		}
		return ok, nil
	}
	if ok, err := eligible(c.db); err != nil || !ok {
		return err
	}
	if matched, err := readAgyWarning(ctx, c, lead.ID, lead.Turn.ID); err != nil || !matched {
		return err
	}
	// The roster and lifecycle can change during the host read.
	err := c.db.write(ctx, func(tx *sql.Tx) error {
		if ok, err := eligible(tx); err != nil || !ok {
			return err
		}
		if err := appendSystemMessage(ctx, tx, s.id, agyPlanFeed); err != nil {
			return err
		}
		key := fmt.Sprintf("%s%d:%s", agyPlanNoticePrefix, s.epoch, lead.Turn.ID)
		if err := queueProviderNotice(ctx, tx, s.id, key, agyPlanNotice); err != nil {
			return err
		}
		return scheduleStallNotice(ctx, tx, s.id, now)
	})
	if err != nil {
		return fmt.Errorf("swarm %s: record Antigravity recovery notice: %w", s.id, err)
	}
	return nil
}

func readAgyWarning(ctx context.Context, c call, sessionID, turnID string) (bool, error) {
	var events []contracts.SessionEvent
	query := contracts.SessionEventsParams{
		WorkspaceID: c.workspace, SessionID: sessionID, TurnID: turnID,
		Type: "agent_message", TopLevelOnly: true, Limit: 1,
	}
	// Reserve time for reconciliation to update the ordinary stall timer.
	budget := wakeHostTimeout
	if end, ok := ctx.Deadline(); ok {
		budget = min(budget, time.Until(end)/2)
	}
	lookup, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	if err := c.host.Request(lookup, sdk.HostAPIMethodSessionsEvents, query, &events); err != nil {
		return false, fmt.Errorf("session %s: read Antigravity warning: %w", sessionID, err)
	}
	return len(events) == 1 && events[0].TurnID == query.TurnID && events[0].Type == query.Type &&
		strings.TrimSpace(turnEventString(events[0].Data, "text")) == "⚠ Request contains an invalid argument.", nil
}

// Expire the check before a first attempt or a retry. Keep an uncertain batch
// for receipt lookup at finish, but never submit it again. An undelivered
// check must not consume the ordinary stall reminder.
func suppressStaleAgyNotice(ctx context.Context, tx *sql.Tx, id string) error {
	res, err := tx.ExecContext(ctx, `UPDATE provider_notice_events AS e
		SET batched = 1, event_key = ? || CASE WHEN batched = 0 THEN 'pending' ELSE message END
		WHERE swarm_id = ? AND event_key GLOB ? AND event_key NOT GLOB ?
			AND (batched = 0 OR EXISTS (SELECT 1 FROM provider_notice_batches b
				WHERE b.swarm_id = e.swarm_id AND b.first_id = e.message AND b.sent = 0))
			AND NOT EXISTS (SELECT 1 FROM swarms s JOIN members m ON m.swarm_id = s.id AND m.kind = 'lead'
				WHERE s.id = e.swarm_id AND s.state = 'open' AND s.final_summary IS NULL
				AND m.state = 'live' AND m.activity = 'standing_by'
				AND e.event_key = ? || s.epoch || ':' || m.latest_turn_id
				AND NOT EXISTS (SELECT 1 FROM members WHERE swarm_id = s.id AND kind <> 'lead'))`,
		agyDiscardedPrefix, id, agyPlanNoticePrefix+"*", agyDiscardedPrefix+"*", agyPlanNoticePrefix)
	if err != nil {
		return fmt.Errorf("swarm %s: discard stale Antigravity reminder: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("swarm %s: count discarded Antigravity reminders: %w", id, err)
	}
	if n == 0 {
		return nil
	}
	_, err = tx.ExecContext(ctx, `UPDATE swarms SET last_stall_notice_at = NULL, stalled_since = NULL WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("swarm %s: restore the stall reminder after Antigravity recovery: %w", id, err)
	}
	return nil
}
