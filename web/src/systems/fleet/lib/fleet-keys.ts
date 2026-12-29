/**
 * The ids of the map. Two computers can have a session with the same id, so an id of another
 * computer starts with the id of that computer. The stage looks for these ids with CSS selectors,
 * so they have no control characters.
 */
import { isRemoteComputerId, LOCAL_COMPUTER_ID, normalizeComputerId } from "@/lib/computer-scope";
import type { ComputerId } from "@/lib/computer-scope";

const SEPARATOR = "/";
const AGENT = "agent:";

/** What an id of the map stands for. An always-on agent without a session has no session id. */
export type FleetRef =
  | { kind: "session"; computerId: ComputerId; sessionId: string }
  | { kind: "agent"; computerId: ComputerId; instanceId: string };

function keyOn(computerId: string, id: string): string {
  const owner = normalizeComputerId(computerId);
  return isRemoteComputerId(owner) ? `${owner}${SEPARATOR}${id}` : id;
}

export function fleetSessionKey(computerId: string, sessionId: string): string {
  return keyOn(computerId, sessionId);
}

export function fleetAgentKey(computerId: string, instanceId: string): string {
  return keyOn(computerId, `${AGENT}${instanceId}`);
}

/** The computer and the session or agent behind `FleetSession.id`. */
export function parseFleetKey(key: string): FleetRef {
  const end = key.indexOf(SEPARATOR);
  const computerId = end < 0 ? LOCAL_COMPUTER_ID : key.slice(0, end);
  const id = end < 0 ? key : key.slice(end + SEPARATOR.length);
  return id.startsWith(AGENT)
    ? { kind: "agent", computerId, instanceId: id.slice(AGENT.length) }
    : { kind: "session", computerId, sessionId: id };
}
