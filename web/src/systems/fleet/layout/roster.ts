/**
 * Which seats a place needs, before any position: the family tree of one computer with its finished
 * and overflow children folded into groups.
 */
import type { FleetSession, FleetSnapshot, Seat } from "../contract";
import { originOf, sessionsOn } from "../lib/selectors";
import { doneGroupId, moreGroupId, ownerIdOf, seatId } from "./ids";

export interface SeatNeed {
  id: string;
  kind: Seat["kind"];
  sessionIds: readonly string[];
  parentSeatId: string | null;
  level: number;
  /** A session with an unknown parent has a second line under its name. */
  twoLines: boolean;
  /** The home of an always-on agent. */
  home: boolean;
  /** The groups of this leader, or the group itself, belong to this owner. */
  ownerId: string;
  children: readonly SeatNeed[];
}

export interface Roster {
  /** Always-on agents, each with its children. They never fold and never wait for a seat. */
  homes: readonly SeatNeed[];
  /** Leaders that nobody on this computer started, each with its children. */
  families: readonly SeatNeed[];
  /** Sessions without a leader and without children here, and their groups. */
  pool: readonly SeatNeed[];
}

export interface RosterRules {
  maxChildren: number;
  /** The height of a home, with or without work. */
  homeLevel?: number;
  expanded: ReadonlySet<string>;
  /** Sessions with a seat of their own in the last plan. They stay drawn before others. */
  seated: ReadonlySet<string>;
}

interface Member {
  session: FleetSession;
  children: readonly Member[];
  twoLines: boolean;
  /** Every session below, itself included, finished. */
  settled: boolean;
  /** Itself or a session below needs the owner or failed. It never folds. */
  pinned: boolean;
}

/** A pool shows more than one family does, because it has no other place to point to. */
const POOL_SHARE = 3;
/** One folded session is not a group: it keeps its own seat. */
const SMALLEST_GROUP = 2;
/** Each generation of leaders stands at this part of the height of the one above it. */
export const UNDER_PARENT = 0.9;
/** The height of a home when a style sets none. */
const HOME_LEVEL = 1;

/** The seats of a computer whose sessions have an unknown parent. */
export function twoLineSeats(snapshot: FleetSnapshot, computerId: string): ReadonlySet<string> {
  const lost = sessionsOn(snapshot, computerId).filter(session => isLost(snapshot, session));
  return new Set(lost.map(session => seatId(ownerIdOf(session))));
}

const isLost = (snapshot: FleetSnapshot, session: FleetSession) =>
  originOf(snapshot, session).kind === "unknown";

function membersOf(snapshot: FleetSnapshot, computerId: string): readonly Member[] {
  const sessions = sessionsOn(snapshot, computerId);
  const here = new Set(sessions.map(session => session.id));
  const children = new Map<string, FleetSession[]>();
  const roots: FleetSession[] = [];
  for (const session of sessions) {
    // An always-on agent has its own home, whoever started it.
    if (session.alwaysOn || session.parentId === null || !here.has(session.parentId)) {
      roots.push(session);
      continue;
    }
    const list = children.get(session.parentId);
    if (list) list.push(session);
    else children.set(session.parentId, [session]);
  }
  const seen = new Set<string>();
  const member = (session: FleetSession): Member => {
    seen.add(session.id);
    const unseen = (children.get(session.id) ?? []).filter(child => !seen.has(child.id));
    const below = unseen.map(member);
    return {
      session,
      children: below,
      twoLines: isLost(snapshot, session),
      settled: session.state === "done" && below.every(child => child.settled),
      pinned:
        session.state === "needs_you" ||
        session.state === "failed" ||
        below.some(child => child.pinned),
    };
  };
  const tree = roots.map(member);
  // A loop of parents has no root. Its first session becomes one, so nothing disappears.
  for (const session of sessions) if (!seen.has(session.id)) tree.push(member(session));
  return tree;
}

function idsBelow(member: Member): string[] {
  return [member.session.id, ...member.children.flatMap(idsBelow)];
}

function groupNeed(
  id: string,
  members: readonly Member[],
  ownerId: string,
  parentSeatId: string | null
): SeatNeed {
  return {
    id,
    kind: "group",
    sessionIds: members.flatMap(idsBelow),
    parentSeatId,
    level: 0,
    twoLines: false,
    home: false,
    ownerId,
    children: [],
  };
}

