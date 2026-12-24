/**
 * The state of the parts of one panel. A part is content outside the selected tab: a member, the
 * rest of a long text, older pages. A request is an event, and its answer is in a later tree. The
 * tree has one place for a member (`detail`) and one for a text or a page (`part`).
 */
import type { PanelPart } from "../../types";
import type { TeamPartKind } from "./part-types";

export type PartSlot = "detail" | "part";

export interface PartRequest {
  id: number;
  key: string;
  ref: string;
  cursor: string;
}

export interface PartEntry {
  kind: TeamPartKind;
  ref: string;
  /** Cursor of the first page. It is empty for the start of the part. */
  first: string;
  /** The number of views that show the part. */
  users: number;
  status: "loading" | "ready" | "failed";
  pages: readonly PanelPart[];
  /** Cursor of the page that the part waits for, or that failed. */
  wanted: string;
  /** Cursor after the last page. */
  next?: string;
}

export interface PartsState {
  /** The connection. Without one, the open parts wait. */
  view?: string;
  entries: Readonly<Record<string, PartEntry>>;
  /** Keys that wait for a place, in order. */
  queue: readonly string[];
  /** One request at a time for each place. */
  active: Partial<Record<PartSlot, PartRequest>>;
  /** What the tree has now. */
  shown: Partial<Record<PartSlot, PanelPart>>;
  /** It stays until the program has the close, or until another member opens. */
  release?: PartRelease;
  lastId: number;
}

/**
 * No view shows this member any more. While the program holds a member, it sends the content of no
 * tab. The identity of the object names one close.
 */
export interface PartRelease {
  ref: string;
}

export const NO_PARTS: PartsState = {
  entries: {},
  queue: [],
  active: {},
  shown: {},
  lastId: 0,
};

export function partKey(ref: string, first: string): string {
  return JSON.stringify([ref, first]);
}

function slotOf(kind: TeamPartKind): PartSlot {
  return kind === "member" ? "detail" : "part";
}

function matches(entry: PartEntry, part: PanelPart): boolean {
  return entry.ref === part.ref && entry.wanted === (part.cursor ?? "");
}

function withEntry(state: PartsState, key: string, entry: PartEntry): PartsState {
  return { ...state, entries: { ...state.entries, [key]: entry } };
}

function withoutRequest(state: PartsState, key: string): PartsState {
  const { detail, part } = state.active;
  return {
    ...state,
    queue: state.queue.filter(entry => entry !== key),
    active: {
      detail: detail?.key === key ? undefined : detail,
      part: part?.key === key ? undefined : part,
    },
  };
}

/** Gives each free place to the oldest part that waits for it. */
function dispatched(state: PartsState): PartsState {
  if (!state.view) return state;
  let { active, lastId } = state;
  const queue: string[] = [];
  for (const key of state.queue) {
    const entry = state.entries[key];
    if (!entry) continue;
    const slot = slotOf(entry.kind);
    if (active[slot]) {
      queue.push(key);
      continue;
    }
    lastId += 1;
    active = { ...active, [slot]: { id: lastId, key, ref: entry.ref, cursor: entry.wanted } };
  }
  return { ...state, queue, active, lastId };
}

function requested(state: PartsState, key: string, wanted: string): PartsState {
  const entry = state.entries[key];
  if (!entry) return state;
  const free = withoutRequest(state, key);
  return dispatched({
    ...withEntry(free, key, { ...entry, status: "loading", wanted }),
    queue: [...free.queue, key],
  });
}

function failed(state: PartsState, key: string): PartsState {
  const entry = state.entries[key];
  if (!entry) return state;
  return dispatched(withEntry(withoutRequest(state, key), key, { ...entry, status: "failed" }));
}

/** Adds one answer. A text asks for its next chunk by itself, because its short part is no answer. */
function accepted(state: PartsState, key: string, entry: PartEntry, part: PanelPart): PartsState {
  if (part.error) return failed(state, key);
  const live = entry.kind === "member";
  // A cursor that does not move would ask for the same page without an end.
  const next = part.next && part.next !== entry.wanted ? part.next : undefined;
  const answered = withEntry(withoutRequest(state, key), key, {
    ...entry,
    status: "ready",
    pages: live ? [part] : [...entry.pages, part],
    next: live ? undefined : next,
  });
  return entry.kind === "text" && next ? requested(answered, key, next) : dispatched(answered);
}

/** A ready page is complete, so the same page in a later tree adds nothing. A member is live. */
function waitsFor(entry: PartEntry, part: PanelPart): boolean {
  return matches(entry, part) && (entry.kind === "member" || entry.status !== "ready");
}

function received(state: PartsState, slot: PartSlot, part: PanelPart): PartsState {
  let next = state;
  for (const [key, entry] of Object.entries(state.entries)) {
    if (slotOf(entry.kind) === slot && waitsFor(entry, part)) {
      next = accepted(next, key, entry, part);
    }
  }
  return next;
}

