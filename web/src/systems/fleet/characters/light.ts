/** The cyan light of an always-on agent. Only always-on agents have one. */
import type { AgentLight } from "@compozy/ui/agent-bodies";

import type { FleetSession } from "../contract";

/** The light of a session. Without a connection, or while the agent is paused, it is off. */
export function lightOf(
  { alwaysOn }: Pick<FleetSession, "alwaysOn">,
  online = true
): AgentLight | undefined {
  if (!alwaysOn) return undefined;
  if (!online || alwaysOn.pausedReason) return "off";
  return alwaysOn.checking ? "pulse" : "on";
}
