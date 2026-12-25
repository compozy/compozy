/** The message fields the transcript model reads. A client binds its own message type. */
export interface TranscriptMessageLike {
  id: string;
  role: string;
}

/**
 * One transcript entry. `start_sequence` is its stable position and identity. `sequence` is its
 * latest revision, so a later update of the same entry carries a higher `sequence`.
 */
export interface TranscriptEntry<M extends TranscriptMessageLike = TranscriptMessageLike> {
  message: M;
  sequence: number;
  start_sequence: number;
}

type Entry = TranscriptEntry;

// Transcript pages are immutable. Check an unfamiliar head once, then carry
// that proof through ordered merges and Query's identity-only replacements.
const ordered = new WeakSet<readonly Entry[]>();

function rememberOrdered<E extends Entry>(entries: E[]): E[] {
  ordered.add(entries);
  return entries;
}

export function shareTranscriptOrder(source: readonly Entry[], shared: readonly Entry[]): void {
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

function isStrictlyAscending(entries: readonly Entry[]): boolean {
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

function mergeByStartSequence<E extends Entry>(collections: readonly (readonly E[])[]): E[] {
  const entriesByStart = new Map<number, E>();
  let unpositioned: Map<string, E> | undefined;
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

function newerOrEqual(entry: Pick<Entry, "sequence">, current: Pick<Entry, "sequence">): boolean {
  return (
    isSequence(entry.sequence) &&
    (!isSequence(current.sequence) || entry.sequence >= current.sequence)
  );
}

/**
 * The entries of each queued frame, without the copies that a later frame of the queue replaces.
 * A running turn is one entry and each frame carries it complete, so a client that checks its
 * entries checks only the copy that `mergeTranscriptEntries` keeps.
 *
 * It compares only adjacent frames of the same history: these apply together or not at all. A
 * copy behind another history stays, because the batch can stop there.
 */
export function withoutSupersededEntries<E extends Pick<Entry, "sequence" | "start_sequence">>(
  frames: readonly {
    readonly epoch: number;
    readonly generation: number;
    readonly entries: readonly E[];
  }[]
): E[][] {
  const kept: E[][] = frames.map(() => []);
  let newest = new Map<number, E>();
  for (let index = frames.length - 1; index >= 0; index -= 1) {
    const frame = frames[index]!;
    const later = frames[index + 1];
    if (later && (later.epoch !== frame.epoch || later.generation !== frame.generation)) {
      newest = new Map();
    }
    const entries = frame.entries.filter(entry => {
      const replacement = newest.get(entry.start_sequence);
      return !replacement || !newerOrEqual(replacement, entry);
    });
    for (const entry of entries) {
      if (isSequence(entry.start_sequence)) newest.set(entry.start_sequence, entry);
    }
    kept[index] = entries;
  }
  return kept;
}

export function normalizeTranscriptPageEntries<E extends Entry>(entries: E[]): E[] {
  return isStrictlyAscending(entries) ? entries : mergeByStartSequence([entries]);
}

// The live tail usually replaces one entry or appends one token. Keep that path
// independent of the page size. For batches, verify both inputs before merging.
export function mergeTranscriptEntries<E extends Entry>(base: E[], incoming: E[]): E[] {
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

  const merged: E[] = [];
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
export function flattenPageEntries<E extends Entry>(pages: readonly { entries: E[] }[]): E[] {
  const flattened: E[] = [];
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
