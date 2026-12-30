import type { SessionRef, SessionsApi, SessionSummary } from "@/data/sessions";

import type { ComputerSessions } from "./session-list-model";
import { sessionKey } from "./session-threads";

/** A change that the phone shows before the computer confirms it. */
export type SessionChange =
  | { kind: "pinned"; at: string | null }
  /** The row leaves, but a listed child keeps its parent, as the computer reports it. */
  | { kind: "archived"; at: string }
  /** The row comes back, also when only a child kept it. */
  | { kind: "unarchived" }
  | { kind: "deleted" }
  /** The row stays and shows other values. */
  | { kind: "changed"; draw: (session: SessionSummary) => SessionSummary };

/** The changes of each session, in the order of the taps. */
export type SessionChanges = ReadonlyMap<string, readonly SessionChange[]>;

/** One change on the screen. */
export interface ShownChange {
  /** The computer accepted the change, so a read that ends it also covers the earlier ones. */
  confirm(): void;
  /** Ends the change. The session shows what the computer says and the changes that stay open. */
  end(): void;
}

const NONE: SessionChanges = new Map();

/** The changes on their way to the computers. The shared list store keeps what they answered. */
export class SessionChangesStore {
  private changes = NONE;
  private readonly confirmed = new WeakSet<SessionChange>();
  private readonly listeners = new Set<() => void>();

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => void this.listeners.delete(listener);
  };

  getSnapshot = () => this.changes;

  /** Shows a change over the earlier ones of the same session. */
  apply = (ref: SessionRef, change: SessionChange): ShownChange => {
    const key = sessionKey(ref);
    // Two taps can share one change object, and each one ends its own.
    const shown = { ...change };
    this.publish(key, [...(this.changes.get(key) ?? []), shown]);
    return {
      confirm: () => void this.confirmed.add(shown),
      end: () => {
        const open = this.changes.get(key) ?? [];
        const place = open.indexOf(shown);
        if (place < 0) return;
        const covers = this.confirmed.has(shown);
        this.publish(
          key,
          open.filter(
            (other, index) =>
              other !== shown && !(covers && index < place && this.confirmed.has(other))
          )
        );
      },
    };
  };

  private publish(key: string, changes: readonly SessionChange[]) {
    const next = new Map(this.changes);
    if (changes.length > 0) next.set(key, changes);
    else next.delete(key);
    this.changes = next;
    for (const listener of this.listeners) listener();
  }
}

/** The rows of one computer. A parent that only gives context to its children is an ancestor. */
interface ComputerRows {
  sessions: SessionSummary[];
  ancestors: SessionSummary[];
}

interface PlacedRow {
  row: SessionSummary;
  listed: boolean;
}

/** One row after its changes, in their order. Null when a change deletes the session. */
function changedRow(placed: PlacedRow, changes: readonly SessionChange[]): PlacedRow | null {
  let { row, listed } = placed;
  for (const change of changes) {
    switch (change.kind) {
      case "deleted":
        return null;
      case "pinned":
        row = { ...row, pinned_at: change.at };
        break;
      case "archived":
        row = { ...row, archived_at: change.at };
        listed = false;
        break;
      case "unarchived":
        row = { ...row, archived_at: undefined };
        listed = true;
        break;
      case "changed":
        row = change.draw(row);
        break;
    }
  }
  return { row, listed };
}

/** The rows with their changes. Null when no row changes. */
export function changedRows(
  { sessions, ancestors }: ComputerRows,
  changesOf: (session: SessionSummary) => readonly SessionChange[] | undefined
): ComputerRows | null {
  if (![...sessions, ...ancestors].some(changesOf)) return null;
  const rows: ComputerRows = { sessions: [], ancestors: [] };
  const place = (row: SessionSummary, listed: boolean) => {
    const next = changedRow({ row, listed }, changesOf(row) ?? []);
    if (next) (next.listed ? rows.sessions : rows.ancestors).push(next.row);
  };
  for (const row of ancestors) place(row, false);
  for (const row of sessions) place(row, true);
  return rows;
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
