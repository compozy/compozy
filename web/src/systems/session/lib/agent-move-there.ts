import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_moves";

import { AgentInstanceApiError, type AgentInstancePayload } from "@/systems/agent";

import { agentMoveErrorCode, agentMoveErrorText } from "./agent-move-error";

/** The other computer publishes the main session a moment after the agent starts. */
const WAIT_MS = 1_000;
const WAIT_TRIES = 15;

const STARTING_CODE = "agent_instance_starting";

/** The bridge codes of a computer that did not take or did not answer the request. */
const UNREACHABLE_CODES: ReadonlySet<string> = new Set([
  "computer_offline",
  "computer_unavailable",
  "computer_request_failed",
]);

interface AgentThereCalls {
  /** Reads the agent on the computer that has it now. */
  read: () => Promise<AgentInstancePayload>;
  /** Creates the main session of an agent that is not paused. */
  ensureMain: (instance: AgentInstancePayload) => Promise<AgentInstancePayload>;
}

async function askForMain({ read, ensureMain }: AgentThereCalls): Promise<string> {
  const instance = await read();
  if (instance.main_session_id || instance.state === "starting") return instance.main_session_id;
  try {
    return (await ensureMain(instance)).main_session_id;
  } catch (error) {
    if (agentMoveErrorCode(error) === STARTING_CODE) return "";
    throw error;
  }
}

/** The ID of the main session of a running agent. It waits while the other computer starts it. */
export async function startedMainSession(
  calls: AgentThereCalls,
  tries = WAIT_TRIES
): Promise<string> {
  const sessionId = await askForMain(calls);
  if (sessionId) return sessionId;
  if (tries <= 1) {
    throw new AgentInstanceApiError("The main session did not start.", 504, "move_timeout");
  }
  await new Promise(resolve => setTimeout(resolve, WAIT_MS));
  return startedMainSession(calls, tries - 1);
}

/** Why the agent did not open on `target`, or null when no call failed. */
export function agentThereErrorText(error: unknown, target: string, locale: Locale): string | null {
  const code = agentMoveErrorCode(error);
  if (UNREACHABLE_CODES.has(code)) return m.agent_moves_refuse_offline({ target }, { locale });
  if (code === "computer_response_timeout") {
    return m.agent_moves_reason_timeout({ target }, { locale });
  }
  if (code === "remote_scope_denied") {
    return m.agent_moves_paused_there_locked({ target }, { locale });
  }
  return agentMoveErrorText(error, target, locale);
}
