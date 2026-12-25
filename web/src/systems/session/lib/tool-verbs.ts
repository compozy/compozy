import * as m from "@compozy/i18n/messages/transcript_tools";

type ToolVerb = typeof m.transcript_tools_running_active;

interface ToolLabels {
  active: ToolVerb;
  past: ToolVerb;
  failure: ToolVerb;
  declined?: ToolVerb;
  /**
   * A settled call that failed, for families whose copy names the attempt
   * (COPY.md "Subagent Terms": "Tried to check subagent capabilities"). Absent
   * everywhere else: the verb keeps its tense and the × glyph carries the failure.
   */
  tried?: ToolVerb;
}

export const TOOL_LABELS: Record<string, ToolLabels> = {
  Bash: {
    active: m.transcript_tools_running_active,
    past: m.transcript_tools_ran_command_past,
    failure: m.transcript_tools_run_command_failure,
    declined: m.transcript_tools_run_command_declined,
  },
  Read: {
    active: m.transcript_tools_reading_active,
    past: m.transcript_tools_read_file_past,
    failure: m.transcript_tools_read_file_failure,
    declined: m.transcript_tools_read_file_declined,
  },
  Write: {
    active: m.transcript_tools_writing_active,
    past: m.transcript_tools_wrote_file_past,
    failure: m.transcript_tools_write_file_failure,
    declined: m.transcript_tools_write_file_declined,
  },
  Edit: {
    active: m.transcript_tools_editing_active,
    past: m.transcript_tools_edited_file_past,
    failure: m.transcript_tools_edit_file_failure,
    declined: m.transcript_tools_edit_file_declined,
  },
  Grep: {
    active: m.transcript_tools_searching_active,
    past: m.transcript_tools_searched_content_past,
    failure: m.transcript_tools_search_content_failure,
    declined: m.transcript_tools_search_content_declined,
  },
  Glob: {
    active: m.transcript_tools_finding_files_active,
    past: m.transcript_tools_found_files_past,
    failure: m.transcript_tools_find_files_failure,
    declined: m.transcript_tools_find_files_declined,
  },
  WebSearch: {
    active: m.transcript_tools_searching_web_active,
    past: m.transcript_tools_searched_web_past,
    failure: m.transcript_tools_search_web_failure,
    declined: m.transcript_tools_search_web_declined,
  },
  WebFetch: {
    active: m.transcript_tools_fetching_page_active,
    past: m.transcript_tools_fetched_page_past,
    failure: m.transcript_tools_fetch_page_failure,
    declined: m.transcript_tools_fetch_page_declined,
  },
  Task: {
    active: m.transcript_tools_running_task_active,
    past: m.transcript_tools_ran_task_past,
    failure: m.transcript_tools_run_task_failure,
    declined: m.transcript_tools_run_task_declined,
  },
  Agent: {
    active: m.transcript_tools_running_agent_active,
    past: m.transcript_tools_ran_agent,
    failure: m.transcript_tools_run_agent_failure,
    declined: m.transcript_tools_run_agent_declined,
  },
  Think: {
    active: m.transcript_tools_thinking_active,
    past: m.transcript_tools_thought_past,
    failure: m.transcript_tools_think_failure,
  },
  TodoWrite: {
    active: m.transcript_tools_updating_tasks_active,
    past: m.transcript_tools_updated_tasks_past,
    failure: m.transcript_tools_update_tasks_failure,
    declined: m.transcript_tools_update_tasks_declined,
  },
  NotebookEdit: {
    active: m.transcript_tools_editing_notebook_active,
    past: m.transcript_tools_edited_notebook_past,
    failure: m.transcript_tools_edit_notebook_failure,
    declined: m.transcript_tools_edit_notebook_declined,
  },
  EnterPlanMode: {
    active: m.transcript_tools_entering_plan_mode_active,
    past: m.transcript_tools_entered_plan_mode_past,
    failure: m.transcript_tools_enter_plan_mode_failure,
    declined: m.transcript_tools_enter_plan_mode_declined,
  },
  ExitPlanMode: {
    active: m.transcript_tools_preparing_plan_active,
    past: m.transcript_tools_presented_plan_past,
    failure: m.transcript_tools_prepare_plan_failure,
    declined: m.transcript_tools_prepare_plan_declined,
  },
  AskUserQuestion: {
    active: m.transcript_tools_asking_active,
    past: m.transcript_tools_asked_question_past,
    failure: m.transcript_tools_ask_question_failure,
    declined: m.transcript_tools_ask_question_declined,
  },
  ToolSearch: {
    active: m.transcript_tools_loading_tools_active,
    past: m.transcript_tools_loaded_tools_past,
    failure: m.transcript_tools_load_tools_failure,
    declined: m.transcript_tools_load_tools_declined,
  },
  Skill: {
    active: m.transcript_tools_loading_skill_active,
    past: m.transcript_tools_loaded_skill,
    failure: m.transcript_tools_load_skill_failure,
    declined: m.transcript_tools_load_skill_declined,
  },
  compozy__terminal_exec: {
    active: m.transcript_tools_running_in_terminal_active,
    past: m.transcript_tools_used_terminal_past,
    failure: m.transcript_tools_use_terminal_failure,
    declined: m.transcript_tools_use_terminal_declined,
  },
  compozy__terminal_open: {
    active: m.transcript_tools_opening_terminal_active,
    past: m.transcript_tools_opened_terminal_past,
    failure: m.transcript_tools_open_terminal_failure,
    declined: m.transcript_tools_open_terminal_declined,
  },
  compozy__terminal_write: {
    active: m.transcript_tools_typing_in_terminal_active,
    past: m.transcript_tools_typed_in_terminal_past,
    failure: m.transcript_tools_type_in_terminal_failure,
    declined: m.transcript_tools_type_in_terminal_declined,
  },
  compozy__terminal_read: {
    active: m.transcript_tools_reading_terminal_active,
    past: m.transcript_tools_read_terminal_past,
    failure: m.transcript_tools_read_terminal_failure,
    declined: m.transcript_tools_read_terminal_declined,
  },
  compozy__terminal_wait: {
    active: m.transcript_tools_waiting_on_terminal_active,
    past: m.transcript_tools_waited_on_terminal_past,
    failure: m.transcript_tools_wait_on_terminal_failure,
    declined: m.transcript_tools_wait_on_terminal_declined,
  },
  compozy__terminal_list: {
    active: m.transcript_tools_listing_terminals_active,
    past: m.transcript_tools_listed_terminals_past,
    failure: m.transcript_tools_list_terminals_failure,
    declined: m.transcript_tools_list_terminals_declined,
  },
  compozy__terminal_signal: {
    active: m.transcript_tools_signaling_terminal_active,
    past: m.transcript_tools_signaled_terminal_past,
    failure: m.transcript_tools_signal_terminal_failure,
    declined: m.transcript_tools_signal_terminal_declined,
  },
  compozy__terminal_close: {
    active: m.transcript_tools_closing_terminal_active,
    past: m.transcript_tools_closed_terminal_past,
    failure: m.transcript_tools_close_terminal_failure,
    declined: m.transcript_tools_close_terminal_declined,
  },
  // The subagent family (S6): verbs instead of tool ids.
  compozy__subagent_capabilities: {
    active: m.transcript_tools_checking_subagent_capabilities_active,
    past: m.transcript_tools_checked_subagent_capabilities_past,
    failure: m.transcript_tools_check_subagent_capabilities_failure,
    declined: m.transcript_tools_check_subagent_capabilities_declined,
    tried: m.transcript_tools_tried_to_check_subagent_capabilities_tried,
  },
  compozy__subagent_delegate: {
    active: m.transcript_tools_delegating_a_subagent_active,
    past: m.transcript_tools_delegated_a_subagent_past,
    failure: m.transcript_tools_delegate_a_subagent_failure,
    declined: m.transcript_tools_delegate_a_subagent_declined,
    tried: m.transcript_tools_tried_to_delegate_a_subagent_tried,
  },
  compozy__subagent_status: {
    active: m.transcript_tools_reading_subagent_status_active,
    past: m.transcript_tools_read_subagent_status_past,
    failure: m.transcript_tools_read_subagent_status_failure,
    declined: m.transcript_tools_read_subagent_status_declined,
    tried: m.transcript_tools_tried_to_read_subagent_status_tried,
  },
  compozy__subagent_cancel: {
    active: m.transcript_tools_canceling_a_subagent_active,
    past: m.transcript_tools_canceled_a_subagent_past,
    failure: m.transcript_tools_cancel_a_subagent_failure,
    declined: m.transcript_tools_cancel_a_subagent_declined,
    tried: m.transcript_tools_tried_to_cancel_a_subagent_tried,
  },
  // A message to another session (S3); the call itself renders as the "Sent to" card.
  compozy__session_prompt: {
    active: m.transcript_tools_sending_a_message_active,
    past: m.transcript_tools_sent_a_message_past,
    failure: m.transcript_tools_send_a_message_failure,
    declined: m.transcript_tools_send_a_message_declined,
    tried: m.transcript_tools_tried_to_send_a_message_tried,
  },
  compozy__terminal_request_input: {
    active: m.transcript_tools_requesting_input_active,
    past: m.transcript_tools_requested_input_past,
    failure: m.transcript_tools_request_input_failure,
    declined: m.transcript_tools_request_input_declined,
  },
  Delete: {
    active: m.transcript_tools_deleting_file_active,
    past: m.transcript_tools_deleted_file_past,
    failure: m.transcript_tools_delete_file_failure,
    declined: m.transcript_tools_delete_file_declined,
  },
  Move: {
    active: m.transcript_tools_moving_file_active,
    past: m.transcript_tools_moved_file_past,
    failure: m.transcript_tools_move_file_failure,
    declined: m.transcript_tools_move_file_declined,
  },
  compozy__worktree_create: {
    active: m.transcript_tools_creating_worktree_active,
    past: m.transcript_tools_created_worktree_past,
    failure: m.transcript_tools_create_worktree_failure,
    declined: m.transcript_tools_create_worktree_declined,
  },
  compozy__worktree_list: {
    active: m.transcript_tools_listing_worktrees_active,
    past: m.transcript_tools_listed_worktrees_past,
    failure: m.transcript_tools_list_worktrees_failure,
    declined: m.transcript_tools_list_worktrees_declined,
  },
  compozy__worktree_inspect: {
    active: m.transcript_tools_inspecting_worktree_active,
    past: m.transcript_tools_inspected_worktree_past,
    failure: m.transcript_tools_inspect_worktree_failure,
    declined: m.transcript_tools_inspect_worktree_declined,
  },
  compozy__worktree_remove: {
    active: m.transcript_tools_removing_worktree_active,
    past: m.transcript_tools_removed_worktree_past,
    failure: m.transcript_tools_remove_worktree_failure,
    declined: m.transcript_tools_remove_worktree_declined,
  },
  compozy__monitor_create: {
    active: m.transcript_tools_monitoring_active,
    past: m.transcript_tools_monitoring_past,
    failure: m.transcript_tools_monitor_failure,
    declined: m.transcript_tools_monitor_declined,
  },
  compozy__monitor_list: {
    active: m.transcript_tools_listing_monitors_active,
    past: m.transcript_tools_listed_monitors_past,
    failure: m.transcript_tools_list_monitors_failure,
    declined: m.transcript_tools_list_monitors_declined,
  },
  compozy__monitor_cancel: {
    active: m.transcript_tools_canceling_monitor_active,
    past: m.transcript_tools_canceled_monitor_past,
    failure: m.transcript_tools_cancel_monitor_failure,
    declined: m.transcript_tools_cancel_monitor_declined,
  },
  compozy__session_create: {
    active: m.transcript_tools_starting_a_session_active,
    past: m.transcript_tools_started_a_session_past,
    failure: m.transcript_tools_start_a_session_failure,
    declined: m.transcript_tools_start_a_session_declined,
  },
  compozy__session_list: {
    active: m.transcript_tools_listing_sessions_active,
    past: m.transcript_tools_listed_sessions_past,
    failure: m.transcript_tools_list_sessions_failure,
    declined: m.transcript_tools_list_sessions_declined,
  },
  compozy__session_status: {
    active: m.transcript_tools_checking_session_status_active,
    past: m.transcript_tools_checked_session_status_past,
    failure: m.transcript_tools_check_session_status_failure,
    declined: m.transcript_tools_check_session_status_declined,
  },
  compozy__session_history: {
    active: m.transcript_tools_reading_session_history_active,
    past: m.transcript_tools_read_session_history_past,
    failure: m.transcript_tools_read_session_history_failure,
    declined: m.transcript_tools_read_session_history_declined,
  },
  compozy__session_stop: {
    active: m.transcript_tools_stopping_a_session_active,
    past: m.transcript_tools_stopped_a_session_past,
    failure: m.transcript_tools_stop_a_session_failure,
    declined: m.transcript_tools_stop_a_session_declined,
  },
  compozy__session_wait: {
    active: m.transcript_tools_waiting_on_a_session_active,
    past: m.transcript_tools_waited_on_a_session_past,
    failure: m.transcript_tools_wait_on_a_session_failure,
    declined: m.transcript_tools_wait_on_a_session_declined,
  },
  compozy__skill_view: {
    active: m.transcript_tools_reading_skill_active,
    past: m.transcript_tools_read_skill_past,
    failure: m.transcript_tools_read_skill_failure,
    declined: m.transcript_tools_read_skill_declined,
  },
  compozy__skill_list: {
    active: m.transcript_tools_listing_skills_active,
    past: m.transcript_tools_listed_skills_past,
    failure: m.transcript_tools_list_skills_failure,
    declined: m.transcript_tools_list_skills_declined,
  },
  compozy__skill_search: {
    active: m.transcript_tools_searching_skills_active,
    past: m.transcript_tools_searched_skills_past,
    failure: m.transcript_tools_search_skills_failure,
    declined: m.transcript_tools_search_skills_declined,
  },
  compozy__browser_navigate: {
    active: m.transcript_tools_opening_page_active,
    past: m.transcript_tools_opened_page_past,
    failure: m.transcript_tools_open_page_failure,
    declined: m.transcript_tools_open_page_declined,
  },
  compozy__browser_snapshot: {
    active: m.transcript_tools_reading_page_active,
    past: m.transcript_tools_read_page_past,
    failure: m.transcript_tools_read_page_failure,
    declined: m.transcript_tools_read_page_declined,
  },
  compozy__browser_act: {
    active: m.transcript_tools_interacting_with_page_active,
    past: m.transcript_tools_interacted_with_page_past,
    failure: m.transcript_tools_interact_with_page_failure,
    declined: m.transcript_tools_interact_with_page_declined,
  },
  compozy__browser_save_screenshot: {
    active: m.transcript_tools_taking_screenshot_active,
    past: m.transcript_tools_took_screenshot_past,
    failure: m.transcript_tools_take_screenshot_failure,
    declined: m.transcript_tools_take_screenshot_declined,
  },
  compozy__browser_close: {
    active: m.transcript_tools_closing_browser_tab_active,
    past: m.transcript_tools_closed_browser_tab_past,
    failure: m.transcript_tools_close_browser_tab_failure,
    declined: m.transcript_tools_close_browser_tab_declined,
  },
  compozy__browser_reopen: {
    active: m.transcript_tools_reopening_browser_tab_active,
    past: m.transcript_tools_reopened_browser_tab_past,
    failure: m.transcript_tools_reopen_browser_tab_failure,
    declined: m.transcript_tools_reopen_browser_tab_declined,
  },
  compozy__automation_jobs_create: {
    active: m.transcript_tools_creating_automation_active,
    past: m.transcript_tools_created_automation_past,
    failure: m.transcript_tools_create_automation_failure,
    declined: m.transcript_tools_create_automation_declined,
  },
  compozy__automation_jobs_list: {
    active: m.transcript_tools_listing_automations_active,
    past: m.transcript_tools_listed_automations_past,
    failure: m.transcript_tools_list_automations_failure,
    declined: m.transcript_tools_list_automations_declined,
  },
  compozy__automation_jobs_update: {
    active: m.transcript_tools_updating_automation_active,
    past: m.transcript_tools_updated_automation_past,
    failure: m.transcript_tools_update_automation_failure,
    declined: m.transcript_tools_update_automation_declined,
  },
  compozy__automation_jobs_delete: {
    active: m.transcript_tools_deleting_automation_active,
    past: m.transcript_tools_deleted_automation_past,
    failure: m.transcript_tools_delete_automation_failure,
    declined: m.transcript_tools_delete_automation_declined,
  },
  compozy__swarm_status: {
    active: m.transcript_tools_checking_swarm_active,
    past: m.transcript_tools_checked_swarm_past,
    failure: m.transcript_tools_check_swarm_failure,
    declined: m.transcript_tools_check_swarm_declined,
  },
  compozy__swarm_add_member: {
    active: m.transcript_tools_adding_swarm_member_active,
    past: m.transcript_tools_added_swarm_member_past,
    failure: m.transcript_tools_add_swarm_member_failure,
    declined: m.transcript_tools_add_swarm_member_declined,
  },
  compozy__swarm_create: {
    active: m.transcript_tools_starting_swarm_active,
    past: m.transcript_tools_started_swarm_past,
    failure: m.transcript_tools_start_swarm_failure,
    declined: m.transcript_tools_start_swarm_declined,
  },
  compozy__tool_search: {
    active: m.transcript_tools_searching_tools_active,
    past: m.transcript_tools_searched_tools_past,
    failure: m.transcript_tools_search_tools_failure,
    declined: m.transcript_tools_search_tools_declined,
  },
  compozy__tool_info: {
    active: m.transcript_tools_inspecting_tool_active,
    past: m.transcript_tools_inspected_tool_past,
    failure: m.transcript_tools_inspect_tool_failure,
    declined: m.transcript_tools_inspect_tool_declined,
  },
  compozy__tool_list: {
    active: m.transcript_tools_listing_tools_active,
    past: m.transcript_tools_listed_tools_past,
    failure: m.transcript_tools_list_tools_failure,
    declined: m.transcript_tools_list_tools_declined,
  },
  compozy__plan_update: {
    active: m.transcript_tools_updating_plan_active,
    past: m.transcript_tools_updated_plan_past,
    failure: m.transcript_tools_update_plan_failure,
    declined: m.transcript_tools_update_plan_declined,
  },
  compozy__agent_memory_add: {
    active: m.transcript_tools_saving_memory_active,
    past: m.transcript_tools_saved_memory_past,
    failure: m.transcript_tools_save_memory_failure,
    declined: m.transcript_tools_save_memory_declined,
  },
  compozy__agent_memory_search: {
    active: m.transcript_tools_searching_memory_active,
    past: m.transcript_tools_searched_memory_past,
    failure: m.transcript_tools_search_memory_failure,
    declined: m.transcript_tools_search_memory_declined,
  },
  compozy__agent_memory_replace: {
    active: m.transcript_tools_updating_memory_active,
    past: m.transcript_tools_updated_memory_past,
    failure: m.transcript_tools_update_memory_failure,
    declined: m.transcript_tools_update_memory_declined,
  },
  compozy__agent_memory_remove: {
    active: m.transcript_tools_removing_memory_active,
    past: m.transcript_tools_removed_memory_past,
    failure: m.transcript_tools_remove_memory_failure,
    declined: m.transcript_tools_remove_memory_declined,
  },
  compozy__notify: {
    active: m.transcript_tools_notifying_active,
    past: m.transcript_tools_notified_past,
    failure: m.transcript_tools_notify_failure,
    declined: m.transcript_tools_notify_declined,
  },
};
