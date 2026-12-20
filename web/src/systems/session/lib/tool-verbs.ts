import * as m from "@compozy/i18n/messages/transcript_tools";

type ToolVerb = typeof m.transcript_tools_running_active;

interface ToolLabels {
  active: ToolVerb;
  past: ToolVerb;
  failure: ToolVerb;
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
  },
  Read: {
    active: m.transcript_tools_reading_active,
    past: m.transcript_tools_read_file_past,
    failure: m.transcript_tools_read_file_failure,
  },
  Write: {
    active: m.transcript_tools_writing_active,
    past: m.transcript_tools_wrote_file_past,
    failure: m.transcript_tools_write_file_failure,
  },
  Edit: {
    active: m.transcript_tools_editing_active,
    past: m.transcript_tools_edited_file_past,
    failure: m.transcript_tools_edit_file_failure,
  },
  Grep: {
    active: m.transcript_tools_searching_active,
    past: m.transcript_tools_searched_content_past,
    failure: m.transcript_tools_search_content_failure,
  },
  Glob: {
    active: m.transcript_tools_finding_files_active,
    past: m.transcript_tools_found_files_past,
    failure: m.transcript_tools_find_files_failure,
  },
  WebSearch: {
    active: m.transcript_tools_searching_web_active,
    past: m.transcript_tools_searched_web_past,
    failure: m.transcript_tools_search_web_failure,
  },
  WebFetch: {
    active: m.transcript_tools_fetching_page_active,
    past: m.transcript_tools_fetched_page_past,
    failure: m.transcript_tools_fetch_page_failure,
  },
  Task: {
    active: m.transcript_tools_running_task_active,
    past: m.transcript_tools_ran_task_past,
    failure: m.transcript_tools_run_task_failure,
  },
  Agent: {
    active: m.transcript_tools_running_agent_active,
    past: m.transcript_tools_ran_agent,
    failure: m.transcript_tools_run_agent_failure,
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
  },
  NotebookEdit: {
    active: m.transcript_tools_editing_notebook_active,
    past: m.transcript_tools_edited_notebook_past,
    failure: m.transcript_tools_edit_notebook_failure,
  },
  EnterPlanMode: {
    active: m.transcript_tools_entering_plan_mode_active,
    past: m.transcript_tools_entered_plan_mode_past,
    failure: m.transcript_tools_enter_plan_mode_failure,
  },
  ExitPlanMode: {
    active: m.transcript_tools_preparing_plan_active,
    past: m.transcript_tools_presented_plan_past,
    failure: m.transcript_tools_prepare_plan_failure,
  },
  AskUserQuestion: {
    active: m.transcript_tools_asking_active,
    past: m.transcript_tools_asked_question_past,
    failure: m.transcript_tools_ask_question_failure,
  },
  ToolSearch: {
    active: m.transcript_tools_loading_tools_active,
    past: m.transcript_tools_loaded_tools_past,
    failure: m.transcript_tools_load_tools_failure,
  },
  Skill: {
    active: m.transcript_tools_loading_skill_active,
    past: m.transcript_tools_loaded_skill,
    failure: m.transcript_tools_load_skill_failure,
  },
  compozy__terminal_exec: {
    active: m.transcript_tools_running_in_terminal_active,
    past: m.transcript_tools_used_terminal_past,
    failure: m.transcript_tools_use_terminal_failure,
  },
  compozy__terminal_open: {
    active: m.transcript_tools_opening_terminal_active,
    past: m.transcript_tools_opened_terminal_past,
    failure: m.transcript_tools_open_terminal_failure,
  },
  compozy__terminal_write: {
    active: m.transcript_tools_typing_in_terminal_active,
    past: m.transcript_tools_typed_in_terminal_past,
    failure: m.transcript_tools_type_in_terminal_failure,
  },
  compozy__terminal_read: {
    active: m.transcript_tools_reading_terminal_active,
    past: m.transcript_tools_read_terminal_past,
    failure: m.transcript_tools_read_terminal_failure,
  },
  compozy__terminal_wait: {
    active: m.transcript_tools_waiting_on_terminal_active,
    past: m.transcript_tools_waited_on_terminal_past,
    failure: m.transcript_tools_wait_on_terminal_failure,
  },
  compozy__terminal_list: {
    active: m.transcript_tools_listing_terminals_active,
    past: m.transcript_tools_listed_terminals_past,
    failure: m.transcript_tools_list_terminals_failure,
  },
  compozy__terminal_signal: {
    active: m.transcript_tools_signaling_terminal_active,
    past: m.transcript_tools_signaled_terminal_past,
    failure: m.transcript_tools_signal_terminal_failure,
  },
  compozy__terminal_close: {
    active: m.transcript_tools_closing_terminal_active,
    past: m.transcript_tools_closed_terminal_past,
    failure: m.transcript_tools_close_terminal_failure,
  },
  // The subagent family (S6): verbs instead of tool ids.
  compozy__subagent_capabilities: {
    active: m.transcript_tools_checking_subagent_capabilities_active,
    past: m.transcript_tools_checked_subagent_capabilities_past,
    failure: m.transcript_tools_check_subagent_capabilities_failure,
    tried: m.transcript_tools_tried_to_check_subagent_capabilities_tried,
  },
  compozy__subagent_delegate: {
    active: m.transcript_tools_delegating_a_subagent_active,
    past: m.transcript_tools_delegated_a_subagent_past,
    failure: m.transcript_tools_delegate_a_subagent_failure,
    tried: m.transcript_tools_tried_to_delegate_a_subagent_tried,
  },
  compozy__subagent_status: {
    active: m.transcript_tools_reading_subagent_status_active,
    past: m.transcript_tools_read_subagent_status_past,
    failure: m.transcript_tools_read_subagent_status_failure,
    tried: m.transcript_tools_tried_to_read_subagent_status_tried,
  },
  compozy__subagent_cancel: {
    active: m.transcript_tools_canceling_a_subagent_active,
    past: m.transcript_tools_canceled_a_subagent_past,
    failure: m.transcript_tools_cancel_a_subagent_failure,
    tried: m.transcript_tools_tried_to_cancel_a_subagent_tried,
  },
  // A message to another session (S3); the call itself renders as the "Sent to" card.
  compozy__session_prompt: {
    active: m.transcript_tools_sending_a_message_active,
    past: m.transcript_tools_sent_a_message_past,
    failure: m.transcript_tools_send_a_message_failure,
    tried: m.transcript_tools_tried_to_send_a_message_tried,
  },
  compozy__terminal_request_input: {
    active: m.transcript_tools_requesting_input_active,
    past: m.transcript_tools_requested_input_past,
    failure: m.transcript_tools_request_input_failure,
  },
};
