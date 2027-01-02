import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_moves";

import type { ComputerId } from "@/lib/computer-scope";

import type {
  AgentInstancePayload,
  AgentInstancesResponse,
  AgentInstanceWirePayload,
  AgentMove,
  AgentMoveRequest,
} from "../types";
import { instancePath, request, type AgentInstanceRef } from "./agent-instance-api";

/** Each route answers on the computer that the caller names: a move has one record on each side. */
function movePath(moveId: string, suffix = "") {
  return `/api/agent-instance-moves/${encodeURIComponent(moveId)}${suffix}`;
}

/** Reads what a move to one computer takes and what blocks it. It changes nothing. */
export function preflightAgentMove(
  ref: AgentInstanceRef,
  body: AgentMoveRequest,
  computerId?: ComputerId,
  signal?: AbortSignal
) {
  return request<AgentMove>(instancePath(ref, "/computer-move/preflight"), {
    method: "POST",
    body,
    signal,
    fallback: m.agent_moves_api_plan({}, { locale: getLocale() }),
    computerId,
  });
}

/** Starts the move. The same call to the same computer also asks that computer again. */
export function startAgentMove(
  ref: AgentInstanceRef,
  body: AgentMoveRequest,
  computerId?: ComputerId
) {
  return request<AgentMove>(instancePath(ref, "/computer-move"), {
    method: "POST",
    body,
    fallback: m.agent_moves_api_start({}, { locale: getLocale() }),
    computerId,
  });
}

export function fetchAgentMove(moveId: string, computerId?: ComputerId, signal?: AbortSignal) {
  return request<AgentMove>(movePath(moveId), {
    signal,
    fallback: m.agent_moves_api_read({}, { locale: getLocale() }),
    computerId,
  });
}

export function cancelAgentMove(moveId: string, computerId?: ComputerId) {
  return request<AgentMove>(movePath(moveId, "/cancel"), {
    method: "POST",
    fallback: m.agent_moves_api_cancel({}, { locale: getLocale() }),
    computerId,
  });
}

/** Gives the agent back to the copy on `computerId`. The account refuses it after a later move. */
export function restoreAgentMove(moveId: string, computerId?: ComputerId) {
  return request<AgentMove>(movePath(moveId, "/restore-here"), {
    method: "POST",
    fallback: m.agent_moves_api_restore({}, { locale: getLocale() }),
    computerId,
  });
}

/**
 * One instance by its ID, also when it is archived: the list omits an agent that moved away. A read
 * of all profiles names the owner of the row.
 */
export async function fetchAgentInstance(
  id: string,
  computerId?: ComputerId,
  signal?: AbortSignal
): Promise<AgentInstancePayload> {
  const { instance } = await request<{ instance: AgentInstancePayload }>(
    `/api/agent-instances/${encodeURIComponent(id)}?all_profiles=true`,
    { signal, fallback: m.agent_moves_api_agent({}, { locale: getLocale() }), computerId }
  );
  return instance;
}

/** The archived instances of one agent in one project. A moved one names its new computer. */
export async function fetchArchivedAgentInstances(
  { agent, profile, workspace }: { agent: string; profile: string; workspace: string },
  signal?: AbortSignal
): Promise<AgentInstanceWirePayload[]> {
  const query = new URLSearchParams({ state: "archived", agent, profile, workspace, limit: "100" });
  const { instances } = await request<AgentInstancesResponse>(`/api/agent-instances?${query}`, {
    signal,
    fallback: m.agent_moves_api_agent({}, { locale: getLocale() }),
  });
  return instances;
}
