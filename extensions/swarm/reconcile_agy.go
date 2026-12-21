package swarm

import (
	"context"
	"database/sql"
	"strings"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	agyPlanNoticeKey = "agy:interrupted-plan"
	agyPlanNotice    = "Antigravity interrupted Swarm setup. Check ext__swarm__status before you continue. " +
		"Keep the current swarm and worktree. Skip planning if the plan already exists. " +
		planStep + " Add only missing members, one at a time. " +
		"Reuse the original request IDs for retries."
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
				AND NOT EXISTS (SELECT 1 FROM provider_notice_events WHERE swarm_id = s.id AND event_key = ?))`,
			s.id, s.epoch, now.UnixMilli(), time.Minute.Milliseconds(), lead.Turn.ID, agyPlanNoticeKey).Scan(&ok)
		return ok, err
	}
	if ok, err := eligible(c.db); err != nil || !ok {
		return err
	}
	var events []contracts.SessionEvent
	query := contracts.SessionEventsParams{
		WorkspaceID: c.workspace, SessionID: lead.ID, TurnID: lead.Turn.ID,
		Type: "agent_message", TopLevelOnly: true, Limit: 1,
	}
	if err := c.host.Request(ctx, sdk.HostAPIMethodSessionsEvents, query, &events); err != nil {
		return err
	}
	if len(events) != 1 || events[0].TurnID != query.TurnID || events[0].Type != query.Type ||
		strings.TrimSpace(turnEventString(events[0].Data, "text")) != "⚠ Request contains an invalid argument." {
		return nil
	}
	// The roster and lifecycle can change during the host read.
	return c.db.write(ctx, func(tx *sql.Tx) error {
		if ok, err := eligible(tx); err != nil || !ok {
			return err
		}
		if err := queueProviderNotice(ctx, tx, s.id, agyPlanNoticeKey, agyPlanNotice); err != nil {
			return err
		}
		return scheduleStallNotice(ctx, tx, s.id, now)
	})
}
