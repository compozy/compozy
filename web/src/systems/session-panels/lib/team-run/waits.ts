/** Facts of the wait edges (R8). A wait is not an error. */
import type { TeamWait } from "./types";

/** Who each member waits for. A member with two waits keeps the first one. */
function waitTargets(waits: readonly TeamWait[]): ReadonlyMap<string, string> {
  const targets = new Map<string, string>();
  for (const { from, to } of waits) {
    if (!targets.has(from)) targets.set(from, to);
  }
  return targets;
}

/** Follows the waits from a member until one that waits for nobody, or until a member repeats. */
function followWaits(targets: ReadonlyMap<string, string>, first: string): readonly string[] {
  const chain = new Set([first]);
  let next = targets.get(first);
  while (next !== undefined && !chain.has(next)) {
    chain.add(next);
    next = targets.get(next);
  }
  return [...chain];
}

/** The longest line of waits. The last member goes first. */
export function longestWait(waits: readonly TeamWait[]): readonly string[] {
  const targets = waitTargets(waits);
  let longest: readonly string[] = [];
  for (const member of targets.keys()) {
    const chain = followWaits(targets, member);
    if (chain.length > longest.length) longest = chain;
  }
  return longest;
}

/**
 * Members that wait only for each other, or an empty list. A member with one wait outside of the
 * circle can still continue, so it opens the circle.
 */
export function waitCycle(waits: readonly TeamWait[]): readonly string[] {
  let held = new Set(waits.map(wait => wait.from));
  for (;;) {
    const next = new Set(held);
    for (const wait of waits) {
      if (!held.has(wait.to)) next.delete(wait.from);
    }
    if (next.size === held.size) break;
    held = next;
  }
  const [first] = held;
  if (first === undefined) return [];
  // The line enters the circle, so the circle starts at the member that the last one waits for.
  const targets = waitTargets(waits);
  const chain = followWaits(targets, first);
  const start = targets.get(chain.at(-1) ?? first);
  return start === undefined ? [] : chain.slice(chain.indexOf(start));
}

/** Members that wait for another member now. */
export function waitingMembers(waits: readonly TeamWait[]): readonly string[] {
  return [...new Set(waits.map(wait => wait.from))];
}
