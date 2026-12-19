import * as m from "@compozy/i18n/messages/composer_states";
import type { AgentPayload } from "@/systems/agent";

import type { SessionPayload } from "../types";
import { isUserControllableSession } from "./session-running";

/** Shown when a composer switch fails without a daemon message. */
export const SESSION_COMPOSER_SWITCH_FAILED = m.composer_states_couldnt_start_the_new_session();

/** A refusal after the commit: the new session exists, so the toast offers to open it. */
export const SESSION_COMPOSER_SWITCH_COMMITTED =
  m.composer_states_the_new_session_was_already_created();

/** The refusal toast's action, worded like the Continue dialog's. */
export const SESSION_COMPOSER_SWITCH_OPEN_CHILD = m.composer_states_open_new_session();

/** Shown when opening the created session fails without a message. */
export const SESSION_COMPOSER_SWITCH_OPEN_CHILD_FAILED =
  m.composer_states_couldnt_open_the_new_session();

/** A chosen agent the composer can't switch to right now: the send waits, it never reaches this agent. */
export const SESSION_COMPOSER_SWITCH_UNAVAILABLE =
  m.composer_states_cant_switch_agents_right_now_try_again_or();

/** The note while a chosen switch can't start. */
export const SESSION_COMPOSER_SWITCH_HELD = m.composer_states_agent_switch_unavailable();

/** The continue request carries text only, so files stay in the composer. */
export const SESSION_COMPOSER_SWITCH_ATTACHMENTS_REFUSED =
  m.composer_states_files_cant_go_to_another_agent_yet_send();

/**
 * The composer offers another agent where Continue does: a live user session on this computer.
 * An always-on main rotates on its own and keeps its agent. `alwaysOnMain` is null while that is
 * unknown, and the picker waits: a main is a user session too.
 */
export function sessionComposerAgentSwitchOffered(
  session: SessionPayload,
  { alwaysOnMain }: { alwaysOnMain: boolean | null }
): boolean {
  return (
    alwaysOnMain === false &&
    !session.replaced_by_session_id &&
    isUserControllableSession(session) &&
    session.archived_at === null
  );
}

/**
 * The agents the composer lists: on-demand agents, plus the session's own agent so the picker
 * always shows who answers now. Always-on agents run as their own instances, never as a switch.
 */
export function sessionComposerSwitchAgents(
  agents: readonly AgentPayload[],
  currentAgentName: string
): AgentPayload[] {
  const current = currentAgentName.trim();
  return agents.filter(agent => agent.kind !== "always_on" || agent.name === current);
}

/**
 * The agent a pending switch targets, or null when the composer sends to this session. Choosing
 * the session's own agent again clears the switch.
 */
export function sessionComposerSwitchTarget(
  chosen: { sessionId: string; agentName: string } | null,
  session: Pick<SessionPayload, "id" | "agent_name">
): string | null {
  if (!chosen || chosen.sessionId !== session.id) return null;
  const target = chosen.agentName.trim();
  return target && target !== session.agent_name.trim() ? target : null;
}
