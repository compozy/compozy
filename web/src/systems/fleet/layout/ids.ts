/** Seat ids. A session keeps one seat id for its whole life, so a view can use it as a key. */
import type { FleetSession } from "../contract";

/** `team`: everyone below one leader. `rest`: the agents of a computer that do nothing now. */
export type GroupKind = "done" | "more" | "team" | "rest";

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

/** Everyone below a leader, on a map that shows teams. */
export function teamGroupId(ownerId: string): string {
  return `${GROUP}team:${ownerId}`;
}

/** The sessions on one computer of a leader that is not there. Each computer has its own crew. */
export function crewGroupId(leaderId: string, computerId: string): string {
  return teamGroupId(`${leaderId}@${computerId}`);
}

/** The agents at rest of a place. */
export function restGroupId(ownerId: string): string {
  return `${GROUP}rest:${ownerId}`;
}

const KINDS: readonly GroupKind[] = ["done", "more", "team", "rest"];

export function groupKindOf(id: string): GroupKind | null {
  return KINDS.find(kind => id.startsWith(`${GROUP}${kind}:`)) ?? null;
}
