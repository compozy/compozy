/** The cyan light of an always-on agent. Only always-on agents have one. */
import type { FleetSession } from "../contract";

/** `on`: the agent is on. `pulse`: its heartbeat runs. `off`: it is paused, and it is dim. */
export type AgentLight = "on" | "pulse" | "off";

/** The light of a session. Without a connection, or while the agent is paused, it is off. */
export function lightOf(
  { alwaysOn }: Pick<FleetSession, "alwaysOn">,
  online = true
): AgentLight | undefined {
  if (!alwaysOn) return undefined;
  if (!online || alwaysOn.pausedReason) return "off";
  return alwaysOn.checking ? "pulse" : "on";
}
