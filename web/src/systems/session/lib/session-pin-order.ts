/** Daemon bound (`store.MaxSessionLayoutOrder`) on one manual or pinned reorder request. */
export const MAX_SESSION_LAYOUT_ORDER = 500;

/**
 * Minimal contiguous slice of `after` whose slots differ from `before`.
 * Because pinned reorder trades slots only among the listed IDs, unchanged prefix/suffix
 * pins need not be sent to the daemon.
 */
export function changedSlotSlice(before: readonly string[], after: readonly string[]): string[] {
  if (before.length !== after.length) return [...after];
  let start = 0;
  while (start < before.length && before[start] === after[start]) start += 1;
  if (start === before.length) return [];
  let end = before.length - 1;
  while (end > start && before[end] === after[end]) end -= 1;
  return after.slice(start, end + 1);
}

/**
 * Breaks a pinned-order permutation (`before` -> `after`) into sequential slot-trade requests
 * that each respect `maxOrder` (`MAX_SESSION_LAYOUT_ORDER`). Unchanged prefix/suffix pins are
 * omitted, and single-pin moves across more than `maxOrder` slots step in chunks of `maxOrder - 1`.
 */
export function pinnedReorderBatches(
  before: readonly string[],
  after: readonly string[],
  maxOrder = MAX_SESSION_LAYOUT_ORDER
): string[][] {
  if (before.length !== after.length || maxOrder < 2) return after.length > 0 ? [[...after]] : [];
  let start = 0;
  while (start < before.length && before[start] === after[start]) start += 1;
  if (start === before.length) return [];
  let end = before.length - 1;
  while (end > start && before[end] === after[end]) end -= 1;
  const cur = before.slice(start, end + 1);
  const target = after.slice(start, end + 1);
  if (cur.length <= maxOrder) return [target];

  const step = maxOrder - 1;
  const batches: string[][] = [];
  // Fast path: one pin dragged down across more than `maxOrder` slots.
  const movedDown =
    target[target.length - 1] === cur[0] && cur.slice(1).every((id, index) => id === target[index]);
  if (movedDown) {
    const moved = cur[0]!;
    const rest = cur.slice(1);
    for (let cursor = 0; cursor < rest.length; cursor += step) {
      const nextCursor = Math.min(rest.length, cursor + step);
      batches.push([...rest.slice(cursor, nextCursor), moved]);
    }
    return batches;
  }

  // Handles one pin dragged up in ceil((n - 1) / (maxOrder - 1)) batches and any general permutation.
  for (let index = 0; index < target.length; index += 1) {
    const wanted = target[index]!;
    let pos = cur.indexOf(wanted);
    while (pos > index) {
      const nextPos = Math.max(index, pos - step);
      const shifted = cur.slice(nextPos, pos);
      batches.push([wanted, ...shifted]);
      cur.splice(pos, 1);
      cur.splice(nextPos, 0, wanted);
      pos = nextPos;
    }
  }
  return batches;
}
