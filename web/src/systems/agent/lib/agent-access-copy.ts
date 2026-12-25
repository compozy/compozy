import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
/**
 * Plain labels for the tool and skill allow/deny lists, shared by the create
 * dialog and agent settings. Raw IDs live in the help tip as examples.
 */
export const agentAccessCopy = (locale: Locale) =>
  ({
    title: m.agent_what_this_agent_is_allowed_to_do({}, { locale }),
    tools: {
      label: m.agent_allowed_tools({}, { locale }),
      description: m.agent_leave_empty_to_allow_everything({}, { locale }),
      help: m.agent_tool_names_or_wildcards_e_g_compozy_skill({}, { locale }),
      placeholder: m.agent_add_a_tool({}, { locale }),
    },
    toolsets: {
      label: m.agent_tool_groups({}, { locale }),
      description: m.agent_groups_of_tools_turned_on_for_this_agent({}, { locale }),
      help: m.agent_tool_group_names_e_g_compozy_catalog({}, { locale }),
      placeholder: m.agent_add_a_tool_group({}, { locale }),
    },
    denyTools: {
      label: m.agent_blocked_tools({}, { locale }),
      description: m.agent_stay_off_even_when_allowed_above({}, { locale }),
      help: m.agent_tool_names_or_wildcards_e_g_compozy_loop({}, { locale }),
      placeholder: m.agent_add_a_tool({}, { locale }),
    },
    disabledSkills: {
      label: m.agent_turned_off_skills({}, { locale }),
      description: m.agent_skills_this_agent_wont_use({}, { locale }),
      help: m.agent_skill_names_e_g_code_review_or_release({}, { locale }),
      placeholder: m.agent_add_a_skill({}, { locale }),
    },
  }) as const;

/** USW `_uiux.md` S6: the per-agent workspace grant, in plain words. */
export const agentWorkspaceAccessCopy = (locale: Locale) =>
  ({
    label: m.agent_access({}, { locale }),
    default: {
      title: m.agent_default({}, { locale }),
      description: m.agent_follows_the_permission_mode_for_other_projects({}, { locale }),
    },
    unrestricted: {
      title: m.agent_unrestricted({}, { locale }),
      description: m.agent_reads_and_changes_every_project_and_profile_without({}, { locale }),
    },
    warning: m.agent_this_agent_will_read_and_change_every_project({}, { locale }),
    readOnlyNote: m.agent_access_comes_from_where_this_agent_was_installed({}, { locale }),
  }) as const;
