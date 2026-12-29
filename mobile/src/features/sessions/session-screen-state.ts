import {
  interactionBlocksAgent,
  pendingInteractions,
  type PendingInteraction,
  type PermissionRequest,
} from "@compozy/client-core";

import type { OpenSessionView } from "./open-session-view";
import type { SessionScreenState } from "./session-screen";

export interface SessionScreenModel {
  state: SessionScreenState;
  interactions: PendingInteraction[];
  permissions: PermissionRequest[];
}

/** Maps the open session to what its screen shows (US-013). */
export function sessionScreenModel(session: OpenSessionView): SessionScreenModel {
  const { stream, summary, outgoing, loadingOlder, permissions } = session;
  const nothing = { interactions: [], permissions: [] };
  if (stream.availability.kind === "gone") return { state: { status: "gone" }, ...nothing };
  if (stream.availability.kind === "moved") {
    const { computerName: movedTo } = stream.availability;
    return { state: { status: "moved", computerName: movedTo }, ...nothing };
  }
  if (session.status !== "ready") return { state: { status: session.status }, ...nothing };

  const turnRunning = summary?.turn_running ?? false;
  const interactions = summary ? pendingInteractions(summary) : [];
  return {
    state: {
      status: "ready",
      outgoing: outgoing.map(prompt =>
        prompt.missingWorktreeId && prompt.missingWorktreeId === summary?.worktree_id
          ? { ...prompt, awaitingRepair: true }
          : prompt
      ),
      // A stopped session has no stream, and that is not a lost connection.
      connection: summary?.state === "stopped" ? "live" : stream.connection,
      loadingOlder,
      working: turnRunning && !interactions.some(interactionBlocksAgent),
    },
    interactions,
    permissions,
  };
}
