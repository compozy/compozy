import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_glossary";

export interface GlossaryEntry {
  readonly id: string;
  readonly term: string;
  readonly definition: string;
  readonly distinction: string;
  readonly docHref: string;
}

export interface GlossaryCategory {
  readonly id: string;
  readonly heading: string;
  readonly summary: string;
  readonly entries: readonly GlossaryEntry[];
}

export function glossaryCategories(locale: Locale): readonly GlossaryCategory[] {
  return [
    {
      id: "architecture-and-protocols",
      heading: m.site_glossary_cat_architecture({}, { locale }),
      summary: m.site_glossary_cat_architecture_desc({}, { locale }),
      entries: [
        {
          id: "agent-client-protocol",
          term: m.site_glossary_term_acp({}, { locale }),
          definition: m.site_glossary_def_acp({}, { locale }),
          distinction: m.site_glossary_diff_acp({}, { locale }),
          docHref: "/docs/agents/providers",
        },
        {
          id: "agent-operating-system",
          term: m.site_glossary_term_os({}, { locale }),
          definition: m.site_glossary_def_os({}, { locale }),
          distinction: m.site_glossary_diff_os({}, { locale }),
          docHref: "/docs",
        },
        {
          id: "control-surfaces",
          term: m.site_glossary_term_surfaces({}, { locale }),
          definition: m.site_glossary_def_surfaces({}, { locale }),
          distinction: m.site_glossary_diff_surfaces({}, { locale }),
          docHref: "/docs/guides/choose-an-operator-surface",
        },
        {
          id: "agent-md",
          term: m.site_glossary_term_agent_md({}, { locale }),
          definition: m.site_glossary_def_agent_md({}, { locale }),
          distinction: m.site_glossary_diff_agent_md({}, { locale }),
          docHref: "/docs/configuration/agent-md",
        },
      ],
    },
    {
      id: "sessions-and-orchestration",
      heading: m.site_glossary_cat_sessions({}, { locale }),
      summary: m.site_glossary_cat_sessions_desc({}, { locale }),
      entries: [
        {
          id: "session",
          term: m.site_glossary_term_session({}, { locale }),
          definition: m.site_glossary_def_session({}, { locale }),
          distinction: m.site_glossary_diff_session({}, { locale }),
          docHref: "/docs/sessions",
        },
        {
          id: "side-chat",
          term: m.site_glossary_term_side_chat({}, { locale }),
          definition: m.site_glossary_def_side_chat({}, { locale }),
          distinction: m.site_glossary_diff_side_chat({}, { locale }),
          docHref: "/docs/sessions/side-chats",
        },
        {
          id: "checkpoint-rewind",
          term: m.site_glossary_term_checkpoint({}, { locale }),
          definition: m.site_glossary_def_checkpoint({}, { locale }),
          distinction: m.site_glossary_diff_checkpoint({}, { locale }),
          docHref: "/docs/sessions/checkpoints",
        },
        {
          id: "subagent",
          term: m.site_glossary_term_subagent({}, { locale }),
          definition: m.site_glossary_def_subagent({}, { locale }),
          distinction: m.site_glossary_diff_subagent({}, { locale }),
          docHref: "/docs/sessions/isolated-subagents",
        },
        {
          id: "swarm",
          term: m.site_glossary_term_swarm({}, { locale }),
          definition: m.site_glossary_def_swarm({}, { locale }),
          distinction: m.site_glossary_diff_swarm({}, { locale }),
          docHref: "/docs/extensions/swarm",
        },
        {
          id: "linked-work",
          term: m.site_glossary_term_linked_work({}, { locale }),
          definition: m.site_glossary_def_linked_work({}, { locale }),
          distinction: m.site_glossary_diff_linked_work({}, { locale }),
          docHref: "/docs/sessions/linked-work",
        },
      ],
    },
    {
      id: "autonomous-execution",
      heading: m.site_glossary_cat_autonomy({}, { locale }),
      summary: m.site_glossary_cat_autonomy_desc({}, { locale }),
      entries: [
        {
          id: "always-on-agent",
          term: m.site_glossary_term_always_on({}, { locale }),
          definition: m.site_glossary_def_always_on({}, { locale }),
          distinction: m.site_glossary_diff_always_on({}, { locale }),
          docHref: "/docs/agents/always-on",
        },
        {
          id: "loop",
          term: m.site_glossary_term_loop({}, { locale }),
          definition: m.site_glossary_def_loop({}, { locale }),
          distinction: m.site_glossary_diff_loop({}, { locale }),
          docHref: "/docs/loops",
        },
        {
          id: "automations",
          term: m.site_glossary_term_automation({}, { locale }),
          definition: m.site_glossary_def_automation({}, { locale }),
          distinction: m.site_glossary_diff_automation({}, { locale }),
          docHref: "/docs/automation",
        },
      ],
    },
    {
      id: "operations-and-extensibility",
      heading: m.site_glossary_cat_operations({}, { locale }),
      summary: m.site_glossary_cat_operations_desc({}, { locale }),
      entries: [
        {
          id: "worktree",
          term: m.site_glossary_term_worktree({}, { locale }),
          definition: m.site_glossary_def_worktree({}, { locale }),
          distinction: m.site_glossary_diff_worktree({}, { locale }),
          docHref: "/docs/worktrees",
        },
        {
          id: "profile",
          term: m.site_glossary_term_profile({}, { locale }),
          definition: m.site_glossary_def_profile({}, { locale }),
          distinction: m.site_glossary_diff_profile({}, { locale }),
          docHref: "/docs/profiles",
        },
        {
          id: "remote-computers",
          term: m.site_glossary_term_remote({}, { locale }),
          definition: m.site_glossary_def_remote({}, { locale }),
          distinction: m.site_glossary_diff_remote({}, { locale }),
          docHref: "/docs/computers",
        },
        {
          id: "extensions",
          term: m.site_glossary_term_extension({}, { locale }),
          definition: m.site_glossary_def_extension({}, { locale }),
          distinction: m.site_glossary_diff_extension({}, { locale }),
          docHref: "/docs/extensions",
        },
        {
          id: "skills-and-capabilities",
          term: m.site_glossary_term_skills({}, { locale }),
          definition: m.site_glossary_def_skills({}, { locale }),
          distinction: m.site_glossary_diff_skills({}, { locale }),
          docHref: "/docs/skills",
        },
      ],
    },
  ];
}
