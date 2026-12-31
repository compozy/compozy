/**
 * Questions about one snapshot. Every selector is pure and reads an index that is built one time
 * for each snapshot object, so a view can call them for each of 420 sessions.
 */
import type {
  FleetComputer,
  FleetMessage,
  FleetSession,
  FleetSessionState,
  FleetSnapshot,
} from "../contract";

/** Only messages of this age or newer draw between places. */
export const MESSAGE_WINDOW_SECONDS = 60;
/** Above this number, the messages of one pair of places draw as one line with a count. */
export const MERGE_MESSAGES_ABOVE = 6;

/**
 * Who started a session. `elsewhere` has a parent on another computer. `unknown` has a parent that
 * this viewer cannot see, or that is not in the picture.
 */
export type SessionOrigin =
  | { kind: "owner" }
  | { kind: "here"; parent: FleetSession }
  | { kind: "elsewhere"; parent: FleetSession; computer: FleetComputer | null }
  | { kind: "unknown" };

/** A leader and everything below it, on every computer. */
export interface FleetFamily {
  root: FleetSession;
  /** The root first, then each level, in start order. */
  sessions: readonly FleetSession[];
}

export type StateCounts = Readonly<Record<FleetSessionState, number>> & { readonly total: number };

/** One line between two places. A merged line stands for every message of the pair. */
export interface MessageLink {
  id: string;
  /** The ends of the newest message, which also gives the arrow its direction. */
  from: string;
  to: string;
  fromComputerId: string;
  toComputerId: string;
  /** The kind of the newest message. */
  kind: FleetMessage["kind"];
  /** The age of the newest message. */
  ageSeconds: number;
  count: number;
  /** True when a merged line carries messages in both directions. */
  bothWays: boolean;
  messageIds: readonly string[];
}

interface FleetIndex {
  sessions: ReadonlyMap<string, FleetSession>;
  computers: ReadonlyMap<string, FleetComputer>;
  children: ReadonlyMap<string, readonly FleetSession[]>;
  byComputer: ReadonlyMap<string, readonly FleetSession[]>;
}

const NONE: readonly FleetSession[] = [];
const indexes = new WeakMap<FleetSnapshot, FleetIndex>();

/** Start order, with the id as the tie break, so the order never depends on state. */
function byStart(a: FleetSession, b: FleetSession): number {
  if (a.startedAt !== b.startedAt) return a.startedAt < b.startedAt ? -1 : 1;
  return a.id < b.id ? -1 : 1;
}

function push<K>(map: Map<K, FleetSession[]>, key: K, session: FleetSession): void {
  const list = map.get(key);
  if (list) list.push(session);
  else map.set(key, [session]);
}

function indexOf(snapshot: FleetSnapshot): FleetIndex {
  const known = indexes.get(snapshot);
  if (known) return known;
  const children = new Map<string, FleetSession[]>();
  const byComputer = new Map<string, FleetSession[]>();
  for (const session of [...snapshot.sessions].sort(byStart)) {
    if (session.parentId !== null) push(children, session.parentId, session);
    push(byComputer, session.computerId, session);
  }
  const index: FleetIndex = {
    sessions: new Map(snapshot.sessions.map(session => [session.id, session])),
    computers: new Map(snapshot.computers.map(computer => [computer.id, computer])),
    children,
    byComputer,
  };
  indexes.set(snapshot, index);
  return index;
}

export function sessionById(snapshot: FleetSnapshot, id: string): FleetSession | null {
  return indexOf(snapshot).sessions.get(id) ?? null;
}

export function computerById(snapshot: FleetSnapshot, id: string): FleetComputer | null {
  return indexOf(snapshot).computers.get(id) ?? null;
}

/** The sessions of one computer, in start order. */
export function sessionsOn(snapshot: FleetSnapshot, computerId: string): readonly FleetSession[] {
  return indexOf(snapshot).byComputer.get(computerId) ?? NONE;
}

/** Direct children on every computer, in start order. */
export function childrenOf(snapshot: FleetSnapshot, sessionId: string): readonly FleetSession[] {
  return indexOf(snapshot).children.get(sessionId) ?? NONE;
}

export function leadsSessions(snapshot: FleetSnapshot, sessionId: string): boolean {
  return childrenOf(snapshot, sessionId).length > 0;
}

/** Only a leader wears the crown, and never when the session that started it is not known. */
export function wearsCrown(snapshot: FleetSnapshot, session: FleetSession): boolean {
  return leadsSessions(snapshot, session.id) && originOf(snapshot, session).kind !== "unknown";
}

/**
 * True for an always-on agent that does nothing now: it is on or paused, without a check, without
 * children and without a call for the owner. Far away these agents join into one mark.
 */
export function isAtRest(snapshot: FleetSnapshot, session: FleetSession): boolean {
  const { alwaysOn, state } = session;
  if (!alwaysOn || alwaysOn.checking) return false;
  return (state === "idle" || state === "asleep") && !leadsSessions(snapshot, session.id);
}

