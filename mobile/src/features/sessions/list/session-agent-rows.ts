import {
  alwaysOnAvatarState,
  alwaysOnLine,
  alwaysOnRowSummary,
  computerReadsAlwaysOnShelf,
  type AlwaysOnRowSummary,
} from "@compozy/client-core/always-on";
import type { AgentAvatarState } from "@compozy/client-core/identity";
import type { Locale } from "@compozy/i18n";

import type { SessionSummary } from "@/data/sessions";

import { alwaysOnLineText } from "../always-on-words";
import {
  sessionState,
  sessionStatus,
  type SessionSignal,
  type SessionState,
} from "../session-status";
import type { ComputerSessions } from "./session-list-model";

export interface AgentRowSummary extends AlwaysOnRowSummary {
  /** The status line in words. */
  text: string;
}

/** What the row says about its always-on agent. Null for a session of any other kind. */
export function agentSummary(
  session: SessionSummary,
  now: Date,
  locale: Locale
): AgentRowSummary | null {
  const { instance_summary: instance } = session;
  if (!instance) return null;
  const summary = alwaysOnRowSummary(session, instance, now);
  return { ...summary, text: alwaysOnLineText(summary.line, locale) };
}

/**
 * The state of an always-on agent. A paused agent keeps its paused face, but what waits for the user
 * waits all the same.
 */
function agentState(
  avatar: AgentAvatarState,
  line: Pick<AlwaysOnRowSummary["line"], "id">
): SessionState {
  let state = avatar;
  if (avatar === "paused") {
    if (line.id === "needs-you" || line.id === "skill-reviews") state = "needs-you";
    if (line.id === "failed-checks") state = "failed";
  }
  switch (state) {
    case "needs-you":
      return { glyph: "attention", tone: "warning", needsYou: true };
    case "failed":
      return { glyph: "failed", tone: "destructive", needsYou: true };
    case "working":
      return { glyph: "running", tone: "success", needsYou: false };
    default:
      return { glyph: "idle", tone: "muted", needsYou: false };
  }
}

/**
 * The state of a row, without words. An always-on agent also counts its proposals, its reviews, and
 * its failed checks, which the badge of its main session does not.
 */
export function rowState(session: SessionSummary): SessionState {
  const { instance_summary: instance } = session;
  if (!instance) return sessionState(session);
  return agentState(alwaysOnAvatarState(session, instance), alwaysOnLine(session, instance));
}

/** The state of a row, in words. */
export const rowSignal = (
  session: SessionSummary,
  agent: AgentRowSummary | null,
  locale: Locale
): SessionSignal =>
  agent
    ? { ...agentState(agent.avatarState, agent.line), label: agent.text }
    : sessionStatus(session, locale);

/** The width of one agent in the strip, and the space around the agents, as the strip draws them. */
const TILE_WIDTH = 72;
const TILE_GAP = 4;
const STRIP_PADDING = 10;

/**
 * The width of each agent in the strip. When the agents do not fit, half of one shows at the edge,
 * so the user sees that the strip scrolls.
 */
export function stripTileWidth(count: number, stripWidth: number): number {
  const room = stripWidth - STRIP_PADDING;
  const step = TILE_WIDTH + TILE_GAP;
  if (count * step - TILE_GAP + STRIP_PADDING <= room) return TILE_WIDTH;
  const whole = Math.max(1, Math.floor(room / step - 0.5));
  return Math.max(TILE_WIDTH, room / (whole + 0.5) - TILE_GAP);
}

/** The computer tells its always-on agents apart. One with an earlier release does not. */
export const listsAgents = ({ computer }: ComputerSessions): boolean =>
  computerReadsAlwaysOnShelf(computer.computer.version);
