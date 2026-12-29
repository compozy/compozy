/**
 * Work that stays until its input changes. The snapshot brings new objects for each event, also for
 * a place where nothing moved, so the input has a name for its content and not an identity.
 */
export class Kept<T> {
  /** One entry for each computer. A new name replaces the old value. */
  private readonly entries = new Map<string, { name: string; value: T }>();

  of(computerId: string, name: string, make: () => T): T {
    const known = this.entries.get(computerId);
    if (known?.name === name) return known.value;
    const value = make();
    this.entries.set(computerId, { name, value });
    return value;
  }
}
