package globaldb

const moveReportWindow = `(created_at>=?6 OR state<>'delivered' OR kind='proposal')`

// Only these columns cross computers. Local identifiers and authorizations stay at their source.
var portableTables = []moveTable{
	{"agent_instance_daily_budget_limits",
		"instance_id,token_cap,usd_cap,updated_at",
		moveOwned, false},
	{"agent_instance_daily_budget_notices",
		"instance_id,day,issued_at",
		moveOwned, false},
	{"agent_instance_daily_budget_uncertain_days",
		"instance_id,day,source_session_id,recorded_at",
		moveOwned, false},
	{"agent_instance_wake_state",
		"sources_asked,source_outcomes_failed,instance_id,next_wake_at,last_wake_at,last_digest," +
			"last_digest_at,automation_cursor,unattended_turns,engaged_at,events_omitted,quiet_streak," +
			"failure_streak,occurrence_id,triage_session_id,occurrence_started_at,rotation_due_session," +
			"occurrence_" + instanceWakeCanceledResult + ",occurrence_day,occurrence_zone",
		moveOwned, false},
	{"agent_instance_seen",
		"instance_id,operator_id,last_seen_at",
		moveOwned, false},
	{"agent_instance_source_states",
		"instance_id,source_id,ref_digest,state_generation,committed_state,committed_at," +
			"pending_state,pending_occurrence_id,last_polled_at,last_success_at,last_item_count," +
			"last_error_code,last_error_detail,failure_streak,next_poll_at,updated_at",
		moveOwned, false},
	{"agent_instance_reports",
		"id,instance_id,source_key,kind,payload,fingerprint,state,prompt_admission_id," +
			"event_session_id,event_seq,created_at,delivered_at,recovery_noted,picks_tracked",
		moveOwned + " AND " + moveReportWindow, false},
	// Older peers ignore unknown table keys in Rows. Only the queue can attach a pick to an input.
	{movePicks,
		"report_id,proposal_index,instance_id,actor,action_id,picked_at,event_id,target_session_id",
		moveOwned + " AND " + moveReport, false},
	{"agent_instance_events",
		"id,instance_id,trigger_id,run_id,summary,received_at,consumed_at,occurrence_id,source_kind," +
			"job_id,expires_at,author_grant_ceiling,delivery_mode,respect_quiet_window,required_reads," +
			"attempt_count,action_id,action_linked_by,action_revision",
		moveOwned + " AND consumed_at IS NULL", false},
	{"agent_instance_proposal_dispositions",
		"report_id,proposal_index,instance_id,state,snoozed_until,actor,updated_at",
		moveOwned, false},
	{"agent_instance_proposal_seen",
		"report_id,proposal_index",
		moveReport, false},
	{"agent_instance_day_cards",
		"instance_id,day,time_zone,anchor_report_id,revision,sections_json,checked_at,updated_at",
		moveOwned, false},
	{"agent_instance_day_card_keys",
		"instance_id,day,key_digest",
		moveOwned, false},
	{"agent_instance_job_read_status",
		"job_id,instance_id,last_occurrence_id,last_run_id,last_checked_at,last_verified_at," +
			"last_read_status,last_error_code,unsatisfied_reads,updated_at",
		moveOwned + " AND " + moveJob, false},
	{"agent_notices",
		"notice_id,instance_id,producer,day,decision,counted,at",
		moveOwned, false},
	{"agent_follow_ups",
		"id,instance_id,origin,kind,owner,title,quote,quote_digest,due_at,due_date_only,timezone," +
			"person,subject,source_tool,source_account,source_ref,source_session_id,source_turn_id," +
			"evidence_after,source_anchor,state,snoozed_until,deadline_generation,nudged_generation," +
			"last_check_at,last_check_error,closed_reason,closed_at,expects,answer_message_id," +
			"answer_text,answer_at,answer_verdict,name_required_until",
		moveOwned, false},
	{"agent_proposal_outcomes",
		"report_id,proposal_index,instance_id,kind,outcome,at",
		moveOwned, false},
	{"agent_proposal_kinds",
		"instance_id,kind,held_until,released_at,updated_at",
		moveOwned, false},
	{"suspicious_content",
		"id,instance_id,session_id,turn_id,source,source_ref,rule,content_redacted,content_digest," +
			"state,created_at,cleared_at",
		moveOwned, false},
	{"agent_always_ask",
		"instance_id,subject,created_at",
		moveOwned, false},
	{"external_operations",
		"id,session_id,instance_id,tool_id,account,effect_digest,request_key,state,receipt_json," +
			"created_at,sent_at,finished_at",
		moveOwned + " AND state='uncertain'", false},
	{moveCasesTable,
		"id,profile_id,workspace_id,origin_kind,origin_label,source_id,source_ref,instance_id,title," +
			"state,worked,needs_operator,sessions,attempts,failures,retries,again,stalls," +
			"waiting_operator,gaps,last_agent,last_agent_role,outcome_kind,opened_at,updated_at," +
			"observed_at,closed_at,revision,summarized_revision,backfilled",
		moveOwned, false},
	{"monthly_budget_state",
		"profile_id,scope,month,notified_80_at,paused_at,resumed_at",
		"profile_id=?2 AND scope=?1", false},
	{"case_keys",
		"profile_id,workspace_id,origin_kind,source_id,source_ref,key_kind,key,case_id",
		moveCase, false},
	{"case_signals",
		"id,case_id,signal_key,title,summary,url,attributes,first_seen_at,last_seen_at,present," +
			"occurrences,status",
		moveCase, false},
	{"case_attempts",
		"id,case_id,kind,caller_attempt_id,caller_session_id,caller_title,caller_agent_name," +
			"session_id,workspace_id,profile_id,whole_session,subagent_id,report_id,proposal_index," +
			"admission_id,agent_name,role,title,prior_attempt_id,shared,last_status,started_at,ended_at," +
			"error,session_deleted_at",
		moveCase, false},
	{"case_attempt_turns",
		"session_id,turn_id,attempt_id,rule,started_at,ended_at,outcome",
		moveAttempt, false},
	{"case_attempt_signals",
		"attempt_id,signal_id,evidence,rule",
		moveAttempt, false},
	{"case_facts",
		"id,case_id,attempt_id,signal_id,kind,at,stated_by,outcome_kind,label,url,strength,note," +
			"author_session_id,request_key,detail",
		moveCase, false},
	{"case_pull_request_links",
		"fact_id,session_id,case_id,url,attempt_id,evidence,through_seq,origin_only",
		moveCase, false},
	{"case_pull_request_sources",
		"case_id,source_id,origin_only,url,observed_at,through_seq",
		moveCase, false},
	{"agent_memory_origins",
		"profile_id,origin,agent_name,entry_digest,session_id,turn_id,quote,created_at," +
			"pending_replace",
		moveMemory, true},
	{"agent_memory_removed",
		"profile_id,origin,agent_name,entry_digest,session_id,turn_id,state,target_digest," +
			"removed_at",
		moveMemory, true},
	{"agent_memory_changes",
		"profile_id,origin,agent_name,change_id,created_at,author,kind,state,undo_of,undone," +
			"lines_json,archive_json,sources_json",
		moveMemory, true},
	{"agent_memory_extra_sources",
		"profile_id,origin,agent_name,entry_digest,position,import_id,session_id,turn_id,quote," +
			"created_at",
		moveMemory, true},
	{"agent_memory_tidy",
		"profile_id,origin,agent_name,digest,last_run",
		moveMemory, true},
	{"agent_deliveries",
		"dedupe_key,kind,title,ref,digest,file_size,first_at,last_at",
		"dedupe_key IN (SELECT delivery_id FROM agent_delivery_sources WHERE " + moveDelivery + ")", true},
	{moveDeliverySources,
		"delivery_id,profile_id,workspace_id,agent_name,source_agent,session_id,session_title," +
			"turn_id,title,proof,forge_account,repo_key,branch,pr_number,at",
		moveDelivery, true},
	{"automation_scheduler_state",
		"job_id,next_run_at,last_run_at,last_scheduled_at,last_fire_id,schedule_hash," +
			"catch_up_policy,misfire_grace_seconds,consecutive_resume_failures,last_misfire_at," +
			"misfire_count,updated_at,deferred_until,held_for_sign_in",
		moveJob, false},
	{
		"automation_prechecks",
		"owner_kind,owner_id,change_key,ref_digest,generation,state,pending_state," +
			"pending_items_json,pending_run_id,pending_receipt,last_checked_at,last_changed_at," +
			"failure_streak,last_error_code,next_check_at",
		`(owner_kind='job' AND owner_id IN (SELECT value FROM json_each(?7))) OR ` +
			`(owner_kind='trigger' AND owner_id IN (SELECT value FROM json_each(?8)))`,
		false,
	},
	{"automation_change_effects",
		"job_id,change_key,effect_digest,run_id,tool_id,target,state,result_json,at,attempt",
		moveJob + " AND state='confirmed'", false},
	{moveDiscards,
		"id,trigger_id,job_id,delivery_id,rule_index,title,summary,content_digest,routing_json," +
			"payload,replay_run_id,at",
		moveJob + " OR " + moveTrigger, false},
}
