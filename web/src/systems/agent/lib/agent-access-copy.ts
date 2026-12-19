import * as m from "@compozy/i18n/messages/agent";
/**
 * Plain labels for the tool and skill allow/deny lists, shared by the create
 * dialog and agent settings. Raw IDs live in the help tip as examples.
 */
export const AGENT_ACCESS_COPY = {
  get title() {
    return m.agent_what_this_agent_is_allowed_to_do();
  },
  tools: {
    get label() {
      return m.agent_allowed_tools();
    },
    get description() {
      return m.agent_leave_empty_to_allow_everything();
    },
    get help() {
      return m.agent_tool_names_or_wildcards_e_g_compozy_skill();
    },
    get placeholder() {
      return m.agent_add_a_tool();
    },
  },
  toolsets: {
    get label() {
      return m.agent_tool_groups();
    },
    get description() {
      return m.agent_groups_of_tools_turned_on_for_this_agent();
    },
    get help() {
      return m.agent_tool_group_names_e_g_compozy_catalog();
    },
    get placeholder() {
      return m.agent_add_a_tool_group();
    },
  },
  denyTools: {
    get label() {
      return m.agent_blocked_tools();
    },
    get description() {
      return m.agent_stay_off_even_when_allowed_above();
    },
    get help() {
      return m.agent_tool_names_or_wildcards_e_g_compozy_loop();
    },
    get placeholder() {
      return m.agent_add_a_tool();
    },
  },
  disabledSkills: {
    get label() {
      return m.agent_turned_off_skills();
    },
    get description() {
      return m.agent_skills_this_agent_wont_use();
    },
    get help() {
      return m.agent_skill_names_e_g_code_review_or_release();
    },
    get placeholder() {
      return m.agent_add_a_skill();
    },
  },
} as const;

/** USW `_uiux.md` S6: the per-agent workspace grant, in plain words. */
export const AGENT_WORKSPACE_ACCESS_COPY = {
  get label() {
    return m.agent_access();
  },
  default: {
    get title() {
      return m.agent_default();
    },
    get description() {
      return m.agent_follows_the_permission_mode_for_other_projects();
    },
  },
  unrestricted: {
    get title() {
      return m.agent_unrestricted();
    },
    get description() {
      return m.agent_reads_and_changes_every_project_and_profile_without();
    },
  },
  get warning() {
    return m.agent_this_agent_will_read_and_change_every_project();
  },
  get readOnlyNote() {
    return m.agent_access_comes_from_where_this_agent_was_installed();
  },
} as const;
