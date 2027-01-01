import type { SessionLabel, SessionLabelCatalog } from "@/data/session-actions";
import { toCachedSummary } from "@/data/session-summary";
import type {
  CachedSessionList,
  SessionListChange,
  SessionProjectOption,
  SessionSummary,
  StreamHandle,
} from "@/data/sessions";
import type { ComputerSnapshot } from "@/data/types";
import type { PacedRuns } from "@/lib/paced-runs";

import { shareEqual } from "../share-equal";
import { changedRows, type SessionChange } from "./session-changes-store";
import type { ComputerListAccess, ComputerSessions, SessionsListState } from "./session-list-model";
import { DEFAULT_PROFILE, sessionsOfProfile } from "./session-profiles";
import { listParentId } from "./session-threads";

/** Rows of one computer in the encrypted cache. */
export const CACHED_ROWS = 50;

/** The changes that the rows do not show yet. */
interface PendingChanges {
  /** Only a complete read shows the change, or finds it. */
  whole: boolean;
  /** Sessions with a new state, request, name, or label. */
  sessions: Set<string>;
  /** Listed sessions where a turn only made progress. */
  progress: Set<string>;
}

/** One change that the computer accepted. */
interface ConfirmedChange {
  sessionIds: ReadonlySet<string>;
  change: SessionChange;
  /** The rows that the change brings back. An older answer does not have them. */
  returned?: readonly SessionSummary[];
}

/** What the list store holds of one computer. */
export interface ComputerEntry {
  id: string;
  computer: ComputerSnapshot;
  access: ComputerListAccess;
  sessions: SessionSummary[];
  /** Parents that the computer sends with their children, such as an archived one. */
  ancestors: SessionSummary[];
  /** ISO time of the last complete answer, or of the cached one. Null without rows. */
  savedAt: string | null;
  /** Pages on the screen. A complete read asks for all of them, so no row is lost between pages. */
  pages: number;
  nextCursor: string | null;
  /** The labels of the default profile. A phone cannot read the ones of another profile. */
  labelCatalog: SessionLabelCatalog | null;
  /** Reads of the label catalog that started. Only the last one can change it. */
  labelReads: number;
  /** The next complete read also asks for the label catalog. */
  labelsDue: boolean;
  projects: readonly SessionProjectOption[];
  /** More sessions need the user or work now than one page has. */
  moreActive: boolean;
  /** Active sessions and always-on agents of the profiles that the list leaves out. */
  otherProfiles: SessionSummary[];
  /** The names of the profiles that have a session. Empty until the first read of them. */
  profiles: readonly string[];
  /** The computer has more sessions than the read of the profiles covers. */
  moreProfiles: boolean;
  /** Reads of the profiles that started. Only the last one can change them. */
  profileReads: number;
  /** Start of the last read of the profiles, in milliseconds. */
  profilesAt: number;
  /** The computer answered or failed at least once. */
  settled: boolean;
  failed: boolean;
  loading: Promise<void> | null;
  /** The list needs a complete read after the current one, which may have missed a change. */
  dirty: boolean;
  /** Changes that the computer confirmed during the current read, whose answer can miss them. */
  confirmed: ConfirmedChange[];
  /** Start of the last complete read, in milliseconds. */
  readAt: number;
  pending: PendingChanges;
  watch: StreamHandle | null;
  /** The reads for the changes that the stream reports. */
  changes: PacedRuns;
  /** The slower reads for the progress of running turns. */
  progress: PacedRuns;
}

const nothingPending = (): PendingChanges => ({
  whole: false,
  sessions: new Set(),
  progress: new Set(),
});

