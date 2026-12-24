/**
 * The entries that the Activity tab holds: turns and messages in one list, newest page first. A frame
 * brings the newest entries, and a page brings older ones. Entries merge by ID.
 */
import type { TeamActivityPage } from "./activity-types";
import type { TeamActivity, TeamLane, TeamMark, TeamSpan } from "./types";

/** Entries that the tab asks for when it opens, and for each "Load the earlier part". */
export const ENTRY_STEP = 500;
/** The most entries that the tab asks for. */
export const ENTRY_LIMIT = 5_000;

/** Pages between the newest entries and the older held ones, after a frame that did not reach them. */
interface EntryGap {
  /** Start of the newest entries. */
  from: number;
  /** The older held entries end here. */
  until: number;
  cursor: string;
}

export interface HeldEntries {
  /** In time order. */
  spans: readonly TeamSpan[];
  /** In time order. */
  marks: readonly TeamMark[];
  lanes: readonly TeamLane[];
  /** Start of the oldest held page. */
  from: number;
  /** End of the last frame. */
  to: number;
  /** Cursor of the page before `from`. Absent when `from` is the start of the run. */
  older?: string;
  gap?: EntryGap;
}

type Entries = Pick<HeldEntries, "spans" | "marks" | "lanes">;

function sameEntry<T extends object>(left: T, right: T): boolean {
  const keys = new Set([...Object.keys(left), ...Object.keys(right)]) as Set<keyof T>;
  for (const key of keys) {
    const a = left[key];
    const b = right[key];
    if (Array.isArray(a) && Array.isArray(b)) {
      if (a.length !== b.length || a.some((item, index) => item !== b[index])) return false;
    } else if (a !== b) return false;
  }
  return true;
}

/** Keeps the array when no entry changed, so the charts do not place everything again. */
function mergeById<T extends { id: string }>(
  held: readonly T[],
  incoming: readonly T[],
  order?: (a: T, b: T) => number
): readonly T[] {
  const byId = new Map(held.map(entry => [entry.id, entry]));
  let changed = false;
  for (const entry of incoming) {
    const known = byId.get(entry.id);
    if (known && sameEntry(known, entry)) continue;
    byId.set(entry.id, entry);
    changed = true;
  }
  if (!changed) return held;
  return order ? [...byId.values()].sort(order) : [...byId.values()];
}

function compareIds(a: { id: string }, b: { id: string }): number {
  if (a.id === b.id) return 0;
  return a.id < b.id ? -1 : 1;
}

function merge(held: Entries, incoming: Entries): Entries {
  return {
    lanes: mergeById(held.lanes, incoming.lanes),
    spans: mergeById(held.spans, incoming.spans, (a, b) => a.from - b.from || compareIds(a, b)),
    marks: mergeById(held.marks, incoming.marks, (a, b) => a.at - b.at || a.number - b.number),
  };
}

const NONE: Entries = { spans: [], marks: [], lanes: [] };

export function holdActivity({ timeline, next }: TeamActivity): HeldEntries {
  return { ...merge(NONE, timeline), from: timeline.from, to: timeline.to, older: next };
}

/** Adds the newest frame. Its start tells if it reaches the entries that the tab has. */
export function holdFrame(held: HeldEntries, activity: TeamActivity): HeldEntries {
  const { timeline, next } = activity;
  const entries = merge(held, timeline);
  const to = Math.max(held.to, timeline.to);
  // Without an older page, the frame has the full run.
  if (next === undefined) return { ...entries, from: timeline.from, to };
  if (held.gap || timeline.from > held.to) {
    const until = held.gap?.until ?? held.to;
    const reached = held.gap !== undefined && timeline.from <= held.to;
    const gap = reached ? held.gap : { from: timeline.from, until, cursor: next };
    return { ...entries, from: held.from, to, older: held.older, gap };
  }
  if (timeline.from < held.from) return { ...entries, from: timeline.from, to, older: next };
  return { ...entries, from: held.from, to, older: held.older };
}

/** Adds the answer to `cursor`. An answer that the tab no longer waits for is ignored. */
export function holdPage(
  held: HeldEntries,
  page: TeamActivityPage,
  cursor: string,
  next: string | undefined
): HeldEntries {
  const { gap } = held;
  if (cursor !== (gap ? gap.cursor : held.older)) return held;
  const entries = merge(held, page);
  const from = Math.min(page.from ?? oldestOf(page), gap ? gap.from : held.from);
  if (!gap) return { ...held, ...entries, from, older: next };
  if (next === undefined) return { ...held, ...entries, from, older: undefined, gap: undefined };
  return {
    ...held,
    ...entries,
    gap: from <= gap.until ? undefined : { ...gap, from, cursor: next },
  };
}

function oldestOf({ spans, marks }: TeamActivityPage): number {
  return Math.min(...spans.map(span => span.from), ...marks.map(mark => mark.at));
}

/** Every view counts from this time. Older entries can exist, but not without a hole. */
export function shownFrom(held: HeldEntries): number {
  return held.gap?.from ?? held.from;
}

export function entryCount(held: HeldEntries): number {
  return held.spans.length + held.marks.length;
}

/** The held entries begin at the start of the run. */
export function isComplete(held: HeldEntries): boolean {
  return held.gap === undefined && held.older === undefined;
}

export function canLoadOlder(held: HeldEntries): boolean {
  return held.gap !== undefined || (held.older !== undefined && entryCount(held) < ENTRY_LIMIT);
}

/** The cursor of the next page, until the tab holds `target` entries. A hole always loads first. */
export function wantedCursor(held: HeldEntries, target: number): string | undefined {
  if (held.gap) return held.gap.cursor;
  return entryCount(held) < Math.min(target, ENTRY_LIMIT) ? held.older : undefined;
}