function opensMember(state: PartsState): boolean {
  return Object.values(state.entries).some(entry => entry.kind === "member" && entry.users > 0);
}

/** A tree without the open member ended its refresh, so the member asks again. */
function withLiveMember(state: PartsState): PartsState {
  for (const [key, entry] of Object.entries(state.entries)) {
    if (entry.kind === "member" && entry.users > 0 && entry.status === "ready") {
      return requested(state, key, entry.wanted);
    }
  }
  return state;
}

/** A text and a fold do not change, so a complete one stays for the next time that it opens. */
function keepsContent({ kind, status, next }: PartEntry): boolean {
  return status === "ready" && !next && (kind === "text" || kind === "notes");
}

export const teamPartsTransitions = {
  /** A new connection starts with no request. Open parts that are not complete ask again. */
  connected: (
    state: PartsState,
    { view }: { view: string | undefined }
  ): PartsState | undefined => {
    if (state.view === view) return undefined;
    const entries: Record<string, PartEntry> = {};
    const queue: string[] = [];
    for (const [key, entry] of Object.entries(state.entries)) {
      const complete = entry.status === "ready" && entry.kind !== "member";
      if (entry.users === 0 && !complete) continue;
      entries[key] = complete ? entry : { ...entry, status: "loading" };
      if (!complete) queue.push(key);
    }
    const { release, lastId } = state;
    return dispatched({ ...NO_PARTS, view, entries, queue, release, lastId });
  },

  opened: (
    state: PartsState,
    { kind, ref, first }: { kind: TeamPartKind; ref: string; first: string }
  ): PartsState => {
    const key = partKey(ref, first);
    const held = state.entries[key];
    if (held && (held.users > 0 || keepsContent(held))) {
      return withEntry(state, key, { ...held, users: held.users + 1 });
    }
    const entry: PartEntry = {
      kind,
      ref,
      first,
      users: 1,
      status: "loading",
      pages: [],
      wanted: first,
    };
    // The new member takes the place of the one that waits for its close.
    const release = kind === "member" ? undefined : state.release;
    const open = withEntry({ ...state, release }, key, entry);
    const shown = state.shown[slotOf(kind)];
    // The program can still show this answer. The same request then changes nothing in the tree.
    if (shown && !shown.error && matches(entry, shown)) {
      return accepted(open, key, entry, shown);
    }
    return requested(open, key, first);
  },

  closed: (state: PartsState, { key }: { key: string }): PartsState | undefined => {
    const entry = state.entries[key];
    if (!entry) return undefined;
    if (entry.users > 1) return withEntry(state, key, { ...entry, users: entry.users - 1 });
    if (keepsContent(entry)) return withEntry(state, key, { ...entry, users: 0 });
    const { [key]: _closed, ...entries } = state.entries;
    const next = dispatched({ ...withoutRequest(state, key), entries });
    return entry.kind === "member" && !opensMember(next)
      ? { ...next, release: { ref: entry.ref } }
      : next;
  },

  /** The program has the close. It can still hold an earlier member, when the last one never came. */
  releaseAdmitted: (
    state: PartsState,
    { release }: { release: PartRelease }
  ): PartsState | undefined => {
    if (state.release !== release) return undefined;
    const held = state.shown.detail?.ref;
    return {
      ...state,
      release: held !== undefined && held !== release.ref ? { ref: held } : undefined,
    };
  },

  /** A new tree. An object that did not change is no new answer. */
  treeArrived: (
    state: PartsState,
    { detail, part }: { detail?: PanelPart; part?: PanelPart }
  ): PartsState | undefined => {
    const { shown } = state;
    if (shown.detail === detail && shown.part === part) return undefined;
    let next: PartsState = { ...state, shown: { detail, part } };
    if (detail && detail !== shown.detail) next = received(next, "detail", detail);
    if (part && part !== shown.part) next = received(next, "part", part);
    return detail ? next : withLiveMember(next);
  },

  /** No answer came in time, or the event did not reach the program. */
  requestFailed: (state: PartsState, { id }: { id: number }): PartsState | undefined => {
    const { detail, part } = state.active;
    const request = [detail, part].find(entry => entry?.id === id);
    return request ? failed(state, request.key) : undefined;
  },

  moreRequested: (state: PartsState, { key }: { key: string }): PartsState | undefined => {
    const entry = state.entries[key];
    return entry?.status === "ready" && entry.next ? requested(state, key, entry.next) : undefined;
  },

  retried: (state: PartsState, { key }: { key: string }): PartsState | undefined => {
    const entry = state.entries[key];
    return entry?.status === "failed" ? requested(state, key, entry.wanted) : undefined;
  },
};
