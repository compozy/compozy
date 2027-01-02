package sessionrows

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

const sessionIDColumn = "session_id"

type source struct {
	key      string
	worktree bool
	columns  string
}

// Resolve names on the migrated database. Two valid migration histories can have different column orders.
var sources = map[string]source{
	"sessions": {"id", false, `
		id profile_id name agent_name provider model reasoning_effort speed acp_options_json speed_resolution_json
		runtime_status runtime_transition runtime_failure runtime_generation runtime_recovery_json
		selected_provider selected_model selected_reasoning_effort selected_speed selected_acp_options_json
		runtime_selection_revision workspace_id worktree_id session_type state archived_at acp_session_id stop_reason
		stop_escalated stop_verification_failed stop_detail subprocess_pid subprocess_started_at last_update_at stall_state
		stall_reason activity_json attached_to attach_expires_at transcript_epoch
		pending_permission_count pending_clarify_count
		blocker_revision blocker_ack_revision attention_revision last_settled_revision last_seen_revision last_seen_at
		attention_changed_at created_at updated_at failure_kind failure_summary crash_bundle_path parent_session_id
		root_session_id spawn_depth spawn_role ttl_expires_at auto_stop_on_parent notify_creator spawn_budget_json
		permission_policy_json soul_snapshot_id soul_digest parent_soul_digest input_generation creation_profile_ref
		lineage_kind origin_message_id origin_agent_name effective_workspace_access branch ended_early_turn_id
		parked_at park_reason park_until later_returned_at instance_id initiator_kind initiator_id failure_seen_at
		pinned_at pin_position pending_credential_count stop_actor stop_seq annotation_namespace annotation_key
		annotation_kind annotation_name annotation_fold annotation_outcome annotation_left annotation_intent`},
	"session_interruptions": {
		sessionIDColumn,
		false,
		"id session_id turn_id restart_id state reason question_id input_id interrupted_at",
	},
	"session_moves": {sessionIDColumn, false, "session_id role phase"},
	"session_input_queue": {
		sessionIDColumn,
		false,
		"session_id status dispatchable origin_class session_generation",
	},
	"session_work_links": {
		sessionIDColumn,
		false,
		"session_id workspace_id repo_key branch pr_number unlinked",
	},
	"session_placements":           {sessionIDColumn, false, "session_id profile_id workspace_id folder_id position"},
	"session_pending_interactions": {sessionIDColumn, false, "session_id kind status payload_json"},
	"session_prompt_admissions":    {sessionIDColumn, false, "session_id workspace_id human_ingress"},
	"automation_runs":              {sessionIDColumn, false, "session_id status task_id task_run_id loop_run_id"},
	"worktrees":                    {"id", true, "id workspace_id state branch"},
	"worktree_status":              {"worktree_id", true, "worktree_id branch detached"},
	"session_creation_profiles":    {columns: "profile_ref profile_json"},
	"session_folders":              {columns: "id position"},
	"session_replacements":         {columns: "source_session_id child_session_id"},
	"session_derivations": {
		columns: "workspace_id profile_id source_session_id child_session_id kind child_deleted_at promoted_at",
	},
	"forge_pull_requests": {columns: "workspace_id repo_key branch pr_number pr_state"},
	"automation_jobs":     {columns: "id"},
	"automation_triggers": {columns: "id"},
	"agent_instances":     {columns: "main_session_id profile_id workspace_id archived_at"},
}

func SourceTables() []string { return slices.Sorted(maps.Keys(sources)) }

type table struct {
	key      int
	worktree bool
	columns  []int
	width    int
	prefix   int
}

type registry map[string]table

func (t *Tracker) Bind(ctx context.Context, db *sql.DB) (err error) {
	tables, err := json.Marshal(SourceTables())
	if err != nil {
		return fmt.Errorf("sessionrows: encode source tables: %w", err)
	}
	// dynamic-sql: pragma_table_info reads the physical column order after migration, outside the sqlc schema.
	rows, err := db.QueryContext(ctx, `SELECT source.value, col.name, col.cid
 FROM json_each(?) AS source CROSS JOIN pragma_table_info(source.value) AS col`, string(tables))
	if err != nil {
		return fmt.Errorf("sessionrows: read source columns: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	fields := make(map[string]map[string]int)
	for rows.Next() {
		var name, column string
		var ordinal int
		if err := rows.Scan(&name, &column, &ordinal); err != nil {
			return fmt.Errorf("sessionrows: scan source column: %w", err)
		}
		if fields[name] == nil {
			fields[name] = make(map[string]int)
		}
		fields[name][column] = ordinal
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("sessionrows: read source column: %w", err)
	}
	r := make(registry, len(sources))
	for name, spec := range sources {
		tbl := table{key: -1, worktree: spec.worktree}
		for column := range strings.FieldsSeq(spec.columns) {
			i, found := fields[name][column]
			if !found {
				return fmt.Errorf("sessionrows: missing column %s.%s", name, column)
			}
			if column == spec.key {
				tbl.key = i
			}
			tbl.columns = append(tbl.columns, i)
			tbl.width = max(tbl.width, i+1)
		}
		slices.Sort(tbl.columns)
		// The driver reads consecutive columns. Start with the key and the first three tracked fields.
		if tbl.key >= 0 && len(tbl.columns) >= 3 {
			prefix := max(tbl.key, tbl.columns[2]) + 1
			if prefix*2 < tbl.width {
				tbl.prefix = prefix
			}
		}
		r[name] = tbl
	}
	t.registry.Store(&r)
	return nil
}
