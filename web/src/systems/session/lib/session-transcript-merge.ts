import type { NormalizedSessionTranscriptEntry } from "../types";

type Entry = NormalizedSessionTranscriptEntry;

// Transcript pages are immutable. Check an unfamiliar head once, then carry
// that proof through ordered merges and Query's identity-only replacements.
const ordered = new WeakSet<Entry[]>();

function rememberOrdered(entries: Entry[]): Entry[] {
  ordered.add(entries);
  return entries;
}

export function shareTranscriptOrder(source: Entry[], shared: Entry[]): void {
  if (ordered.has(source)) ordered.add(shared);
}

function isSequence(value: number): boolean {
  return Number.isSafeInteger(value) && value >= 0;
}

function follows(entry: Entry, previous: number): boolean {
  return (
    isSequence(entry.start_sequence) &&
    entry.start_sequence > previous &&
    isSequence(entry.sequence)
  );
}

function isStrictlyAscending(entries: Entry[]): boolean {
  if (entries.length === 1) return follows(entries[0]!, -1);
  if (ordered.has(entries)) return true;
  let previous = -1;
  for (const entry of entries) {
    if (!follows(entry, previous)) return false;
    previous = entry.start_sequence;
  }
  ordered.add(entries);
  return true;
}

function mergeByStartSequence(collections: readonly (readonly Entry[])[]): Entry[] {
  const entriesByStart = new Map<number, Entry>();
  let unpositioned: Map<string, Entry> | undefined;
  for (const entries of collections) {
    for (const entry of entries) {
      // A missing cursor cannot identify another row. Keep legacy messages by
      // ID, without inventing a start from their changing revision sequence.
      if (!isSequence(entry.start_sequence)) {
        unpositioned ??= new Map();
        const current = unpositioned.get(entry.message.id);
        if (!current || newerOrEqual(entry, current)) unpositioned.set(entry.message.id, entry);
        continue;
      }
      const current = entriesByStart.get(entry.start_sequence);
      if (!current || newerOrEqual(entry, current)) {
        entriesByStart.set(entry.start_sequence, entry);
      }
    }
  }
  const merged = [...entriesByStart.values()].sort(
    (left, right) => left.start_sequence - right.start_sequence
  );
  if (unpositioned) {
    for (const entry of merged) unpositioned.delete(entry.message.id);
    for (const entry of unpositioned.values()) merged.push(entry);
  }
  return merged;
}

function newerOrEqual(entry: Entry, current: Entry): boolean {
  return (
    isSequence(entry.sequence) &&
    (!isSequence(current.sequence) || entry.sequence >= current.sequence)
  );
}

export function normalizeTranscriptPageEntries(entries: Entry[]): Entry[] {
  return isStrictlyAscending(entries) ? entries : mergeByStartSequence([entries]);
}

// The live tail usually replaces one entry or appends one token. Keep that path
// independent of the page size. For batches, verify both inputs before merging.
export function mergeTranscriptEntries(base: Entry[], incoming: Entry[]): Entry[] {
  if (incoming.length === 0) return base;
  if (!isStrictlyAscending(base) || !isStrictlyAscending(incoming)) {
    return mergeByStartSequence([base, incoming]);
  }
  const last = base.at(-1);
  const first = incoming[0]!;
  if (!last || last.start_sequence < first.start_sequence) {
    return rememberOrdered(base.concat(incoming));
  }
  if (incoming.length === 1 && first.start_sequence === last.start_sequence) {
    if (first.sequence < last.sequence) return base;
    const copy = base.slice();
    copy[copy.length - 1] = first;
    return rememberOrdered(copy);
  }
  if (incoming.at(-1)!.start_sequence < base[0]!.start_sequence) {
    return rememberOrdered(incoming.concat(base));
  }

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
  return rememberOrdered(merged);
}

/**
 * Flattens pages ordered newest first into one ascending list. Disjoint
 * ascending pages concatenate oldest first; overlapping or unordered pages
 * use the full merge, so the result always matches `mergeTranscriptEntries`.
 */
export function flattenPageEntries(pages: readonly { entries: Entry[] }[]): Entry[] {
  const flattened: Entry[] = [];
  let previous = -1;
  for (let page = pages.length - 1; page >= 0; page -= 1) {
    for (const entry of pages[page]!.entries) {
      if (!follows(entry, previous)) {
        return mergeByStartSequence(pages.map(item => item.entries));
      }
      flattened.push(entry);
      previous = entry.start_sequence;
    }
  }
  return flattened;
}
