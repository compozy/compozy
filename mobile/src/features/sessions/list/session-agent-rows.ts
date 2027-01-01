import {
  alwaysOnAvatarState,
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

function agentState(state: AgentAvatarState): SessionState {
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
  return instance ? agentState(alwaysOnAvatarState(session, instance)) : sessionState(session);
}

/** The state of a row, in words. */
export const rowSignal = (
  session: SessionSummary,
  agent: AgentRowSummary | null,
  locale: Locale
): SessionSignal =>
  agent ? { ...agentState(agent.avatarState), label: agent.text } : sessionStatus(session, locale);

/** The computer tells its always-on agents apart. One with an earlier release does not. */
export const listsAgents = ({ computer }: ComputerSessions): boolean =>
  computerReadsAlwaysOnShelf(computer.computer.version);
