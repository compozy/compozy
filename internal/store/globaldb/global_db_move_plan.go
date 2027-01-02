package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	automation "github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/instancemove"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const moveJobResource = "automation.job"

const moveSessions = `WITH owned AS (
 SELECT id FROM sessions WHERE instance_id=?1 OR spend_instance_id=?1
 UNION SELECT main_session_id FROM agent_instances WHERE id=?1
), open_swarm AS (
 SELECT id FROM sessions WHERE id=(SELECT main_session_id FROM agent_instances WHERE id=?1)
 AND annotation_kind='lead' AND annotation_outcome IS NULL
), live AS (
 SELECT id FROM sessions WHERE (parent_session_id IN (SELECT id FROM owned)
 OR root_session_id IN (SELECT id FROM owned)) AND state<>'stopped' AND archived_at IS NULL
 AND id NOT IN (SELECT id FROM sessions WHERE instance_id=?1)
 AND id NOT IN (SELECT triage_session_id FROM agent_instance_wake_state WHERE instance_id=?1)
 AND NOT EXISTS (SELECT 1 FROM automation_runs r WHERE r.queue_session_id=sessions.id
 AND r.queue_message_id='job:'||r.id AND EXISTS (SELECT 1 FROM session_input_queue q
 WHERE q.session_id=sessions.id AND q.message_id=r.queue_message_id AND q.status IN ('queued','dispatching')))
) `

const moveStops = moveSessions + `
SELECT 'approval',coalesce(session_id,''),approval_id FROM tool_approval_pending
 WHERE (instance_id=?1 OR session_id IN (SELECT id FROM owned)) AND approval_status='pending'
UNION ALL SELECT CASE WHEN kind='clarify' THEN 'question' ELSE 'approval' END,session_id,interaction_id
 FROM session_pending_interactions WHERE session_id IN (SELECT id FROM owned) AND status IN ('pending','orphaned')
UNION ALL SELECT 'credential_request',session_id,request_id FROM credential_requests
 WHERE session_id IN (SELECT id FROM owned) AND status='pending'
UNION ALL SELECT 'action_in_flight',session_id,id FROM external_operations WHERE instance_id=?1 AND state='sent'
UNION ALL SELECT 'action_in_flight','',job_id FROM automation_change_effects
 WHERE state='sent' AND job_id IN (SELECT value FROM json_each(?2))
UNION ALL SELECT 'goal',session_id,id FROM agent_instance_goals WHERE instance_id=?1 AND state IN ('reserved','active')
UNION ALL SELECT 'loop',coalesce(origin_session_id,''),id FROM loop_runs
 WHERE (origin_session_id IN (SELECT id FROM owned) OR started_by_ref IN (SELECT id FROM owned))
 AND status IN ('queued','running','watching','needs-approval','paused')
 AND id NOT IN (SELECT run_id FROM agent_instance_goals WHERE instance_id=?1)
UNION ALL SELECT run_kind,'',run_id FROM agent_instance_paused_runs WHERE instance_id=?1
UNION ALL SELECT 'swarm',id,id FROM open_swarm
UNION ALL SELECT CASE WHEN agent_name='swarm-member' OR spawn_role='swarm' THEN 'swarm' ELSE 'child_session' END,
 id,id FROM sessions WHERE id IN (SELECT id FROM live)
 AND NOT (EXISTS(SELECT 1 FROM open_swarm) AND (agent_name='swarm-member' OR coalesce(spawn_role,'')='swarm'))
UNION ALL SELECT 'queued_message',session_id,id FROM session_input_queue q
 WHERE session_id IN (SELECT id FROM owned) AND status IN ('queued','dispatching') AND origin_class='human'
 AND NOT EXISTS (SELECT 1 FROM agent_instance_proposal_picks p WHERE p.queue_entry_id=q.id)
UNION ALL SELECT kind||'_monitor',session_id,id FROM session_monitors
 WHERE session_id IN (SELECT id FROM owned) AND kind IN ('terminal','browser') AND status IN ('active','delivering')
UNION ALL SELECT 'skill_review',coalesce(source_session_id,''),id FROM agent_skill_reviews
 WHERE instance_id=?1 AND state='pending'
ORDER BY 1,2,3`

