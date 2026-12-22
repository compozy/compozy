import * as m from "@compozy/i18n/messages/mobile_tools";

import type { Message } from "./messages";

/** What a tool does, in each tense of its line. The words are the words of the web transcript. */
export interface ToolWords {
  /** The call runs: "Reading terminal". */
  active: Message;
  /** The call ended: "Read terminal". */
  past: Message;
  /** The call never ran: "Read terminal", and "Ler terminal" in Portuguese. */
  declined: Message;
  /** The call failed, for the tools that name the attempt: "Tried to send a message". */
  tried?: Message;
}

/** The tools that have words of their own. The others say what they work on. */
export const TOOL_WORDS: Readonly<Record<string, ToolWords>> = {
  Think: {
    active: m.mobile_tools_think_active,
    past: m.mobile_tools_think_past,
    declined: m.mobile_tools_think_declined,
  },
  TodoWrite: {
    active: m.mobile_tools_update_tasks_active,
    past: m.mobile_tools_update_tasks_past,
    declined: m.mobile_tools_update_tasks_declined,
  },
  EnterPlanMode: {
    active: m.mobile_tools_enter_plan_mode_active,
    past: m.mobile_tools_enter_plan_mode_past,
    declined: m.mobile_tools_enter_plan_mode_declined,
  },
  ExitPlanMode: {
    active: m.mobile_tools_prepare_plan_active,
    past: m.mobile_tools_prepare_plan_past,
    declined: m.mobile_tools_prepare_plan_declined,
  },
  AskUserQuestion: {
    active: m.mobile_tools_ask_question_active,
    past: m.mobile_tools_ask_question_past,
    declined: m.mobile_tools_ask_question_declined,
  },
  ToolSearch: {
    active: m.mobile_tools_load_tools_active,
    past: m.mobile_tools_load_tools_past,
    declined: m.mobile_tools_load_tools_declined,
  },
  compozy__terminal_exec: {
    active: m.mobile_tools_use_terminal_active,
    past: m.mobile_tools_use_terminal_past,
    declined: m.mobile_tools_use_terminal_declined,
  },
  compozy__terminal_open: {
    active: m.mobile_tools_open_terminal_active,
    past: m.mobile_tools_open_terminal_past,
    declined: m.mobile_tools_open_terminal_declined,
  },
  compozy__terminal_write: {
    active: m.mobile_tools_type_in_terminal_active,
    past: m.mobile_tools_type_in_terminal_past,
    declined: m.mobile_tools_type_in_terminal_declined,
  },
  compozy__terminal_read: {
    active: m.mobile_tools_read_terminal_active,
    past: m.mobile_tools_read_terminal_past,
    declined: m.mobile_tools_read_terminal_declined,
  },
  compozy__terminal_wait: {
    active: m.mobile_tools_wait_on_terminal_active,
    past: m.mobile_tools_wait_on_terminal_past,
    declined: m.mobile_tools_wait_on_terminal_declined,
  },
  compozy__terminal_list: {
    active: m.mobile_tools_list_terminals_active,
    past: m.mobile_tools_list_terminals_past,
    declined: m.mobile_tools_list_terminals_declined,
  },
  compozy__terminal_signal: {
    active: m.mobile_tools_signal_terminal_active,
    past: m.mobile_tools_signal_terminal_past,
    declined: m.mobile_tools_signal_terminal_declined,
  },
  compozy__terminal_close: {
    active: m.mobile_tools_close_terminal_active,
    past: m.mobile_tools_close_terminal_past,
    declined: m.mobile_tools_close_terminal_declined,
  },
  compozy__subagent_capabilities: {
    active: m.mobile_tools_check_subagent_capabilities_active,
    past: m.mobile_tools_check_subagent_capabilities_past,
    declined: m.mobile_tools_check_subagent_capabilities_declined,
    tried: m.mobile_tools_check_subagent_capabilities_tried,
  },
  compozy__subagent_delegate: {
    active: m.mobile_tools_delegate_a_subagent_active,
    past: m.mobile_tools_delegate_a_subagent_past,
    declined: m.mobile_tools_delegate_a_subagent_declined,
    tried: m.mobile_tools_delegate_a_subagent_tried,
  },
  compozy__subagent_status: {
    active: m.mobile_tools_read_subagent_status_active,
    past: m.mobile_tools_read_subagent_status_past,
    declined: m.mobile_tools_read_subagent_status_declined,
    tried: m.mobile_tools_read_subagent_status_tried,
  },
  compozy__subagent_cancel: {
    active: m.mobile_tools_cancel_a_subagent_active,
    past: m.mobile_tools_cancel_a_subagent_past,
    declined: m.mobile_tools_cancel_a_subagent_declined,
    tried: m.mobile_tools_cancel_a_subagent_tried,
  },
  compozy__session_prompt: {
    active: m.mobile_tools_send_a_message_active,
    past: m.mobile_tools_send_a_message_past,
    declined: m.mobile_tools_send_a_message_declined,
    tried: m.mobile_tools_send_a_message_tried,
  },
  compozy__terminal_request_input: {
    active: m.mobile_tools_request_input_active,
    past: m.mobile_tools_request_input_past,
    declined: m.mobile_tools_request_input_declined,
  },
  compozy__worktree_create: {
    active: m.mobile_tools_create_worktree_active,
    past: m.mobile_tools_create_worktree_past,
    declined: m.mobile_tools_create_worktree_declined,
  },
  compozy__worktree_list: {
    active: m.mobile_tools_list_worktrees_active,
    past: m.mobile_tools_list_worktrees_past,
    declined: m.mobile_tools_list_worktrees_declined,
  },
  compozy__worktree_inspect: {
    active: m.mobile_tools_inspect_worktree_active,
    past: m.mobile_tools_inspect_worktree_past,
    declined: m.mobile_tools_inspect_worktree_declined,
  },
  compozy__worktree_remove: {
    active: m.mobile_tools_remove_worktree_active,
    past: m.mobile_tools_remove_worktree_past,
    declined: m.mobile_tools_remove_worktree_declined,
  },
  compozy__monitor_create: {
    active: m.mobile_tools_monitor_active,
    past: m.mobile_tools_monitor_past,
    declined: m.mobile_tools_monitor_declined,
  },
  compozy__monitor_list: {
    active: m.mobile_tools_list_monitors_active,
    past: m.mobile_tools_list_monitors_past,
    declined: m.mobile_tools_list_monitors_declined,
  },
  compozy__monitor_cancel: {
    active: m.mobile_tools_cancel_monitor_active,
    past: m.mobile_tools_cancel_monitor_past,
    declined: m.mobile_tools_cancel_monitor_declined,
  },
  compozy__session_create: {
    active: m.mobile_tools_start_a_session_active,
    past: m.mobile_tools_start_a_session_past,
    declined: m.mobile_tools_start_a_session_declined,
  },
  compozy__session_list: {
    active: m.mobile_tools_list_sessions_active,
    past: m.mobile_tools_list_sessions_past,
    declined: m.mobile_tools_list_sessions_declined,
  },
  compozy__session_status: {
    active: m.mobile_tools_check_session_status_active,
    past: m.mobile_tools_check_session_status_past,
    declined: m.mobile_tools_check_session_status_declined,
  },
  compozy__session_history: {
    active: m.mobile_tools_read_session_history_active,
    past: m.mobile_tools_read_session_history_past,
    declined: m.mobile_tools_read_session_history_declined,
  },
  compozy__session_stop: {
    active: m.mobile_tools_stop_a_session_active,
    past: m.mobile_tools_stop_a_session_past,
    declined: m.mobile_tools_stop_a_session_declined,
  },
  compozy__session_wait: {
    active: m.mobile_tools_wait_on_a_session_active,
    past: m.mobile_tools_wait_on_a_session_past,
    declined: m.mobile_tools_wait_on_a_session_declined,
  },
  compozy__skill_view: {
    active: m.mobile_tools_read_skill_active,
    past: m.mobile_tools_read_skill_past,
    declined: m.mobile_tools_read_skill_declined,
  },
  compozy__skill_list: {
    active: m.mobile_tools_list_skills_active,
    past: m.mobile_tools_list_skills_past,
    declined: m.mobile_tools_list_skills_declined,
  },
  compozy__skill_search: {
    active: m.mobile_tools_search_skills_active,
    past: m.mobile_tools_search_skills_past,
    declined: m.mobile_tools_search_skills_declined,
  },
  compozy__browser_navigate: {
    active: m.mobile_tools_open_page_active,
    past: m.mobile_tools_open_page_past,
    declined: m.mobile_tools_open_page_declined,
  },
  compozy__browser_snapshot: {
    active: m.mobile_tools_read_page_active,
    past: m.mobile_tools_read_page_past,
    declined: m.mobile_tools_read_page_declined,
  },
  compozy__browser_act: {
    active: m.mobile_tools_interact_with_page_active,
    past: m.mobile_tools_interact_with_page_past,
    declined: m.mobile_tools_interact_with_page_declined,
  },
  compozy__browser_save_screenshot: {
    active: m.mobile_tools_take_screenshot_active,
    past: m.mobile_tools_take_screenshot_past,
    declined: m.mobile_tools_take_screenshot_declined,
  },
  compozy__browser_close: {
    active: m.mobile_tools_close_browser_tab_active,
    past: m.mobile_tools_close_browser_tab_past,
    declined: m.mobile_tools_close_browser_tab_declined,
  },
  compozy__automation_jobs_create: {
    active: m.mobile_tools_create_automation_active,
    past: m.mobile_tools_create_automation_past,
    declined: m.mobile_tools_create_automation_declined,
  },
  compozy__automation_jobs_list: {
    active: m.mobile_tools_list_automations_active,
    past: m.mobile_tools_list_automations_past,
    declined: m.mobile_tools_list_automations_declined,
  },
  compozy__automation_jobs_update: {
    active: m.mobile_tools_update_automation_active,
    past: m.mobile_tools_update_automation_past,
    declined: m.mobile_tools_update_automation_declined,
  },
  compozy__automation_jobs_delete: {
    active: m.mobile_tools_delete_automation_active,
    past: m.mobile_tools_delete_automation_past,
    declined: m.mobile_tools_delete_automation_declined,
  },
  compozy__swarm_status: {
    active: m.mobile_tools_check_swarm_active,
    past: m.mobile_tools_check_swarm_past,
    declined: m.mobile_tools_check_swarm_declined,
  },
  compozy__swarm_add_member: {
    active: m.mobile_tools_add_swarm_member_active,
    past: m.mobile_tools_add_swarm_member_past,
    declined: m.mobile_tools_add_swarm_member_declined,
  },
  compozy__swarm_create: {
    active: m.mobile_tools_start_swarm_active,
    past: m.mobile_tools_start_swarm_past,
    declined: m.mobile_tools_start_swarm_declined,
  },
  compozy__tool_search: {
    active: m.mobile_tools_search_tools_active,
    past: m.mobile_tools_search_tools_past,
    declined: m.mobile_tools_search_tools_declined,
  },
  compozy__tool_info: {
    active: m.mobile_tools_inspect_tool_active,
    past: m.mobile_tools_inspect_tool_past,
    declined: m.mobile_tools_inspect_tool_declined,
  },
  compozy__tool_list: {
    active: m.mobile_tools_list_tools_active,
    past: m.mobile_tools_list_tools_past,
    declined: m.mobile_tools_list_tools_declined,
  },
  compozy__plan_update: {
    active: m.mobile_tools_update_plan_active,
    past: m.mobile_tools_update_plan_past,
    declined: m.mobile_tools_update_plan_declined,
  },
  compozy__agent_memory_add: {
    active: m.mobile_tools_save_memory_active,
    past: m.mobile_tools_save_memory_past,
    declined: m.mobile_tools_save_memory_declined,
  },
  compozy__agent_memory_search: {
    active: m.mobile_tools_search_memory_active,
    past: m.mobile_tools_search_memory_past,
    declined: m.mobile_tools_search_memory_declined,
  },
  compozy__agent_memory_replace: {
    active: m.mobile_tools_update_memory_active,
    past: m.mobile_tools_update_memory_past,
    declined: m.mobile_tools_update_memory_declined,
  },
  compozy__agent_memory_remove: {
    active: m.mobile_tools_remove_memory_active,
    past: m.mobile_tools_remove_memory_past,
    declined: m.mobile_tools_remove_memory_declined,
  },
  compozy__notify: {
    active: m.mobile_tools_notify_active,
    past: m.mobile_tools_notify_past,
    declined: m.mobile_tools_notify_declined,
  },
};
