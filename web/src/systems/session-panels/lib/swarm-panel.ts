import { sessionRightRegionStore } from "../stores/right-region-store";

/** The panel that the Swarm extension declares, as the daemon names it. */
export const SWARM_PANEL_ID = "ext.swarm.swarm";

/** Shows the Swarm panel beside the session that leads the team. */
export function openSwarmPanel(sessionId: string): void {
  sessionRightRegionStore.trigger.opened({ sessionId, kind: "extension", panel: SWARM_PANEL_ID });
}