/** A computer without rows. Its first read is still to come. */
export function computerEntry(
  computer: ComputerSnapshot,
  access: ComputerListAccess,
  reads: Pick<ComputerEntry, "changes" | "progress">
): ComputerEntry {
  return {
    id: computer.computer.id,
    computer,
    access,
    sessions: [],
    ancestors: [],
    savedAt: null,
    pages: 1,
    nextCursor: null,
    labelCatalog: null,
    labelReads: 0,
    labelsDue: true,
    projects: [],
    moreActive: false,
    otherProfiles: [],
    profiles: [],
    moreProfiles: false,
    profileReads: 0,
    profilesAt: 0,
    settled: false,
    failed: false,
    loading: null,
    dirty: false,
    confirmed: [],
    readAt: 0,
    pending: nothingPending(),
    watch: null,
    ...reads,
  };
}

/** The row of a session, or its place as a parent of a row. */
export const rowOf = ({ sessions, ancestors }: ComputerEntry, id: string) =>
  sessions.find(session => session.id === id) ?? ancestors.find(session => session.id === id);

function drawConfirmed(entry: ComputerEntry, confirmed: ConfirmedChange): void {
  const { sessionIds, change, returned = [] } = confirmed;
  const { sessions, ancestors } = entry;
  const missing = returned.filter(row => !rowOf(entry, row.id));
  const rows = changedRows({ sessions, ancestors: [...ancestors, ...missing] }, ({ id }) =>
    sessionIds.has(id) ? [change] : undefined
  );
  if (rows) Object.assign(entry, rows);
}

/** Writes a confirmed change into the rows. A read in progress can still answer without it. */
export function confirmChange(entry: ComputerEntry, confirmed: ConfirmedChange): void {
  if (entry.loading) {
    const returned =
      confirmed.change.kind === "unarchived"
        ? [...confirmed.sessionIds].flatMap(id => rowOf(entry, id) ?? [])
        : undefined;
    entry.confirmed.push({ ...confirmed, returned });
  }
  drawConfirmed(entry, confirmed);
}

/** Puts the changes that the answer of a read can miss back in the rows. */
export function redrawConfirmed(entry: ComputerEntry): void {
  for (const confirmed of entry.confirmed) drawConfirmed(entry, confirmed);
}

/** Remembers a change until a read shows it. */
export function noteChange(entry: ComputerEntry, change: SessionListChange): void {
  const { sessionIds, wholeList, activityOnly, alwaysOn } = change;
  if (alwaysOn) {
    entry.pending.whole = true;
    return;
  }
  if (wholeList || sessionIds.length === 0) {
    entry.pending.whole = true;
    entry.labelsDue = true;
    return;
  }
  for (const id of sessionIds) {
    if (!activityOnly) entry.pending.sessions.add(id);
    // The turn of a session that the list does not show changes no row.
    else if (rowOf(entry, id)) entry.pending.progress.add(id);
  }
}

/** A complete read starts now and covers the noted changes. */
export function forgetChanges(entry: ComputerEntry): void {
  entry.pending = nothingPending();
}

/** The new rows, where each session that did not change keeps its object. */
export function shareRows(former: SessionSummary[], rows: SessionSummary[]): SessionSummary[] {
  const known = new Map(former.map(row => [row.id, row]));
  const shared = rows.map(row => shareEqual(known.get(row.id), row));
  const same = shared.length === former.length && shared.every((row, i) => row === former[i]);
  return same ? former : shared;
}

/** These facts move a session into or out of the list, or into another thread. */
const samePlace = (row: SessionSummary, next: SessionSummary) =>
  Boolean(row.archived_at) === Boolean(next.archived_at) &&
  Boolean(row.later) === Boolean(next.later) &&
  listParentId(row) === listParentId(next);

/** Replaces rows that were read alone. False when only a complete read can show the change. */
export function replaceRows(entry: ComputerEntry, rows: readonly SessionSummary[]): boolean {
  const stays = rows.every(next => {
    const row = rowOf(entry, next.id);
    return row !== undefined && samePlace(row, next);
  });
  if (!stays) return false;
  const read = new Map(rows.map(row => [row.id, row]));
  const update = (row: SessionSummary) => read.get(row.id) ?? row;
  entry.sessions = shareRows(entry.sessions, entry.sessions.map(update));
  entry.ancestors = shareRows(entry.ancestors, entry.ancestors.map(update));
  return true;
}

