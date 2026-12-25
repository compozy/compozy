import type { TranscriptEntry, TranscriptMessageLike, TranscriptPages } from "@compozy/client-core";

type Fields = Record<string, unknown>;

function isPlainObject(value: unknown): value is Fields {
  return (
    typeof value === "object" &&
    value !== null &&
    !Array.isArray(value) &&
    Object.getPrototypeOf(value) === Object.prototype
  );
}

/**
 * Returns `next` with every part that equals `previous` as the same object as before. The result is
 * `previous` itself when nothing changed. It reads JSON values and changes neither argument.
 */
export function shareEqual<T>(previous: unknown, next: T): T {
  if (Object.is(previous, next)) return next;
  if (Array.isArray(previous) && Array.isArray(next)) {
    let same = previous.length === next.length;
    const shared = next.map((item, index) => {
      const value = shareEqual<unknown>(previous[index], item);
      same &&= index < previous.length && Object.is(value, previous[index]);
      return value;
    });
    return (same ? previous : shared) as T;
  }
  if (isPlainObject(previous) && isPlainObject(next)) {
    // An assignment of this key changes the prototype, so the received object stays as it is.
    if (Object.hasOwn(next, "__proto__")) return next;
    const keys = Object.keys(next);
    const formerKeys = Object.keys(previous);
    // The order counts, because the transcript shows the input of a call as JSON.
    let same =
      keys.length === formerKeys.length && keys.every((key, index) => key === formerKeys[index]);
    const shared: Fields = {};
    for (const key of keys) {
      const value = shareEqual(previous[key], next[key]);
      same &&= Object.is(value, previous[key]);
      shared[key] = value;
    }
    return (same ? previous : shared) as T;
  }
  return next;
}

/** The two values hold the same data. */
export function isEqual(left: unknown, right: unknown): boolean {
  return Object.is(shareEqual(left, right), left);
}

/**
 * The entries of a frame, with the unchanged parts of the loaded entries. The computer sends a
 * whole message again for each new token. Without this step, each call of the turn is a new object,
 * so the transcript reads and draws all of them again.
 */
export function shareLoadedEntries<M extends TranscriptMessageLike>(
  data: TranscriptPages<M> | undefined,
  entries: TranscriptEntry<M>[]
): TranscriptEntry<M>[] {
  const loaded = data?.pages[0]?.entries;
  if (!loaded?.length) return entries;
  return entries.map(entry => {
    const former = loaded.findLast(({ start_sequence }) => start_sequence === entry.start_sequence);
    return former ? shareEqual(former, entry) : entry;
  });
}
