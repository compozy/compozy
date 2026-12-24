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
  /** Time of the newest of the older held entries. */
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

/** Time of the newest held entry. A wait is no entry of its own, because it comes with a message. */
function newestAt({ spans, marks }: Entries): number {
  let turn = spans.length - 1;
  while (turn >= 0 && spans[turn]!.kind !== "work") turn -= 1;
  const none = Number.NEGATIVE_INFINITY;
  return Math.max(spans[turn]?.from ?? none, marks.at(-1)?.at ?? none);
}

/**
 * The entries from `from` reach the held ones that end at `end`. The program can cut a page between two
 * entries with the same time. Then only a message that both have proves that nothing is missing. A turn
 * does not, because a frame also brings the last turns of each lane.
 */
function reaches(held: Entries, incoming: Entries, from: number, end: number): boolean {
  if (from !== end) return from < end;
  const known = new Set(held.marks.flatMap(mark => (mark.at === end ? [mark.id] : [])));
  return incoming.marks.some(mark => known.has(mark.id));
}

export function holdActivity({ timeline, next }: TeamActivity): HeldEntries {
  return { ...merge(NONE, timeline), from: timeline.from, older: next };
}

/** Adds the newest frame. Its start tells if it reaches the entries that the tab has. */
export function holdFrame(held: HeldEntries, activity: TeamActivity): HeldEntries {
  const { timeline, next } = activity;
  const { from } = timeline;
  const entries = merge(held, timeline);
  const end = newestAt(held);
  // Without an older page, the frame has the full run. The first entries have nothing to reach.
  if (next === undefined || end === Number.NEGATIVE_INFINITY) {
    return { ...entries, from, older: next };
  }
  if (!reaches(held, timeline, from, end)) {
    return { ...held, ...entries, gap: { from, until: held.gap?.until ?? end, cursor: next } };
  }
  if (!held.gap && from < held.from) return { ...entries, from, older: next };
  return { ...held, ...entries };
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
  if (!gap || next === undefined) return { ...entries, from, older: next };
  const closed = reaches(held, page, from, gap.until);
  return { ...held, ...entries, gap: closed ? undefined : { ...gap, from, cursor: next } };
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
