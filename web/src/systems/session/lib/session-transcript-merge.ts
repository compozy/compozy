import type { NormalizedSessionTranscriptEntry } from "../types";

type Entry = NormalizedSessionTranscriptEntry;

function isStrictlyAscending(entries: readonly Entry[]): boolean {
  for (let index = 1; index < entries.length; index += 1) {
    if (entries[index]!.start_sequence <= entries[index - 1]!.start_sequence) return false;
  }
  return true;
}

function mergeByStartSequence(collections: readonly (readonly Entry[])[]): Entry[] {
  const entriesByStart = new Map<number, Entry>();
  for (const entries of collections) {
    for (const entry of entries) {
      const current = entriesByStart.get(entry.start_sequence);
      if (!current || entry.sequence >= current.sequence) {
        entriesByStart.set(entry.start_sequence, entry);
      }
    }
  }
  return [...entriesByStart.values()].sort(
    (left, right) => left.start_sequence - right.start_sequence
  );
}

// The live tail usually replaces one entry or appends one token. Keep that path
// independent of the page size. For batches, verify both inputs before merging.
export function mergeTranscriptEntries(base: Entry[], incoming?: Entry[]): Entry[] {
  if (!incoming) return isStrictlyAscending(base) ? base.slice() : mergeByStartSequence([base]);
  if (incoming.length === 0) return base;
  const last = base.at(-1);
  const first = incoming[0]!;
  if (incoming.length === 1) {
    if (!last || first.start_sequence > last.start_sequence) return base.concat(first);
    if (first.start_sequence === last.start_sequence) {
      if (first.sequence < last.sequence) return base;
      const copy = base.slice();
      copy[copy.length - 1] = first;
      return copy;
    }
  }
  if (!isStrictlyAscending(base) || !isStrictlyAscending(incoming)) {
    return mergeByStartSequence([base, incoming]);
  }
  if (!last || last.start_sequence < first.start_sequence) return base.concat(incoming);
  if (incoming.at(-1)!.start_sequence < base[0]!.start_sequence) return incoming.concat(base);

  const merged: Entry[] = [];
  let left = 0;
  let right = 0;
  while (left < base.length && right < incoming.length) {
    const current = base[left]!;
    const next = incoming[right]!;
    if (current.start_sequence < next.start_sequence) {
      merged.push(current);
      left++;
    } else if (next.start_sequence < current.start_sequence) {
      merged.push(next);
      right++;
    } else {
      // A newer sequence wins. At an equal sequence the later collection wins.
      merged.push(next.sequence >= current.sequence ? next : current);
      left++;
      right++;
    }
  }
  while (left < base.length) merged.push(base[left++]!);
  while (right < incoming.length) merged.push(incoming[right++]!);
  return merged;
}

/**
 * Flattens pages ordered newest first into one ascending list. Disjoint
 * ascending pages concatenate oldest first; overlapping or unordered pages
 * use the full merge, so the result always matches `mergeTranscriptEntries`.
 */
export function flattenPageEntries(pages: readonly { entries: Entry[] }[]): Entry[] {
  const flattened: Entry[] = [];
  let previous = Number.NEGATIVE_INFINITY;
  for (let page = pages.length - 1; page >= 0; page -= 1) {
    for (const entry of pages[page]!.entries) {
      if (entry.start_sequence <= previous) {
        return mergeByStartSequence(pages.map(item => item.entries));
      }
      flattened.push(entry);
      previous = entry.start_sequence;
    }
  }
  return flattened;
}
