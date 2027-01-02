import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_moves";

import {
  agentPauseCopy,
  type AgentInstancePayload,
  type AgentMove,
} from "@/systems/agent/companion-view";

import {
  agentMoveOwnerName,
  agentMoveOtherSide,
  agentMovePlace,
  type AgentMovePlace,
} from "./agent-move-place";
import { agentMoveConnectNames } from "./agent-move-plan";

export type AgentMoveAction = "show" | "open" | "retry" | "restore";

/** One sentence and one action for a place, in the row that takes the place of the composer. */
export interface AgentMoveRowView {
  place: AgentMovePlace;
  title: string;
  line?: string;
  action: AgentMoveAction | null;
  tone: "busy" | "attention" | "neutral";
}

/** The name of the agent in the sentences of its move. */
export function agentMoveSubjectName(
  instance: Pick<AgentInstancePayload, "label" | "agent_name">
): string {
  return instance.label || instance.agent_name;
}

interface RowInput {
  move: AgentMove;
  agent: string;
  locale: Locale;
}

/** What a moved copy can say when its move record cannot be read: the instance names the place. */
export function agentMovedAwayRow(agent: string, target: string, locale: Locale): AgentMoveRowView {
  return {
    place: "moved",
    title: target
      ? m.agent_moves_moved({ agent, target }, { locale })
      : m.agent_moves_elsewhere_unknown({ agent }, { locale }),
    action: target ? "open" : null,
    tone: "neutral",
  };
}

/** A held agent whose move record cannot be read: its pause reason still says what happens. */
export function agentHeldRow(instance: AgentInstancePayload, locale: Locale): AgentMoveRowView {
  return {
    place: instance.pause_reason === "arriving" ? "arriving" : "moving",
    title: agentPauseCopy(instance, locale),
    action: null,
    tone: "busy",
  };
}

function elsewhereTitle(agent: string, place: string | null, locale: Locale): string {
  return place
    ? m.agent_moves_elsewhere({ agent, place }, { locale })
    : m.agent_moves_elsewhere_unknown({ agent }, { locale });
}

const ROWS: Readonly<
  Record<
    Exclude<AgentMovePlace, "here" | "failed">,
    (input: RowInput) => Omit<AgentMoveRowView, "place">
  >
> = {
  moving: ({ move, agent, locale }) => ({
    title: m.agent_moves_moving_row({ agent, target: move.target.computer_name }, { locale }),
    action: "show",
    tone: "busy",
  }),
  canceling: ({ agent, locale }) => ({
    title: m.agent_moves_canceling({ agent }, { locale }),
    action: "show",
    tone: "busy",
  }),
  confirmed: ({ move, agent, locale }) => ({
    title: m.agent_moves_moving_row({ agent, target: move.target.computer_name }, { locale }),
    action: "show",
    tone: "busy",
  }),
  "no-answer": ({ move, agent, locale }) => ({
    title: m.agent_moves_stopped({ agent }, { locale }),
    line: m.agent_moves_no_answer({ target: move.target.computer_name }, { locale }),
    action: "retry",
    tone: "attention",
  }),
  moved: ({ move, agent, locale }) => {
    const names = agentMoveConnectNames(move, locale);
    return {
      title: m.agent_moves_moved({ agent, target: move.target.computer_name }, { locale }),
      line: names ? m.agent_moves_connect_there({ names }, { locale }) : undefined,
      action: "open",
      tone: "neutral",
    };
  },
  lost: ({ move, agent, locale }) => ({
    title: m.agent_moves_moved({ agent, target: move.target.computer_name }, { locale }),
    line: m.agent_moves_left_account({ target: move.target.computer_name }, { locale }),
    action: "restore",
    tone: "attention",
  }),
  arriving: ({ move, agent, locale }) => ({
    title: m.agent_moves_arriving({ agent, source: move.source.computer_name }, { locale }),
    line: m.agent_moves_arriving_line({ source: move.source.computer_name }, { locale }),
    action: null,
    tone: "busy",
  }),
  prepared: ({ move, agent, locale }) => ({
    title: m.agent_moves_stopped_here({ agent }, { locale }),
    line: m.agent_moves_copy_arrived({ source: move.source.computer_name }, { locale }),
    action: "restore",
    tone: "attention",
  }),
  restoring: ({ agent, locale }) => ({
    title: m.agent_moves_starts_here({ agent }, { locale }),
    action: null,
    tone: "busy",
  }),
  elsewhere: ({ move, agent, locale }) => ({
    title: elsewhereTitle(agent, agentMoveOwnerName(move), locale),
    action: move.owner_computer_id ? "open" : null,
    tone: "neutral",
  }),
};

