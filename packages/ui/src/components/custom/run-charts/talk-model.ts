/** Pure model of the talk charts: pairs with their weight, and the order of messages. */
import type { TalkMessage, TalkPair } from "./talk-types";

/** The map draws the heaviest pairs. The table shows every pair. */
export const MAX_MAP_PAIRS = 128;

function compareIds(a: string, b: string): number {
  if (a === b) return 0;
  return a < b ? -1 : 1;
}

export function pairKey(first: string, second: string): string {
  return compareIds(first, second) <= 0 ? `${first}|${second}` : `${second}|${first}`;
}

export function keyOfPair(pair: Pick<TalkPair, "a" | "b">): string {
  return pairKey(pair.a, pair.b);
}

export function pairWeight(pair: TalkPair): number {
  return pair.ab + pair.ba;
}

/** Heaviest first. Equal weights sort by their names, so the order never jumps. */
export function rankPairs(pairs: readonly TalkPair[]): TalkPair[] {
  return [...pairs].sort(
    (x, y) => pairWeight(y) - pairWeight(x) || compareIds(x.a, y.a) || compareIds(x.b, y.b)
  );
}

/**
 * Pairs of the messages up to `until`. Both directions of two participants are one pair. A message to
 * its own author and a repeated reader do not count.
 */
export function talkPairs(
  messages: readonly TalkMessage[],
  until = Number.POSITIVE_INFINITY
): TalkPair[] {
  const pairs = new Map<string, TalkPair>();
  for (const message of messages) {
    if (message.at > until) continue;
    for (const to of new Set(message.to)) {
      if (to === message.from) continue;
      const key = pairKey(message.from, to);
      const forward = compareIds(message.from, to) < 0;
      const pair = pairs.get(key) ?? {
        a: forward ? message.from : to,
        b: forward ? to : message.from,
        ab: 0,
        ba: 0,
      };
      pairs.set(key, forward ? { ...pair, ab: pair.ab + 1 } : { ...pair, ba: pair.ba + 1 });
    }
  }
  return rankPairs([...pairs.values()]);
}

/** Messages in time order. Messages with the same time keep the order of their numbers. */
export function inOrder(messages: readonly TalkMessage[]): TalkMessage[] {
  return [...messages].sort((x, y) => x.at - y.at || x.seq - y.seq);
}

export function connects(message: TalkMessage, first: string, second: string): boolean {
  return (
    (message.from === first && message.to.includes(second)) ||
    (message.from === second && message.to.includes(first))
  );
}

/** Messages from the row to the column. */
export function sentCounts(pairs: readonly TalkPair[]): ReadonlyMap<string, number> {
  const sent = new Map<string, number>();
  for (const pair of pairs) {
    if (pair.ab > 0) sent.set(`${pair.a}|${pair.b}`, pair.ab);
    if (pair.ba > 0) sent.set(`${pair.b}|${pair.a}`, pair.ba);
  }
  return sent;
}

export interface TalkData {
  messages: readonly TalkMessage[];
  /** Counts of the full run. Without them, the charts count `messages` up to `now`. */
  pairs?: readonly TalkPair[];
  /** Epoch milliseconds of the shown moment. Later messages do not show. */
  now: number;
}

/** Time of the newest message at the shown moment. It moves only when a message arrives. */
export function lastTalkAt(messages: readonly TalkMessage[], now: number): number {
  let last = Number.NEGATIVE_INFINITY;
  for (const { at } of messages) if (at <= now && at > last) last = at;
  return last;
}

/** The pairs of the shown moment. The map and the table use the same ones. */
export function pairsAt({ messages, pairs, now }: TalkData): TalkPair[] {
  if (!pairs) return talkPairs(messages, now);
  return rankPairs(pairs.filter(pair => pairWeight(pair) > 0));
}

/** Messages that are new at the shown moment. */
export function freshMessages(
  messages: readonly TalkMessage[],
  now: number,
  freshMs: number
): TalkMessage[] {
  return messages.filter(message => message.at <= now && message.at > now - freshMs);
}
