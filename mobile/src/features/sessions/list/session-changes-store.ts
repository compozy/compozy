import type { SessionRef, SessionsApi, SessionSummary } from "@/data/sessions";

import type { ComputerSessions } from "./session-list-model";
import { sessionKey } from "./session-threads";

/** A change that the phone shows before the computer confirms it. */
export type SessionChange =
  | { kind: "pinned"; at: string | null }
  /** The row leaves, but a listed child keeps its parent, as the computer reports it. */
  | { kind: "archived"; at: string }
  | { kind: "deleted" };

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

/** Draws the open changes over the sessions that the computers sent. */
export function withChanges(
  computers: readonly ComputerSessions[],
  changes: SessionChanges
): readonly ComputerSessions[] {
  if (changes.size === 0) return computers;
  return computers.map(entry => {
    const computerId = entry.computer.computer.id;
    const changeOf = ({ id }: SessionSummary) => changes.get(`${computerId}:${id}`);
    const { sessions, ancestors = [] } = entry;
    if (![...sessions, ...ancestors].some(changeOf)) return entry;
    const listed: SessionSummary[] = [];
    const parents = ancestors.filter(session => changeOf(session)?.kind !== "deleted");
    for (const session of sessions) {
      const change = changeOf(session);
      if (!change) listed.push(session);
      else if (change.kind === "pinned") listed.push({ ...session, pinned_at: change.at });
      else if (change.kind === "archived") parents.push({ ...session, archived_at: change.at });
    }
    return { ...entry, sessions: listed, ancestors: parents };
  });
}

const stores = new WeakMap<SessionsApi, SessionChangesStore>();

export function sessionChangesStoreFor(api: SessionsApi): SessionChangesStore {
  const store = stores.get(api) ?? new SessionChangesStore();
  stores.set(api, store);
  return store;
}
