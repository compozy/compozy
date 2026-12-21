/**
 * Holds the last value derived from a thread and returns it while a new derivation is equal, so a
 * stream delta that changes nothing in the value keeps its identity and wakes no context consumer.
 * Keyed weakly by the thread's first message, which a delta to a later message leaves in place:
 * one value per loaded thread, released with it.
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
