/** Messages and pairs of the Activity tab in the shape of the talk charts. */
import { connectsTalkPair, talkPairs, type TalkMessage, type TalkPair } from "@compozy/ui";

import type { HeldEntries } from "./activity-entries";
import type { ActivityMoment } from "./activity-moment";
import { isOperator } from "./activity-people";
import type { TeamMessage } from "./conversation-types";
import type { TeamActivity, TeamMark, TeamPair } from "./types";

/** Lines of Swarm itself are not talk. */
export function talkMessages(marks: readonly TeamMark[]): readonly TalkMessage[] {
  return marks.flatMap(({ number, at, member, to, kind, headline }) =>
    kind === "system" ? [] : [{ seq: number, at, from: member, to, kind, headline }]
  );
}

function keyOf({ a, b }: Pick<TeamPair, "a" | "b">): string {
  return `${a}|${b}`;
}

/** The heaviest pairs of the frame, then the pairs of the loaded pages. */
export function joinPairs(
  first: readonly TeamPair[],
  more: readonly TeamPair[]
): readonly TeamPair[] {
  const known = new Set(first.map(keyOf));
  return [...first, ...more.filter(pair => !known.has(keyOf(pair)))];
}

/** The pairs at the moment when the reader asked for more. The pages after it continue this list. */
export interface PairSnapshot {
  pairs: readonly TeamPair[];
  /** Cursor of the first page. */
  next: string;
  /** Number of the newest message that the frame had. The counts can have more messages than the frame. */
  last: number;
  /** Start and end of the frame. */
  from: number;
  to: number;
}

export function pairSnapshot({ pairs, pairsNext, timeline }: TeamActivity): PairSnapshot | null {
  if (pairsNext === undefined) return null;
  const last = timeline.marks.reduce((newest, mark) => Math.max(newest, mark.number), 0);
  return { pairs, next: pairsNext, last, from: timeline.from, to: timeline.to };
}

/** A message before the frame is in the counts, also when the frame has no message. */
function isAfter({ last, from }: PairSnapshot, mark: TeamMark): boolean {
  return mark.number > last && mark.at > from;
}

/**
 * The tab adds the later messages to the counts, so it must hold all of them. When the limit removes
 * entries after the end of the frame, the counts start again.
 */
export function keptSnapshot(
  snapshot: PairSnapshot | null,
  { from }: HeldEntries
): PairSnapshot | null {
  return snapshot && from <= snapshot.to ? snapshot : null;
}

/**
 * The pairs of the snapshot and of its pages, with the messages that came after it. `complete` tells
 * that no page is left. Without it, the count of a new pair can be too low, so that pair does not show.
 */
export function pairsSince(
  snapshot: PairSnapshot,
  pages: readonly TeamPair[],
  marks: readonly TeamMark[],
  complete: boolean
): readonly TeamPair[] {
  const newer = new Map(
    talkPairs(memberTalk(talkMessages(marks.filter(mark => isAfter(snapshot, mark))))).map(pair => [
      keyOf(pair),
      pair,
    ])
  );
  const known = joinPairs(snapshot.pairs, pages).map(pair => {
    const added = newer.get(keyOf(pair));
    return added ? { ...pair, ab: pair.ab + added.ab, ba: pair.ba + added.ba } : pair;
  });
  return complete ? joinPairs(known, [...newer.values()]) : known;
}

/** The map and the pairs show the talk between the members. The operator is not a member. */
export function memberTalk(messages: readonly TalkMessage[]): readonly TalkMessage[] {
  return messages.flatMap(message => {
    if (isOperator(message.from)) return [];
    const to = message.to.filter(id => !isOperator(id));
    if (to.length === 0) return [];
    return [to.length === message.to.length ? message : { ...message, to }];
  });
}

/**
 * The newest moment counts the full run, so its pairs come from the program. A held moment counts
 * only the held messages. `undefined` lets the charts count the messages.
 */
export function pairsOf(
  moment: ActivityMoment,
  activity: TeamActivity,
  more: readonly TeamPair[]
): readonly TeamPair[] | undefined {
  if (!moment.live || activity.pairs.length === 0) return undefined;
  return joinPairs(activity.pairs, more).filter(({ a, b }) => !isOperator(a) && !isOperator(b));
}

/** Heaviest first. */
export function rankedPairs(
  pairs: readonly TeamPair[] | undefined,
  messages: readonly TalkMessage[]
): readonly TeamPair[] {
  if (!pairs) return talkPairs(messages);
  return [...pairs].sort((x, y) => pairCount(y) - pairCount(x) || (keyOf(x) < keyOf(y) ? -1 : 1));
}

export function pairCount(pair: TalkPair): number {
  return pair.ab + pair.ba;
}

export function pairMessages(
  messages: readonly TalkMessage[],
  { a, b }: Pick<TalkPair, "a" | "b">
): readonly TalkMessage[] {
  return messages.filter(message => connectsTalkPair(message, a, b));
}

/** The loaded messages of a pair and the ones of its part, each one time and in time order. */
export function joinTalk(
  loaded: readonly TalkMessage[],
  part: readonly TeamMessage[]
): readonly TalkMessage[] {
  const known = new Set(loaded.map(message => message.seq));
  const older = part.flatMap(({ number, at, from, to, kind, headline }) =>
    at === undefined || kind === "system" || known.has(number)
      ? []
      : [{ seq: number, at, from, to, kind, headline }]
  );
  return [...older, ...loaded].sort((a, b) => a.at - b.at || a.seq - b.seq);
}

/** The first message of the thread of `mark`. A parent that is not held ends the search. */
function rootOf(mark: TeamMark, byNumber: ReadonlyMap<number, TeamMark>): number {
  const seen = new Set<number>();
  let current = mark;
  while (current.replyTo !== undefined && !seen.has(current.number)) {
    seen.add(current.number);
    const parent = byNumber.get(current.replyTo);
    if (!parent) return current.replyTo;
    current = parent;
  }
  return current.number;
}

/** Threads with more than one message, the newest one first. Messages are oldest first. */
export function threadsOf(marks: readonly TeamMark[]): readonly (readonly TeamMark[])[] {
  const byNumber = new Map(marks.map(mark => [mark.number, mark]));
  const threads = new Map<number, TeamMark[]>();
  for (const mark of marks) {
    const root = rootOf(mark, byNumber);
    const thread = threads.get(root);
    if (thread) thread.push(mark);
    else threads.set(root, [mark]);
  }
  return [...threads.values()]
    .filter(thread => thread.length > 1)
    .sort((x, y) => (y.at(-1)?.number ?? 0) - (x.at(-1)?.number ?? 0));
}

/** The thread of one message, the message included. */
export function threadOf(mark: TeamMark, marks: readonly TeamMark[]): readonly TeamMark[] {
  return (
    threadsOf(marks).find(thread => thread.some(item => item.number === mark.number)) ?? [mark]
  );
}
