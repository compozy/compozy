import { openSwarmPanel, sessionRightRegionStore } from "@/systems/session-panels/right-region";

import { requestSessionReviewChanges } from "./use-session-review-panel-state";
import type { AgentMoveBlockerPlace } from "../lib/agent-move-blockers";

/** Shows the panel of a session that ends a blocker. The session itself opens separately. */
export function openAgentMovePanel(
  place: Extract<AgentMoveBlockerPlace, { kind: "session" }>
): void {
  switch (place.panel) {
    case "companion":
      sessionRightRegionStore.trigger.opened({ sessionId: place.sessionId, kind: "companion" });
      return;
    case "review":
      requestSessionReviewChanges(place.sessionId);
      return;
    case "swarm":
      openSwarmPanel(place.sessionId);
      return;
    default:
  }
}