func moveBlockers(ctx context.Context, db globalSQLExecutor, scope moveScope) ([]instancemove.Item, error) {
	rows, err := db.QueryContext(ctx, moveStops, scope.args[0], scope.args[6])
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []instancemove.Item
	for rows.Next() {
		item := instancemove.Item{Count: 1}
		if err := rows.Scan(&item.Code, &item.SessionID, &item.ResourceID); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

type MoveResources struct {
	Jobs, Triggers        []string
	Enabled               map[string]bool
	Names                 map[string]string
	VaultRefs, CheckTools []string
	Static, Webhooks      []string
	Main                  string
}

func (r *InstanceRepo) MoveResources(ctx context.Context, x *instancemove.Transfer) (MoveResources, error) {
	var res MoveResources
	row, err := r.readQueries.GetAgentInstance(ctx, x.InstanceID)
	if err != nil {
		return res, err
	}
	if !moveIdentity(&row, x, x.Source) || row.ArchivedAt.Valid {
		return res, agentinstance.ErrNotFound
	}
	res.Main = row.MainSessionID.String
	if err := listMoveResources(ctx, r.readDB, x, &res); err != nil {
		return res, err
	}
	return res, nil
}

type MoveCheckout struct {
	WorkspaceID, WorktreeID, SessionID string
}

// MoveCheckouts prefers the main session when several sessions share a checkout.
func (r *InstanceRepo) MoveCheckouts(ctx context.Context, instanceID string) ([]MoveCheckout, error) {
	rows, err := r.readDB.QueryContext(ctx, moveSessions+`SELECT workspace_id,coalesce(worktree_id,''),
 coalesce(max(CASE WHEN id=(SELECT main_session_id FROM agent_instances WHERE id=?1) THEN id END),min(id))
 FROM sessions WHERE id IN (SELECT id FROM owned) AND archived_at IS NULL AND scope='workspace'
 AND workspace_id<>'' GROUP BY workspace_id,coalesce(worktree_id,'') ORDER BY 1,2`, instanceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MoveCheckout
	for rows.Next() {
		var item MoveCheckout
		if err := rows.Scan(&item.WorkspaceID, &item.WorktreeID, &item.SessionID); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func moveIdentity(row *sqlcgen.AgentInstance, x *instancemove.Transfer, e instancemove.Endpoint) bool {
	return row.ID == x.InstanceID && row.ProfileID == e.ProfileID && row.AgentName == x.AgentName &&
		row.WorkspaceID == e.WorkspaceID
}

func listMoveResources(ctx context.Context, db globalSQLExecutor, x *instancemove.Transfer, res *MoveResources) error {
	rows, err := db.QueryContext(ctx, `WITH definitions AS (
 SELECT kind,id,json_extract(spec_json,'$.source') AS source,json_extract(spec_json,'$.event') AS event,
 json_extract(spec_json,'$.profile_id') AS profile,json_extract(spec_json,'$.workspace_id') AS workspace,
 json_extract(spec_json,'$.agent_name') AS name,json_extract(spec_json,'$.target_kind') AS target,
 json_extract(spec_json,'$.target_instance_scope') AS scope,json_extract(spec_json,'$.enabled') AS enabled,
 json_extract(spec_json,'$.name') AS title,
 coalesce(json_extract(spec_json,'$.precheck.with.vault_ref'),
          json_extract(spec_json,'$.template_config.vault_ref')) AS ref,
 coalesce(json_extract(spec_json,'$.precheck.with.tool_id'),json_extract(spec_json,'$.template_config.tool_id')) AS tool
 FROM resource_records WHERE kind IN ('automation.job','automation.trigger')
 UNION SELECT 'automation.job',id,source,NULL,profile_id,workspace_id,agent_name,
 target_kind,target_instance_scope,enabled,
 name,json_extract(precheck_json,'$.with.vault_ref'),json_extract(precheck_json,'$.with.tool_id')
 FROM automation_jobs WHERE NOT EXISTS(
 SELECT 1 FROM resource_records WHERE kind='automation.job' AND id=automation_jobs.id)
 UNION SELECT 'automation.trigger',id,source,event,profile_id,workspace_id,agent_name,
 target_kind,target_instance_scope,enabled,
 name,json_extract(nullif(template_config_json,''),'$.vault_ref'),
 json_extract(nullif(template_config_json,''),'$.tool_id')
 FROM automation_triggers WHERE NOT EXISTS(
 SELECT 1 FROM resource_records WHERE kind='automation.trigger' AND id=automation_triggers.id)
 ) SELECT kind,id,coalesce(source,'dynamic'),coalesce(event,''),coalesce(enabled,0),
 coalesce(nullif(title,''),id),coalesce(ref,''),coalesce(tool,'') FROM definitions
 WHERE profile=? AND name=? AND target='agent_instance' AND
 CASE WHEN scope='global' THEN '' ELSE coalesce(workspace,'') END=? ORDER BY kind,id`,
		x.Source.ProfileID, x.AgentName, x.Source.WorkspaceID)
	if err != nil {
		return err
	}
	defer rows.Close()
	res.Enabled = map[string]bool{}
	res.Names = map[string]string{}
	for rows.Next() {
		var enabled bool
		var kind, id, source, event, name, ref, tool string
		if err := rows.Scan(&kind, &id, &source, &event, &enabled, &name, &ref, &tool); err != nil {
			return err
		}
		res.Names[id] = name
		if ref != "" {
			res.VaultRefs = append(res.VaultRefs, ref)
		}
		if tool != "" {
			res.CheckTools = append(res.CheckTools, tool)
		}
		switch {
		case source != string(automation.JobSourceDynamic):
			res.Static = append(res.Static, id)
		case kind == moveJobResource:
			res.Enabled[id] = enabled
			res.Jobs = append(res.Jobs, id)
		default:
			res.Enabled[id] = enabled
			res.Triggers = append(res.Triggers, id)
			if event == automation.TriggerEventWebhook {
				res.Webhooks = append(res.Webhooks, id)
			}
		}
	}
	return rows.Err()
}

func movePeriod(v agentinstance.DailyBudgetUsage, tokens sql.NullInt64, usd sql.NullString) instancemove.PeriodUsage {
	p := instancemove.PeriodUsage{Tokens: v.Tokens, USD: "0", Unpriced: v.HasUnpricedUsage}
	if v.USD != nil {
		p.USD = v.USD.FloatString(8)
	}
	if tokens.Valid {
		p.TokenLimit = &tokens.Int64
	}
	if usd.Valid {
		p.USDLimit = &usd.String
	}
	return p
}

func (r *InstanceRepo) MovePlan(
	ctx context.Context,
	x *instancemove.Transfer,
	res *MoveResources,
) (instancemove.Plan, error) {
	var plan instancemove.Plan
	now := r.now()
	row, err := r.readQueries.GetAgentInstance(ctx, x.InstanceID)
	if err != nil {
		return plan, err
	}
	daily, err := r.readQueries.GetAgentInstanceDailyBudgetLimits(ctx, x.InstanceID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return plan, err
	}
	u, err := readMoveUsage(ctx, r.readQueries, row.ProfileID, row.ID, now)
	if err != nil {
		return plan, err
	}
	plan.Usage = &instancemove.Usage{Day: movePeriod(u.Daily, daily.TokenCap, daily.UsdCap),
		Month: movePeriod(u.Monthly, row.MonthlyLimitTokens, row.MonthlyLimitUsd)}
	scope, err := scopeForMove(x, x.Source, &moveCopyState{Jobs: res.Jobs, Triggers: res.Triggers, At: now})
	if err != nil {
		return plan, err
	}
	plan.Blockers, err = moveBlockers(ctx, r.readDB, scope)
	if err != nil {
		return plan, err
	}
	if err := r.moveCounts(ctx, scope, &plan); err != nil {
		return plan, err
	}
	for _, code := range []string{"identity", "limits", "definition", "skills", "events",
		"day_cards", "pace", "picks", "pull_requests", "always_ask", "cases",
		"suspicious_items", "uncertain_actions", "confirmed_writes"} {
		plan.Moves = append(plan.Moves, instancemove.Item{Code: code})
	}
	for _, code := range []string{"vault", "mcp_logins", "browser_logins", "tool_permissions", "script_approvals",
		"authority_approvals", "desktop_permissions", "transcripts", "receipts", "notice_pushes"} {
		plan.Stays = append(plan.Stays, instancemove.Item{Code: code})
	}
	for _, id := range res.Jobs {
		plan.Moves = append(plan.Moves, instancemove.Item{Code: "jobs", Name: res.Names[id], ResourceID: id, Count: 1})
	}
	for _, id := range res.Triggers {
		plan.Moves = append(
			plan.Moves,
			instancemove.Item{Code: "triggers", Name: res.Names[id], ResourceID: id, Count: 1},
		)
	}
	for _, id := range res.Static {
		plan.Stays = append(
			plan.Stays,
			instancemove.Item{Code: "static_jobs", Name: res.Names[id], ResourceID: id, Count: 1},
		)
	}
	for _, id := range res.Webhooks {
		item := instancemove.Item{Code: "webhook_addresses", Name: res.Names[id], ResourceID: id, Count: 1}
		plan.Stays = append(plan.Stays, item)
		plan.Missing = append(plan.Missing, item)
	}
	return plan, nil
}

// A pending deadline or snooze belongs to the follow-up. Open approval requests block the move.
func (r *InstanceRepo) moveCounts(ctx context.Context, scope moveScope, plan *instancemove.Plan) error {
	var follows, reports, reminders, timers, deliveries int64
	var next string
	err := r.readDB.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM agent_follow_ups WHERE instance_id=?1),
 (SELECT count(*) FROM agent_instance_reports WHERE instance_id=?1 AND `+moveReportWindow+`),
 (SELECT count(*) FROM agent_follow_ups WHERE instance_id=?1 AND
 (state='snoozed' OR (state='open' AND due_at IS NOT NULL AND deadline_generation>nudged_generation))),
 (SELECT count(*) FROM session_monitors WHERE session_id=(SELECT main_session_id FROM agent_instances WHERE id=?1)
 AND kind='timer' AND status IN ('active','delivering')),
 (SELECT count(DISTINCT delivery_id) FROM agent_delivery_sources WHERE `+moveDelivery+`),
 coalesce((SELECT next_wake_at FROM agent_instance_wake_state WHERE instance_id=?1),'')`, scope.args[:6]...).
		Scan(&follows, &reports, &reminders, &timers, &deliveries, &next)
	if err != nil {
		return err
	}
	for _, item := range []instancemove.Item{
		{Code: "follow_ups", Count: follows}, {Code: "reports", Count: reports}, {Code: "reminders", Count: reminders},
		{Code: "timers", Count: timers}, {Code: "deliveries", Count: deliveries},
	} {
		if item.Count > 0 {
			plan.Moves = append(plan.Moves, item)
		}
	}
	check := instancemove.Item{Code: "checks"}
	if next != "" {
		at, err := store.ParseTimestamp(next)
		if err != nil {
			return err
		}
		check.Detail = at.Format(time.RFC3339)
	}
	plan.Moves = append(plan.Moves, check)
	return nil
}

func (r *InstanceRepo) AdmitMove(ctx context.Context, x *instancemove.Transfer) (instancemove.Plan, error) {
	var plan instancemove.Plan
	var conflict string
	err := r.readDB.QueryRowContext(ctx, `SELECT id FROM agent_instances WHERE
 (id=?1 AND (archived_at IS NULL OR profile_id<>?2 OR agent_name<>?3 OR workspace_id<>?4))
 OR (profile_id=?2 AND agent_name=?3 AND workspace_id=?4 AND archived_at IS NULL) LIMIT 1`,
		x.InstanceID, x.Target.ProfileID, x.AgentName, x.Target.WorkspaceID).Scan(&conflict)
	if errors.Is(err, sql.ErrNoRows) {
		return plan, nil
	}
	if err == nil {
		plan.Blockers = []instancemove.Item{{Code: "instance_conflict", ResourceID: conflict, Count: 1}}
	}
	return plan, err
}

// MovePullRequest is the portable identity of a watch. The forge credentials stay local.
type MovePullRequest struct {
	Repository, Branch, Description string
	Number                          int
}

func (r *InstanceRepo) MovePullRequests(ctx context.Context, main string) ([]MovePullRequest, error) {
	rows, err := r.readDB.QueryContext(ctx, `SELECT repo_key,branch,description,json_extract(pr_cursor,'$.number')
 FROM session_monitors WHERE session_id=? AND kind='pull_request'
 AND status IN ('active','delivering') ORDER BY id`, main)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MovePullRequest
	for rows.Next() {
		var pr MovePullRequest
		if err := rows.Scan(&pr.Repository, &pr.Branch, &pr.Description, &pr.Number); err != nil {
			return nil, err
		}
		out = append(out, pr)
	}
	return out, rows.Err()
}