/** The always-on agents of a snapshot, or of one computer, in start order for each computer. */
export function alwaysOnAgents(
  snapshot: FleetSnapshot,
  computerId?: string
): readonly FleetSession[] {
  const ids = computerId === undefined ? snapshot.computers.map(({ id }) => id) : [computerId];
  return ids.flatMap(id => sessionsOn(snapshot, id).filter(session => session.alwaysOn));
}

export function originOf(snapshot: FleetSnapshot, session: FleetSession): SessionOrigin {
  if (session.parentHidden) return { kind: "unknown" };
  if (session.parentId === null) return { kind: "owner" };
  const parent = sessionById(snapshot, session.parentId);
  if (!parent) return { kind: "unknown" };
  if (parent.computerId === session.computerId) return { kind: "here", parent };
  return { kind: "elsewhere", parent, computer: computerById(snapshot, parent.computerId) };
}

/** The first session of the chain. It crosses computers and stops where the record stops. */
export function rootOf(snapshot: FleetSnapshot, sessionId: string): FleetSession | null {
  let current = sessionById(snapshot, sessionId);
  const seen = new Set<string>();
  while (current?.parentId && !seen.has(current.id)) {
    seen.add(current.id);
    const parent = sessionById(snapshot, current.parentId);
    if (!parent) break;
    current = parent;
  }
  return current;
}

/** The whole family of a session: its root and every session below that root. */
export function familyOf(snapshot: FleetSnapshot, sessionId: string): FleetFamily | null {
  const root = rootOf(snapshot, sessionId);
  if (!root) return null;
  const sessions = [root];
  const seen = new Set([root.id]);
  for (const session of sessions) {
    for (const child of childrenOf(snapshot, session.id)) {
      if (seen.has(child.id)) continue;
      seen.add(child.id);
      sessions.push(child);
    }
  }
  return { root, sessions };
}

export function stateCounts(snapshot: FleetSnapshot, computerId?: string): StateCounts {
  return tally(computerId === undefined ? snapshot.sessions : sessionsOn(snapshot, computerId));
}

export function tally(sessions: readonly FleetSession[]): StateCounts {
  const counts = {
    working: 0,
    needs_you: 0,
    waiting: 0,
    done: 0,
    failed: 0,
    idle: 0,
    asleep: 0,
    total: 0,
  };
  for (const session of sessions) {
    counts[session.state] += 1;
    counts.total += 1;
  }
  return counts;
}

/** A question without a time goes after the questions that have one. */
function waitStart({ interaction }: FleetSession): number {
  const at = Date.parse(interaction?.waitingSince ?? "");
  return Number.isNaN(at) ? Infinity : at;
}

/**
 * Sessions that wait for the owner, the longest wait first. Equal waits go by computer order, then
 * by start order, so the steps never jump.
 */
export function needsYou(snapshot: FleetSnapshot): readonly FleetSession[] {
  const asking = snapshot.computers.flatMap(computer =>
    sessionsOn(snapshot, computer.id).flatMap(session =>
      session.state === "needs_you" ? [{ session, since: waitStart(session) }] : []
    )
  );
  // Two missing times are equal. Infinity minus Infinity is not a number.
  return asking
    .sort((a, b) => (a.since === b.since ? 0 : a.since - b.since))
    .map(({ session }) => session);
}

interface RoutedMessage {
  message: FleetMessage;
  from: FleetSession;
  to: FleetSession;
}

function linkOf(routed: readonly RoutedMessage[], id: string): MessageLink {
  const newest = routed.reduce((best, next) =>
    next.message.ageSeconds < best.message.ageSeconds ? next : best
  );
  return {
    id,
    from: newest.from.id,
    to: newest.to.id,
    fromComputerId: newest.from.computerId,
    toComputerId: newest.to.computerId,
    kind: newest.message.kind,
    ageSeconds: newest.message.ageSeconds,
    count: routed.length,
    bothWays: routed.some(item => item.from.computerId !== newest.from.computerId),
    messageIds: routed.map(item => item.message.id),
  };
}

/** The message lines between places. Messages inside one place and old messages do not draw. */
export function messageLinks(snapshot: FleetSnapshot): readonly MessageLink[] {
  const pairs = new Map<string, RoutedMessage[]>();
  for (const message of snapshot.messages) {
    if (message.ageSeconds > MESSAGE_WINDOW_SECONDS) continue;
    const from = sessionById(snapshot, message.from);
    const to = sessionById(snapshot, message.to);
    if (!from || !to || from.computerId === to.computerId) continue;
    const pair = [from.computerId, to.computerId].sort().join("|");
    const list = pairs.get(pair);
    if (list) list.push({ message, from, to });
    else pairs.set(pair, [{ message, from, to }]);
  }
  return [...pairs].flatMap(([pair, routed]) =>
    routed.length > MERGE_MESSAGES_ABOVE
      ? [linkOf(routed, `messages:${pair}`)]
      : routed.map(item => linkOf([item], item.message.id))
  );
}
