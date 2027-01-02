import { createStore } from "@xstate/store";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import type { AgentPausedThere } from "./use-agent-move-open-there";

interface AgentMoveDialogSubject {
  instanceId: string;
  computerId: ComputerId;
}

export type AgentMoveDialogTarget =
  | (AgentMoveDialogSubject & { kind: "move" | "restore" })
  /** **Open there** found the agent paused on the other computer, without a conversation. */
  | (AgentMoveDialogSubject & { kind: "paused"; there: AgentPausedThere });

/**
 * Which agent has its move dialog open. The menu of the session and the row above the composer
 * both open it, and the focused window of that agent shows it. The move itself is not here: the
 * daemon owns it, so a closed dialog opens again on the same step.
 */
export const agentMoveDialogStore = createStore({
  context: { target: null as AgentMoveDialogTarget | null },
  on: {
    opened: (_context, event: { target: AgentMoveDialogTarget }) => ({ target: event.target }),
    closed: () => ({ target: null }),
  },
});

export function requestAgentMoveDialog(
  kind: "move" | "restore",
  instanceId: string,
  computerId?: ComputerId
): void {
  agentMoveDialogStore.trigger.opened({
    target: { kind, instanceId, computerId: normalizeComputerId(computerId) },
  });
}

/** Takes the place of the move dialog after **Open there**, so it also works for a closed one. */
export function requestAgentPausedDialog(
  instanceId: string,
  there: AgentPausedThere,
  computerId?: ComputerId
): void {
  agentMoveDialogStore.trigger.opened({
    target: { kind: "paused", instanceId, computerId: normalizeComputerId(computerId), there },
  });
}

export function closeAgentMoveDialog(): void {
  agentMoveDialogStore.trigger.closed();
}
