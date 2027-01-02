import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_moves";

import { isSingular } from "@/lib/plural";
import type { AgentMove, AgentMoveItem } from "@/systems/agent/companion-view";

/** The place that ends a blocker. The container opens it. */
export type AgentMoveBlockerPlace =
  | { kind: "session"; sessionId: string; panel?: "companion" | "review" | "swarm" }
  | { kind: "loop"; runId: string }
  | { kind: "schedules" }
  | { kind: "instructions" };

export interface AgentMoveBlockerView {
  id: string;
  code: string;
  title: string;
  line?: string;
  link: { label: string; place: AgentMoveBlockerPlace } | null;
}

interface BlockerInput {
  item: AgentMoveItem;
  move: AgentMove;
  /** The agent as the person knows it. */
  agent: string;
  /** The main session, for work that the daemon does not tie to one session. */
  mainSessionId: string;
  locale: Locale;
}

interface BlockerCopy {
  title: (input: BlockerInput) => string;
  link?: (locale: Locale) => string;
  place?: (input: BlockerInput) => AgentMoveBlockerPlace | null;
  line?: (input: BlockerInput) => string;
}

function countOf(item: AgentMoveItem): number {
  return item.count && item.count > 0 ? item.count : 1;
}

type Counted = (input: { count: number; agent: string }, options: { locale: Locale }) => string;

function counted(one: Counted, other: Counted): BlockerCopy["title"] {
  return ({ item, agent, locale }) => {
    const count = countOf(item);
    return (isSingular(count, locale) ? one : other)({ count, agent }, { locale });
  };
}

function session(panel?: "companion" | "review" | "swarm"): BlockerCopy["place"] {
  return ({ item, mainSessionId }) => {
    const sessionId = item.session_id || mainSessionId;
    return sessionId ? { kind: "session", sessionId, ...(panel ? { panel } : {}) } : null;
  };
}

const BLOCKERS: Readonly<Record<string, BlockerCopy>> = {
  approval: {
    title: counted(m.agent_moves_block_approval_one, m.agent_moves_block_approval_other),
    link: locale => m.agent_moves_open_approval({}, { locale }),
    place: session(),
  },
  question: {
    title: counted(m.agent_moves_block_question_one, m.agent_moves_block_question_other),
    link: locale => m.agent_moves_open_question({}, { locale }),
    place: session(),
  },
  credential_request: {
    title: counted(m.agent_moves_block_credential_one, m.agent_moves_block_credential_other),
    link: locale => m.agent_moves_open_request({}, { locale }),
    place: session(),
  },
  action_in_flight: {
    title: counted(m.agent_moves_block_action_one, m.agent_moves_block_action_other),
    link: locale => m.agent_moves_open_action({}, { locale }),
    place: session("companion"),
  },
  goal: {
    title: counted(m.agent_moves_block_goal_one, m.agent_moves_block_goal_other),
    link: locale => m.agent_moves_open_goal({}, { locale }),
    place: session(),
  },
  loop: {
    title: counted(m.agent_moves_block_loop_one, m.agent_moves_block_loop_other),
    link: locale => m.agent_moves_open_loop({}, { locale }),
    place: input =>
      input.item.resource_id
        ? { kind: "loop", runId: input.item.resource_id }
        : (session()?.(input) ?? null),
  },
  swarm: {
    title: counted(m.agent_moves_block_swarm_one, m.agent_moves_block_swarm_other),
    link: locale => m.agent_moves_open_swarm({}, { locale }),
    place: session("swarm"),
  },
  child_session: {
    title: counted(m.agent_moves_block_child_one, m.agent_moves_block_child_other),
    link: locale => m.agent_moves_open_session({}, { locale }),
    place: session(),
  },
  queued_message: {
    title: counted(m.agent_moves_block_message_one, m.agent_moves_block_message_other),
    link: locale => m.agent_moves_open_message({}, { locale }),
    place: session(),
  },
  terminal_monitor: {
    title: counted(m.agent_moves_block_terminal_one, m.agent_moves_block_terminal_other),
    link: locale => m.agent_moves_open_monitor({}, { locale }),
    place: session(),
  },
  browser_monitor: {
    title: counted(m.agent_moves_block_browser_one, m.agent_moves_block_browser_other),
    link: locale => m.agent_moves_open_monitor({}, { locale }),
    place: session(),
  },
  skill_review: {
    title: counted(m.agent_moves_block_review_one, m.agent_moves_block_review_other),
    link: locale => m.agent_moves_open_review({}, { locale }),
    place: session("companion"),
  },
  uncommitted_work: {
    title: ({ item, locale }) =>
      item.resource_id
        ? m.agent_moves_block_uncommitted({}, { locale })
        : m.agent_moves_block_project_commit({}, { locale }),
    link: locale => m.agent_moves_open_changes({}, { locale }),
    place: session("review"),
  },
  unpushed_work: {
    title: ({ item, locale }) =>
      item.resource_id
        ? m.agent_moves_block_unpushed({}, { locale })
        : m.agent_moves_block_project_push({}, { locale }),
    link: locale => m.agent_moves_open_changes({}, { locale }),
    place: session("review"),
  },
  check_in_progress: {
    title: ({ locale }) => m.agent_moves_block_check({}, { locale }),
    link: locale => m.agent_moves_open_check({}, { locale }),
    place: session("companion"),
  },
  automation_conflict: {
    title: ({ move, locale }) =>
      m.agent_moves_block_schedule({ target: move.target.computer_name }, { locale }),
    link: locale => m.agent_moves_open_schedules({}, { locale }),
    place: () => ({ kind: "schedules" }),
  },
  definition_conflict: {
    title: ({ move, agent, locale }) =>
      m.agent_moves_definition({ target: move.target.computer_name, agent }, { locale }),
    link: locale => m.agent_moves_open_instructions({}, { locale }),
    place: () => ({ kind: "instructions" }),
  },
  instance_conflict: {
    title: ({ move, agent, locale }) =>
      m.agent_moves_block_agent({ target: move.target.computer_name, agent }, { locale }),
    line: ({ locale }) => m.agent_moves_block_agent_line({}, { locale }),
  },
};

