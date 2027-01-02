import { createStore } from "@xstate/store";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

export interface AgentMoveDialogTarget {
  kind: "move" | "restore";
  instanceId: string;
  computerId: ComputerId;
}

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
  kind: AgentMoveDialogTarget["kind"],
  instanceId: string,
  computerId?: ComputerId
): void {
  agentMoveDialogStore.trigger.opened({
    target: { kind, instanceId, computerId: normalizeComputerId(computerId) },
  });
}

export function closeAgentMoveDialog(): void {
  agentMoveDialogStore.trigger.closed();
}
