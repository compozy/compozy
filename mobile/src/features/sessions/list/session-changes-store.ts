import type { SessionRef, SessionsApi, SessionSummary } from "@/data/sessions";

import type { ComputerSessions } from "./session-list-model";
import { sessionKey } from "./session-threads";

/** A change that the phone shows before the computer confirms it. */
export type SessionChange =
  | { kind: "pinned"; at: string | null }
  /** The row leaves, but a listed child keeps its parent, as the computer reports it. */
  | { kind: "archived"; at: string }
  | { kind: "deleted" }
  /** The row stays and shows other values. */
  | { kind: "changed"; draw: (session: SessionSummary) => SessionSummary };

export type SessionChanges = ReadonlyMap<string, SessionChange>;

const NONE: SessionChanges = new Map();

/** The changes on their way to the computers. The shared list store keeps what they answered. */
export class SessionChangesStore {
  private changes = NONE;
  private readonly listeners = new Set<() => void>();

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => void this.listeners.delete(listener);
  };

  getSnapshot = () => this.changes;

  /** Shows a change. The returned call ends it: the session shows what the computer says again. */
  apply = (ref: SessionRef, change: SessionChange): (() => void) => {
    const key = sessionKey(ref);
    this.publish(new Map(this.changes).set(key, change));
    return () => {
      // A newer change of the same session keeps its place.
      if (this.changes.get(key) !== change) return;
      const next = new Map(this.changes);
      next.delete(key);
      this.publish(next);
    };
  };

  private publish(changes: SessionChanges) {
    this.changes = changes;
    for (const listener of this.listeners) listener();
  }
}

/** The rows of one computer. A parent that only gives context to its children is an ancestor. */
interface ComputerRows {
  sessions: SessionSummary[];
  ancestors: SessionSummary[];
}

/** The rows with their changes. Null when no row changes. */
export function changedRows(
  { sessions, ancestors }: ComputerRows,
  changeOf: (session: SessionSummary) => SessionChange | undefined
): ComputerRows | null {
  if (![...sessions, ...ancestors].some(changeOf)) return null;
  const drawn = (session: SessionSummary) => {
    const change = changeOf(session);
    return change?.kind === "changed" ? change.draw(session) : session;
  };
  const listed: SessionSummary[] = [];
  const parents = ancestors.filter(session => changeOf(session)?.kind !== "deleted").map(drawn);
  for (const session of sessions) {
    const change = changeOf(session);
    if (change?.kind === "pinned") listed.push({ ...session, pinned_at: change.at });
    else if (change?.kind === "archived") parents.push({ ...session, archived_at: change.at });
    else if (change?.kind !== "deleted") listed.push(drawn(session));
  }
  return { sessions: listed, ancestors: parents };
}

/** Draws the open changes over the sessions that the computers sent. */
export function withChanges(
  computers: readonly ComputerSessions[],
  changes: SessionChanges
): readonly ComputerSessions[] {
  if (changes.size === 0) return computers;
  return computers.map(entry => {
    const computerId = entry.computer.computer.id;
    const { sessions, ancestors = [] } = entry;
    const rows = changedRows({ sessions, ancestors }, ({ id }) =>
      changes.get(`${computerId}:${id}`)
    );
    return rows ? { ...entry, ...rows } : entry;
  });
}

const stores = new WeakMap<SessionsApi, SessionChangesStore>();

export function sessionChangesStoreFor(api: SessionsApi): SessionChangesStore {
  const store = stores.get(api) ?? new SessionChangesStore();
  stores.set(api, store);
  return store;
}