/** The row of a move that holds the agent, or null when the agent works on this computer. */
export function agentMoveRow(
  move: AgentMove,
  agent: string,
  locale: Locale
): AgentMoveRowView | null {
  const place = agentMovePlace(move);
  if (place === "here" || place === "failed") return null;
  return { place, ...ROWS[place]({ move, agent, locale }) };
}

export function agentMoveActionLabel(action: AgentMoveAction, locale: Locale): string {
  switch (action) {
    case "show":
      return m.agent_moves_show({}, { locale });
    case "open":
      return m.agent_moves_open_there({}, { locale });
    case "retry":
      return m.agent_moves_try_again({}, { locale });
    case "restore":
      return m.agent_moves_restore({}, { locale });
  }
}

/** The badge and the sentence of a copy that starts no work, for the panel. */
export interface AgentMoveNotice {
  badge: string;
  title: string;
  body: string;
  tone: "neutral" | "warning";
  /** The copy waits for the other computer, so the panel explains why it stopped. */
  help: string | null;
}

/** Until the other computer answers, or the person restores the copy, nothing works here. */
const STOPPED: ReadonlySet<AgentMovePlace> = new Set(["no-answer", "prepared"]);
const AWAY: ReadonlySet<AgentMovePlace> = new Set(["moved", "lost", "elsewhere"]);

export function agentMoveNotice(
  row: Pick<AgentMoveRowView, "place" | "title">,
  agent: string,
  locale: Locale
): AgentMoveNotice {
  if (AWAY.has(row.place)) {
    return {
      badge: m.agent_moves_badge_moved({}, { locale }),
      title: row.title,
      body: m.agent_moves_panel_moved({}, { locale }),
      tone: "neutral",
      help: null,
    };
  }
  if (STOPPED.has(row.place)) {
    return {
      badge: m.agent_moves_badge_stopped({}, { locale }),
      title: row.title,
      body: m.agent_moves_panel_stopped({ agent }, { locale }),
      tone: "warning",
      help: m.agent_moves_help({ agent }, { locale }),
    };
  }
  return {
    badge: m.agent_moves_badge_moving({}, { locale }),
    title: row.title,
    body: m.agent_moves_panel_moving({}, { locale }),
    tone: "neutral",
    help: null,
  };
}

/**
 * The sentence of a refusal or an ended move. The daemon's sentences for these codes speak about
 * sessions, and they do not name the computer. Null leaves the text of the daemon.
 */
export function agentMoveReason(code: string, target: string, locale: Locale): string | null {
  switch (code) {
    case "move_target_unavailable":
      return m.agent_moves_reason_unavailable({ target }, { locale });
    case "move_timeout":
      return m.agent_moves_reason_timeout({ target }, { locale });
    case "move_unsupported_version":
      return m.agent_moves_refuse_version({ target }, { locale });
    case "move_requires_pro":
      return m.agent_moves_refuse_pro({}, { locale });
    case "move_requires_linked_computer":
      return m.agent_moves_refuse_link({}, { locale });
    case "move_discarded_event_secret":
      return m.agent_moves_reason_discard_secret({}, { locale });
    case "move_blocked":
      return m.agent_moves_reason_blocked({}, { locale });
    case "move_in_progress":
      return m.agent_moves_reason_progress({}, { locale });
    case "move_committed":
      return m.agent_moves_reason_confirmed({}, { locale });
    default:
      return null;
  }
}

/** Why the move failed, for a record that ended before its confirmation. */
export function agentMoveFailure(move: AgentMove, locale: Locale): string {
  const target = agentMoveOtherSide(move).computer_name;
  return (
    agentMoveReason(move.error_code ?? "", target, locale) ??
    m.agent_moves_reason_other({}, { locale })
  );
}
