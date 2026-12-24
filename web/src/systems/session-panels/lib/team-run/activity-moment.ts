/** What the charts show at one moment. Each view counts the same entries, from the same start. */
import type { ActivityPerson } from "./activity-people";
import { shownFrom, type HeldEntries } from "./activity-entries";
import { untilQuestion } from "./chart-spans";
import type { TeamMark, TeamSpan, TeamSpanKind, WorkState } from "./types";

/** The entries that every view counts, from the start that the bar shows. */
export interface ShownEntries {
  from: number;
  spans: readonly TeamSpan[];
  /** Oldest first. */
  marks: readonly TeamMark[];
}

export interface ActivityMoment extends ShownEntries {
  /**
   * The entries end here. An open turn has no end. In a replay it is the last start or end before the
   * clock, because nothing changes between the two.
   */
  at: number;
  /** The clock follows the newest moment. */
  live: boolean;
}

/** Keep the result between two moves of the clock, so the charts keep their places. */
export function shownEntries(held: HeldEntries): ShownEntries {
  const from = shownFrom(held);
  return {
    from,
    // The last turns of a lane can be older than the loaded part. Only some of them reach into it.
    spans: held.spans.filter(span => span.from >= from || span.to === null || span.to > from),
    marks: held.marks.filter(mark => mark.at >= from),
  };
}

export interface AskedTurn {
  turn: string | null;
  /** Start of the turn, when another surface asked for it. */
  turnFrom: number | null;
}

/**
 * The turn is older than the entries that the charts show. The program can cut a page between two turns
 * with the same start, so then only the ID tells it.
 */
export function isOlderTurn(held: HeldEntries, { turn, turnFrom }: AskedTurn): boolean {
  if (turn === null || turnFrom === null || turnFrom > shownFrom(held)) return false;
  return !shownEntries(held).spans.some(span => span.id === turn);
}

/** Each time at which an entry starts or ends, in order. */
export function entryMoments({ spans, marks }: ShownEntries): readonly number[] {
  const moments = new Set(marks.map(mark => mark.at));
  for (const { from, to } of spans) {
    moments.add(from);
    if (to !== null) moments.add(to);
  }
  return [...moments].sort((a, b) => a - b);
}

/** The last of the ordered moments until `at`. Before the first one it is minus infinity. */
export function lastMomentAt(moments: readonly number[], at: number): number {
  let low = 0;
  let high = moments.length;
  while (low < high) {
    const middle = (low + high) >> 1;
    if (moments[middle]! <= at) low = middle + 1;
    else high = middle;
  }
  return moments[low - 1] ?? Number.NEGATIVE_INFINITY;
}

/** The name of a turn from its last message until the moment. `sent` has that message of each member. */
function labelAt(span: TeamSpan, sent: ReadonlyMap<string, TeamMark>): string | undefined {
  if (span.labelFrom === undefined) return span.label;
  const last = sent.get(span.member);
  return last && last.at >= span.from ? last.headline || undefined : undefined;
}

/** A turn as it was at `at`. Its tokens, its error and its later messages were not known yet. */
function spanAt(span: TeamSpan, at: number, sent: ReadonlyMap<string, TeamMark>): TeamSpan {
  if (span.to !== null && span.to <= at) return span;
  return { ...span, to: null, tokens: undefined, failed: undefined, label: labelAt(span, sent) };
}

export function momentOf(shown: ShownEntries, at: number, live: boolean): ActivityMoment {
  if (live) return { ...shown, at, live };
  const marks = shown.marks.filter(mark => mark.at <= at);
  const sent = new Map(marks.map(mark => [mark.member, mark]));
  return {
    from: shown.from,
    at,
    live,
    spans: shown.spans.flatMap(span => (span.from <= at ? [spanAt(span, at, sent)] : [])),
    marks,
  };
}

/** The open item of each member at a past moment. Two turns can overlap, so the last one wins. */
export function currentSpans(moment: ActivityMoment): ReadonlyMap<string, TeamSpan> {
  const current = new Map<string, TeamSpan>();
  for (const span of moment.spans) {
    if (span.to === null) current.set(span.member, span);
  }
  return current;
}

const SPAN_STATE: Record<TeamSpanKind, WorkState> = {
  work: "working",
  wait: "waiting",
  needs_you: "needs_you",
  failed: "failed",
};

/**
 * What the member did at the moment. The newest moment has the state of the program. A member that
 * left has no state now.
 */
export function stateAt(
  person: ActivityPerson,
  moment: ActivityMoment,
  all: readonly TeamSpan[]
): WorkState | undefined {
  if (moment.live) return person.state;
  const open = currentSpans(moment).get(person.id);
  if (open) return SPAN_STATE[open.kind];
  const later = all.some(span => span.member === person.id && span.from > moment.at);
  const over = person.state === "finished" || person.state === "closed";
  if (over && !later) return person.state;
  return moment.spans.some(span => span.member === person.id) ? "idle" : "ready";
}

export interface Worker {
  person: ActivityPerson;
  label?: string;
}

/** Who worked at the moment, and on what. The lead is not a member. */
export function workersAt(
  people: readonly ActivityPerson[],
  moment: ActivityMoment
): readonly Worker[] {
  const current = currentSpans(moment);
  return people.flatMap(person => {
    if (person.lead) return [];
    const span = current.get(person.id);
    const works = moment.live ? person.state === "working" : span?.kind === "work";
    if (!works) return [];
    const now = moment.live ? person.headline : undefined;
    return [{ person, label: now ?? (span?.kind === "work" ? span.label : undefined) }];
  });
}

export interface WorkCounts {
  /** Members at work at each sample, from the start to the end. */
  counts: readonly number[];
  /** The most members at work at the same time. */
  peak: number;
}

/** How many members worked at the same time. The lead is not a member. */
export function workCounts(
  spans: readonly TeamSpan[],
  people: readonly ActivityPerson[],
  range: { from: number; to: number },
  samples: number
): WorkCounts {
  const leads = new Set(people.flatMap(person => (person.lead ? [person.id] : [])));
  const steps: { at: number; by: number }[] = [];
  for (const span of untilQuestion(spans)) {
    if (span.kind !== "work" || leads.has(span.member)) continue;
    steps.push({ at: span.from, by: 1 }, { at: span.to ?? Number.POSITIVE_INFINITY, by: -1 });
  }
  // A turn that ends when another one starts does not count twice.
  steps.sort((a, b) => a.at - b.at || a.by - b.by);
  const counts: number[] = [];
  let next = 0;
  let working = 0;
  let peak = 0;
  for (let sample = 0; sample <= samples; sample += 1) {
    const at = range.from + ((range.to - range.from) * sample) / samples;
    for (; next < steps.length && steps[next]!.at < at; next += 1) {
      working += steps[next]!.by;
      peak = Math.max(peak, working);
    }
    counts.push(working);
  }
  return { counts, peak };
}

/** The messages that the member sent or got while the turn ran. */
export function marksDuring(
  span: TeamSpan,
  marks: readonly TeamMark[],
  at: number
): readonly TeamMark[] {
  return marks.filter(
    mark =>
      (mark.member === span.member || mark.to.includes(span.member)) &&
      mark.at >= span.from &&
      mark.at <= (span.to ?? at)
  );
}
