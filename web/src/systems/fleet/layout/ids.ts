/** Seat ids. A session keeps one seat id for its whole life, so a view can use it as a key. */
import type { FleetSession } from "../contract";

export type GroupKind = "done" | "more";

const SEAT = "seat:";
const GROUP = "group:";

export function seatId(sessionId: string): string {
  return `${SEAT}${sessionId}`;
}

/**
 * The id behind the seat of a session. An always-on agent keeps its home when it gets another
 * session, so its seat has the id of the agent.
 */
export function ownerIdOf({ id, alwaysOn }: Pick<FleetSession, "id" | "alwaysOn">): string {
  return alwaysOn?.agentId ?? id;
}

/** The owner behind the seat of a session or of a home. */
export function seatOwnerOf(id: string): string {
  return id.startsWith(SEAT) ? id.slice(SEAT.length) : id;
}

/** The group of finished sessions. `ownerId` is the leader's session id, or a pool's family id. */
export function doneGroupId(ownerId: string): string {
  return `${GROUP}done:${ownerId}`;
}

/** The group of sessions above the limit. */
export function moreGroupId(ownerId: string): string {
  return `${GROUP}more:${ownerId}`;
}

export function groupKindOf(id: string): GroupKind | null {
  if (id.startsWith(`${GROUP}done:`)) return "done";
  if (id.startsWith(`${GROUP}more:`)) return "more";
  return null;
}
