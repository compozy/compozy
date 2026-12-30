/**
 * The rooms of the map. The map shows one place for each team. A room shows the inside of one team,
 * all finished work of a computer, or its agents at rest. A room is a smaller snapshot, so the
 * same layout and the same stage draw it.
 */
import type { FleetSession, FleetSessionState, FleetSnapshot } from "../contract";
import { childrenOf, sessionById, sessionsOn } from "./selectors";

export type MapRoom =
  | { kind: "team"; sessionId: string }
  | { kind: "finished"; computerId: string }
  | { kind: "resting"; computerId: string };

const LIVE: ReadonlySet<FleetSessionState> = new Set(["working", "needs_you", "waiting", "failed"]);

export const isLiveState = (state: FleetSessionState): boolean => LIVE.has(state);

/** Work that keeps its own place on the map. */
export const isLiveSession = ({ state, recent, alwaysOn }: FleetSession): boolean =>
  isLiveState(state) || Boolean(recent || alwaysOn?.checking);

export const roomKey = (room: MapRoom | null): string =>
  room === null ? "map" : room.kind === "team" ? room.sessionId : `${room.kind}:${room.computerId}`;

/** A session and everyone below it, on every computer. */
export function teamOf(snapshot: FleetSnapshot, sessionId: string): readonly FleetSession[] {
  const root = sessionById(snapshot, sessionId);
  if (!root) return [];
  const team = [root];
  const seen = new Set([root.id]);
  for (const session of team) {
    for (const child of childrenOf(snapshot, session.id)) {
      if (seen.has(child.id)) continue;
      seen.add(child.id);
      team.push(child);
    }
  }
  return team;
}

/** A session that nobody on its own computer leads. An always-on agent has its own home. */
function isRoot(snapshot: FleetSnapshot, { parentId, computerId, alwaysOn }: FleetSession) {
  if (alwaysOn || parentId === null) return true;
  return sessionById(snapshot, parentId)?.computerId !== computerId;
}

/** The part of a team that stands on the computer of its leader. */
const teamHere = (snapshot: FleetSnapshot, root: FleetSession) =>
  teamOf(snapshot, root.id).filter(
    session => session === root || (session.computerId === root.computerId && !session.alwaysOn)
  );

/** The teams of a computer where no session does anything now: agents at rest, or finished work. */
function quietOn(
  snapshot: FleetSnapshot,
  { kind, computerId }: Exclude<MapRoom, { kind: "team" }>
) {
  return sessionsOn(snapshot, computerId).flatMap(session => {
    const isKind = Boolean(session.alwaysOn) === (kind === "resting");
    if (!isKind || !isRoot(snapshot, session)) return [];
    const team = teamHere(snapshot, session);
    return team.some(isLiveSession) ? [] : team;
  });
}

/** The rooms above a room, the outer one first. Quiet work stands in the room of its group. */
export function roomsAbove(snapshot: FleetSnapshot, room: MapRoom): readonly MapRoom[] {
  if (room.kind !== "team") return [];
  const above: MapRoom[] = [];
  const seen = new Set([room.sessionId]);
  let top = sessionById(snapshot, room.sessionId);
  while (top?.parentId && !seen.has(top.parentId)) {
    const leader = sessionById(snapshot, top.parentId);
    if (!leader) break;
    seen.add(leader.id);
    above.unshift({ kind: "team", sessionId: leader.id });
    top = leader;
  }
  if (!top) return above;
  const { computerId } = top;
  if (teamHere(snapshot, top).some(isLiveSession)) return above;
  return [{ kind: top.alwaysOn ? "resting" : "finished", computerId }, ...above];
}

/** True when a press on this session opens the room of its team, and not the session itself. */
export function leadsTeam(snapshot: FleetSnapshot, room: MapRoom | null, id: string): boolean {
  const session = sessionById(snapshot, id);
  if (!session || childrenOf(snapshot, id).length === 0) return false;
  if (room?.kind !== "team") return isRoot(snapshot, session);
  return session.parentId === room.sessionId;
}

/** The sessions of a room. A room that lost its team or its last quiet work has none. */
export function sessionsIn(snapshot: FleetSnapshot, room: MapRoom): readonly FleetSession[] {
  if (room.kind === "team") {
    const [root, ...rest] = teamOf(snapshot, room.sessionId);
    // The room has no leader above this one, so its own leader is the first.
    return root ? [{ ...root, parentId: null, parentHidden: undefined }, ...rest] : [];
  }
  return quietOn(snapshot, room);
}

/** The words on the sign of a room. */
export interface RoomWords {
  finished: string;
  resting: string;
}

export function roomTitle(snapshot: FleetSnapshot, room: MapRoom, words: RoomWords): string {
  if (room.kind !== "team") return words[room.kind];
  return sessionById(snapshot, room.sessionId)?.title ?? "";
}

/** The part of the snapshot in a room. The sign of the main place has the name of the room. */
export function roomSnapshot(
  snapshot: FleetSnapshot,
  room: MapRoom,
  words: RoomWords
): FleetSnapshot {
  const sessions = sessionsIn(snapshot, room);
  const here = new Set(sessions.map(session => session.computerId));
  const main = room.kind === "team" ? sessions[0]?.computerId : room.computerId;
  const name = roomTitle(snapshot, room, words);
  return {
    ...snapshot,
    computers: snapshot.computers.flatMap(computer => {
      if (!here.has(computer.id)) return [];
      const moreFinished = room.kind === "finished" ? computer.moreFinished : undefined;
      return [{ ...computer, moreFinished, name: computer.id === main ? name : computer.name }];
    }),
    sessions,
    messages: [],
  };
}
