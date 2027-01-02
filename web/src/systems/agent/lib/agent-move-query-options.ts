import { queryOptions, type QueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import {
  fetchAgentInstance,
  fetchAgentMove,
  fetchArchivedAgentInstances,
  preflightAgentMove,
} from "../adapters/agent-move-api";
import type { AgentInstanceRef } from "../adapters/agent-instance-api";
import type { AgentMove } from "../types";
import { agentKeys } from "./query-keys";

/** A move that no longer changes by itself. */
const SETTLED_PHASES: ReadonlySet<string> = new Set([
  "completed",
  "canceled",
  "failed",
  "superseded",
]);

const RUNNING_POLL_MS = 1_000;
/** The other computer does not answer, so the source asks it again less often. */
const WAITING_POLL_MS = 5_000;

export function agentMoveSettled(move: Pick<AgentMove, "phase"> | undefined): boolean {
  return move !== undefined && SETTLED_PHASES.has(move.phase);
}

function pollInterval(move: AgentMove | undefined): number | false {
  if (agentMoveSettled(move)) return false;
  return move?.can_retry || move?.role === "target" ? WAITING_POLL_MS : RUNNING_POLL_MS;
}

function movesKey(computerId?: ComputerId) {
  return [...agentKeys.forComputer(computerId).all, "moves"] as const;
}

/**
 * The record of a move on one computer. The daemon owns it, so a reload, a closed dialog and a
 * second window read the same state.
 */
export function agentMoveOptions(moveId: string, computerId?: ComputerId) {
  return queryOptions({
    queryKey: [...movesKey(computerId), moveId] as const,
    queryFn: ({ signal }) => fetchAgentMove(moveId, computerId, signal),
    enabled: moveId !== "",
    retry: 1,
    staleTime: 1_000,
    refetchInterval: query => pollInterval(query.state.data),
  });
}

/** The plan for one computer. Each open and each **Check again** reads it again. */
export function agentMovePlanOptions(
  ref: AgentInstanceRef,
  targetComputerId: string,
  computerId?: ComputerId,
  enabled = true
) {
  return queryOptions({
    queryKey: [...movesKey(computerId), "plan", ref.id, targetComputerId] as const,
    queryFn: ({ signal }) =>
      preflightAgentMove(ref, { target_computer_id: targetComputerId }, computerId, signal),
    enabled: enabled && targetComputerId !== "",
    retry: false,
    staleTime: 0,
    gcTime: 0,
  });
}

/** One instance by its ID, for a session whose agent is not in the list of live agents. */
export function agentInstanceOptions(id: string, computerId?: ComputerId, enabled = true) {
  return queryOptions({
    queryKey: [...agentKeys.forComputer(computerId).instances(), id, "detail"] as const,
    queryFn: ({ signal }) => fetchAgentInstance(id, computerId, signal),
    enabled: enabled && id !== "",
    retry: false,
    staleTime: 30_000,
  });
}

/** The archived instances of an agent in one project, for the editors of an agent that moved. */
export function archivedAgentInstancesOptions(
  place: { agent: string; profile: string; workspace: string },
  enabled = true
) {
  return queryOptions({
    queryKey: [
      ...agentKeys.instances(),
      "archived",
      place.profile,
      place.workspace,
      place.agent,
    ] as const,
    queryFn: ({ signal }) => fetchArchivedAgentInstances(place, signal),
    enabled,
    retry: false,
    staleTime: 30_000,
  });
}

/** A move changed where the agent is: its records, its instance and the lists are read again. */
export function invalidateAgentMove(queryClient: QueryClient, computerId?: ComputerId) {
  const keys = agentKeys.forComputer(computerId);
  return Promise.all([
    queryClient.invalidateQueries({ queryKey: movesKey(computerId) }),
    queryClient.invalidateQueries({ queryKey: keys.instances() }),
  ]).then(() => undefined);
}
