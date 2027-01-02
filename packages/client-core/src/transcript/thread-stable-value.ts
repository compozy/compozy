/**
 * Holds the last value derived from a thread and returns it while a new derivation is equal, so a
 * stream delta that changes nothing in the value keeps its identity and wakes no context consumer.
 * Keyed weakly by the first item of the list (a thread's first message), which a delta to a later
 * item leaves in place: one value per loaded thread, released with it.
 */
export function createThreadStableValue<T>(
  equal: (held: T, next: T) => boolean
): (messages: readonly object[], next: T) => T {
  const heldByThread = new WeakMap<object, { value: T }>();
  return (messages, next) => {
    const first = messages[0];
    if (!first) return next;
    const held = heldByThread.get(first);
    if (held && equal(held.value, next)) return held.value;
    heldByThread.set(first, { value: next });
    return next;
  };
}

/** Two lookups hold the same keys with equal values. */
export function sameEntries<Key, Value>(
  held: ReadonlyMap<Key, Value>,
  next: ReadonlyMap<Key, Value>,
  equal: (held: Value | undefined, next: Value) => boolean = Object.is
): boolean {
  if (held.size !== next.size) return false;
  for (const [key, value] of next) {
    if (!equal(held.get(key), value)) return false;
  }
  return true;
}

/** Two flat records hold the same fields with the same values. */
export function sameFields<T extends object>(held: T | undefined, next: T): boolean {
  if (held === next) return true;
  if (!held) return false;
  const keys = Object.keys(next) as (keyof T)[];
  return (
    Object.keys(held).length === keys.length &&
    keys.every(key => Object.hasOwn(held, key) && Object.is(held[key], next[key]))
  );
}
