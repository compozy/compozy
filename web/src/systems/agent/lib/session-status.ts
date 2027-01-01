import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";

import { sessionSignal, type SessionPayload } from "@/systems/session";

export function isAgentSessionFailure(session: SessionPayload): boolean {
  return (
    session.state === "stopped" &&
    (Boolean(session.failure) ||
      session.stop_reason === "agent_crashed" ||
      session.stop_reason === "error")
  );
}

/** True for finished work. A session that a restart released is Idle or Interrupted instead. */
export function isAgentSessionDone(session: SessionPayload): boolean {
  if (isAgentSessionFailure(session)) return false;
  // A daemon that sends no badge has only the state.
  const status = session.badge || session.state;
  return status === "stopped" || status === "done";
}

export interface AgentWorkStatus {
  detail: string;
  tone: "neutral" | "success" | "destructive";
}

/** What the agent page says about one piece of work. */
export function agentWorkStatus(session: SessionPayload, locale: Locale): AgentWorkStatus {
  if (isAgentSessionFailure(session))
    return { detail: m.agent_didnt_finish({}, { locale }), tone: "destructive" };
  if (isAgentSessionDone(session))
    return { detail: m.agent_finished({}, { locale }), tone: "success" };
  if (!session.badge || session.badge === "running")
    return { detail: m.agent_still_going({}, { locale }), tone: "neutral" };
  const signal = sessionSignal(session, locale);
  return {
    detail: signal.displayLabel,
    tone: signal.tone === "destructive" ? "destructive" : "neutral",
  };
}
