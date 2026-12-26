/** Small values that outlive a launch: app-lock times, settings, and the last account read. */
export interface KeyValueStore {
  getString(key: string): string | undefined;
  getNumber(key: string): number | undefined;
  getBoolean(key: string): boolean | undefined;
  set(key: string, value: string | number | boolean): void;
  remove(key: string): void;
}

/** In-memory store: fixtures, tests, and the time before the encrypted store opens. */
export function createMemoryStore(): KeyValueStore & { clearAll(): void } {
  const values = new Map<string, string | number | boolean>();
  return {
    clearAll: () => values.clear(),
    getString: key => {
      const value = values.get(key);
      return typeof value === "string" ? value : undefined;
    },
    getNumber: key => {
      const value = values.get(key);
      return typeof value === "number" ? value : undefined;
    },
    getBoolean: key => {
      const value = values.get(key);
      return typeof value === "boolean" ? value : undefined;
    },
    set: (key, value) => {
      values.set(key, value);
    },
    remove: key => {
      values.delete(key);
    },
  };
}
