/** What the charts show at one moment. Each view counts the same entries, from the same start. */
import type { ActivityPerson } from "./activity-people";
import { shownFrom, type HeldEntries } from "./activity-entries";
import type { TeamMark, TeamSpan } from "./types";

export interface ActivityMoment {
  /** Start of the time that every view covers. */
  from: number;
  /** The shown moment. */
  at: number;
  /** The clock follows the newest moment. */
  live: boolean;
  /** Turns until the moment. An open turn has no end. */
  spans: readonly TeamSpan[];
  /** Messages until the moment, oldest first. */
  marks: readonly TeamMark[];
}

/** A turn as it was at `at`. Its tokens and its model are known only after its end. */
function spanAt(span: TeamSpan, at: number): TeamSpan {
  if (span.to === null || span.to <= at) return span;
  return { ...span, to: null, tokens: undefined };
}

export function momentOf(held: HeldEntries, at: number, live: boolean): ActivityMoment {
  const from = shownFrom(held);
  // The last turns of a lane can be older than the loaded part. Only the open ones reach into it.
  const spans = held.spans.filter(span => span.from >= from || (span.to ?? at) > from);
  const marks = held.marks.filter(mark => mark.at >= from);
  if (live) return { from, at, live, spans, marks };
  return {
    from,
    at,
    live,
    spans: spans.flatMap(span => (span.from <= at ? [spanAt(span, at)] : [])),
    marks: marks.filter(mark => mark.at <= at),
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
  for (const span of spans) {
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
