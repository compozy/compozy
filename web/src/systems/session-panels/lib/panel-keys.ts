/**
 * Stable React keys for wire entries that may lack an id: the entry's own identity, with an
 * occurrence number when two entries share it. The list position never enters the key.
 */
export function panelKeyedEntries<T>(
  entries: readonly T[],
  identity: (entry: T) => string
): { entry: T; key: string }[] {
  const seen = new Map<string, number>();
  return entries.map(entry => {
    const base = identity(entry);
    const occurrence = seen.get(base) ?? 0;
    seen.set(base, occurrence + 1);
    return { entry, key: occurrence === 0 ? base : `${base}#${occurrence}` };
  });
}