/** A blocker of a newer daemon still shows, and it opens the session that it names. */
const UNKNOWN: BlockerCopy = {
  title: ({ locale }) => m.agent_moves_block_other({}, { locale }),
  link: locale => m.agent_moves_open_session({}, { locale }),
  place: ({ item }) => (item.session_id ? { kind: "session", sessionId: item.session_id } : null),
};

/** The daemon sends one item for each thing. Equal work that ends in one place is one row. */
function groupedItems(
  items: readonly AgentMoveItem[],
  input: Omit<BlockerInput, "item">
): AgentMoveItem[] {
  const groups = new Map<string, { item: AgentMoveItem; seen: Set<string> }>();
  items.forEach((item, index) => {
    const thing = item.resource_id || String(index);
    const place = BLOCKERS[item.code]?.place?.({ ...input, item });
    const key = JSON.stringify(
      place && !item.name ? [item.code, place] : [item.code, item.name, thing]
    );
    const group = groups.get(key);
    if (!group) {
      groups.set(key, { item, seen: new Set([thing]) });
      return;
    }
    if (group.seen.has(thing)) return;
    group.seen.add(thing);
    group.item = { ...group.item, count: countOf(group.item) + countOf(item) };
  });
  return [...groups.values()].map(group => group.item);
}

/** The work that must end first. The files of a different definition have their own block. */
export function agentMoveBlockers(
  move: AgentMove,
  input: { agent: string; mainSessionId: string; remote?: boolean },
  locale: Locale
): AgentMoveBlockerView[] {
  const { agent, mainSessionId, remote } = input;
  const shared = { move, agent, mainSessionId, locale };
  const items = move.blockers.filter(item => item.code !== "definition_conflict" || !item.name);
  return groupedItems(items, shared).map((item, index) => {
    const copy = BLOCKERS[item.code] ?? UNKNOWN;
    const facts: BlockerInput = { ...shared, item };
    const found = copy.place?.(facts) ?? null;
    // Loops, schedules and instructions open only for the agents of this computer.
    const place = remote && found?.kind !== "session" ? null : found;
    return {
      id: `${item.code}:${item.resource_id ?? item.session_id ?? index}`,
      code: item.code,
      title: copy.title(facts),
      line: copy.line?.(facts) ?? item.name,
      link: place && copy.link ? { label: copy.link(locale), place } : null,
    };
  });
}