/** The members that keep a seat: pinned ones, then drawn ones, then the oldest. */
function drawnMembers(
  open: readonly Member[],
  limit: number,
  seated: ReadonlySet<string>
): ReadonlySet<Member> {
  const rank = (member: Member) => (member.pinned ? 0 : seated.has(member.session.id) ? 1 : 2);
  const ranked = [...open].sort((a, b) => rank(a) - rank(b));
  const pinned = open.filter(member => member.pinned).length;
  return new Set(ranked.slice(0, Math.max(limit, pinned)));
}

function needsOf(
  members: readonly Member[],
  ownerId: string,
  parentSeatId: string | null,
  level: number,
  limit: number,
  rules: RosterRules
): readonly SeatNeed[] {
  const doneId = doneGroupId(ownerId);
  const moreId = moreGroupId(ownerId);
  const settled = members.filter(member => member.settled);
  const folds = settled.length >= SMALLEST_GROUP;
  const unfolded = folds && rules.expanded.has(doneId) ? new Set(settled) : new Set<Member>();
  const open = folds ? members.filter(member => !member.settled) : members;
  const drawn = drawnMembers(open, limit, rules.seated);
  const rest = open.filter(member => !drawn.has(member));
  const folded = new Set(rest);
  const overflow = rest.length >= SMALLEST_GROUP && !rules.expanded.has(moreId);
  const shown = members.filter(
    member => unfolded.has(member) || drawn.has(member) || (!overflow && folded.has(member))
  );
  return [
    ...shown.map(member => sessionNeed(member, ownerId, parentSeatId, level, rules)),
    ...(folds && unfolded.size === 0 ? [groupNeed(doneId, settled, ownerId, parentSeatId)] : []),
    ...(overflow ? [groupNeed(moreId, rest, ownerId, parentSeatId)] : []),
  ];
}

/**
 * `level` is the height of this session when it leads. The first leader stands at 1 and a session
 * without children at 0. A leader inside a family stands a little under its own leader, high
 * enough that its name covers no face beside it. The level depends only on the leaders above, so
 * a leader does not move when someone below it starts or finishes.
 */
function sessionNeed(
  member: Member,
  ownerId: string,
  parentSeatId: string | null,
  level: number,
  rules: RosterRules
): SeatNeed {
  const seatOwnerId = ownerIdOf(member.session);
  const leads = member.children.length > 0;
  return {
    id: seatId(seatOwnerId),
    kind: leads ? "leader" : "child",
    sessionIds: [member.session.id],
    parentSeatId,
    level: leads ? level : 0,
    twoLines: member.twoLines,
    home: false,
    ownerId,
    children: needsOf(
      member.children,
      seatOwnerId,
      seatId(seatOwnerId),
      level * UNDER_PARENT,
      rules.maxChildren,
      rules
    ),
  };
}

/** A home is a leader also when nobody works below it, so it keeps its height. */
function homeNeed(member: Member, rules: RosterRules): SeatNeed {
  const { homeLevel = HOME_LEVEL } = rules;
  const need = sessionNeed(member, ownerIdOf(member.session), null, homeLevel, rules);
  return { ...need, kind: "leader", level: homeLevel, home: true };
}

export function poolId(computerId: string): string {
  return `pool:${computerId}`;
}

export function rosterOf(snapshot: FleetSnapshot, computerId: string, rules: RosterRules): Roster {
  const everyone = membersOf(snapshot, computerId);
  const members = everyone.filter(member => !member.session.alwaysOn);
  const leaders = members.filter(member => member.children.length > 0);
  const alone = members.filter(member => member.children.length === 0);
  const pool = poolId(computerId);
  return {
    homes: everyone.flatMap(member => (member.session.alwaysOn ? [homeNeed(member, rules)] : [])),
    families: leaders.map(member => sessionNeed(member, member.session.id, null, 1, rules)),
    pool: needsOf(alone, pool, null, 1, rules.maxChildren * POOL_SHARE, rules),
  };
}

/** Every seat of a need, the leader before its children. */
export function flatten(needs: readonly SeatNeed[]): readonly SeatNeed[] {
  return needs.flatMap(need => [need, ...flatten(need.children)]);
}