/** The labels with these IDs. The ones that the row already has keep their place. */
export function labelsOf(
  entry: ComputerEntry,
  row: SessionSummary,
  labelIds: readonly string[]
): SessionLabel[] | undefined {
  const ids = new Set(labelIds);
  const own = (row.session_labels ?? []).filter(label => ids.delete(label.id));
  const added = entry.labelCatalog?.labels.filter(label => ids.has(label.id)) ?? [];
  const labels = [...own, ...added];
  // The computer leaves the field out for a session without labels.
  return labels.length > 0 || row.session_labels ? labels : undefined;
}

/** Adds the rows of the next page. A session that the list already shows keeps its place. */
export function addRows(rows: SessionSummary[], page: readonly SessionSummary[]): SessionSummary[] {
  const all = new Map(rows.map(row => [row.id, row]));
  for (const row of page) all.set(row.id, row);
  return shareRows(rows, [...all.values()]);
}

/**
 * The list now shows another profile. The former rows leave the screen at once, but they stay here
 * until a read replaces them. If no read succeeds, the user can go back to them.
 */
export function leaveProfile(entry: ComputerEntry): void {
  entry.pages = 1;
  if (entry.access !== "live") return;
  entry.nextCursor = null;
  entry.settled = false;
}

/** What the screens read about one computer. */
export function toComputerSessions(entry: ComputerEntry, profile: string | null): ComputerSessions {
  const { computer, ancestors, labelCatalog, projects, access, savedAt, profiles } = entry;
  const live = access === "live" && !entry.failed;
  return {
    computer,
    sessions: sessionsOfProfile(entry.sessions, profile),
    ancestors,
    // A phone can read only the labels of the default profile. Another profile has its own.
    labelCatalog: profile === null || profile === DEFAULT_PROFILE ? labelCatalog : null,
    projects,
    live,
    loaded: savedAt !== null,
    nextCursor: live ? entry.nextCursor : null,
    moreActive: live && entry.moreActive,
    otherProfiles: entry.otherProfiles,
    profiles,
    moreProfiles: entry.moreProfiles,
  };
}

/** What the encrypted cache keeps of one computer. Null without a list that the user can see. */
export function toCachedList(entry: ComputerEntry): CachedSessionList | null {
  const { computer, access, sessions, savedAt, labelCatalog, profiles } = entry;
  if (!savedAt || access === "none") return null;
  // An always-on agent never leaves the cache, so it keeps its place without a connection.
  let others = CACHED_ROWS - sessions.filter(row => row.instance_summary).length;
  const rows = sessions.filter(row => row.instance_summary || (others -= 1) >= 0);
  return {
    computer: computer.computer,
    sessions: rows.map(toCachedSummary),
    ...(labelCatalog ? { labelCatalog } : {}),
    ...(profiles.length > 0 ? { profiles: [...profiles] } : {}),
    savedAt,
  };
}

const sameSessions = (former: ComputerSessions, next: ComputerSessions) =>
  (Object.keys(next) as (keyof ComputerSessions)[]).every(key => former[key] === next[key]);

/** The new state, with the former object of each computer that did not change. */
export function shareListState(
  former: SessionsListState,
  next: SessionsListState
): SessionsListState {
  if (next.status !== "ready") return former.status === next.status ? former : next;
  if (former.status !== "ready") return next;
  const known = new Map(former.computers.map(entry => [entry.computer.computer.id, entry]));
  const computers = next.computers.map(entry => {
    const last = known.get(entry.computer.computer.id);
    return last && sameSessions(last, entry) ? last : entry;
  });
  const same =
    computers.length === former.computers.length &&
    computers.every((entry, index) => entry === former.computers[index]);
  return same ? former : { status: "ready", computers };
}
